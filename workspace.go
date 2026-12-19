package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/silent9669/tsunagi/internal/catalog"
	"github.com/silent9669/tsunagi/internal/config"
	"github.com/silent9669/tsunagi/internal/events"
	"github.com/silent9669/tsunagi/internal/free"
	"github.com/silent9669/tsunagi/internal/keychain"
	"github.com/silent9669/tsunagi/internal/plans"
	"github.com/silent9669/tsunagi/internal/provider"

	"github.com/silent9669/tsunagi/internal/tui/app"
)

// workspace is the app.Backend main hands to the interface.
type workspace struct {
	noProbe bool // tests and e2e: never spend a request
}

var displayNames = map[string]string{
	"chatgpt": "ChatGPT", "deepseek": "DeepSeek", "fireworks": "Fireworks",
	"llamacpp": "llama.cpp", "lmstudio": "LM Studio", "mistral": "Mistral",
	"moonshot": "Moonshot", "openai": "OpenAI", "qwen": "Qwen",
	"together": "Together", "tokenharbor": "Token Harbor", "vllm": "vLLM",
	"xai": "xAI", "zai": "Z.ai", "groq": "Groq", "google": "Google AI Studio",
	"openrouter": "OpenRouter", "cerebras": "Cerebras", "cohere": "Cohere",
	"ollama": "Ollama", "cloudflare": "Cloudflare Workers AI",
}

// Snapshot reads everything the workspace draws in one pass.
func (w workspace) Snapshot() app.Snapshot {
	var snap app.Snapshot
	snap.Version = version
	if p, err := claudeBin(); err == nil {
		snap.ClaudePath = p
	}
	snap.ConfigPath = config.Path()
	cfg, err := config.Load()
	if err != nil {
		snap.Checks = []app.Check{{Name: "config", OK: false, Detail: err.Error()}}
		return snap
	}
	snap.LaunchModel = cfg.Model
	snap.UI = app.UISettings{
		Theme: cfg.UI.Theme, Look: cfg.UI.Look, IconColor: cfg.UI.IconColor,
		Anim:      cfg.UI.Anim == nil || *cfg.UI.Anim,
		Onboarded: cfg.UI.Onboarded != nil && *cfg.UI.Onboarded,
	}
	snap.Plan = w.planOf(cfg)
	snap.Providers = w.providers(cfg)
	snap.Usage, snap.Routes, snap.Health = w.traffic()
	snap.Checks = w.checks()
	return snap
}

// planOf expands the launch model into the target list the session tries.
func (w workspace) planOf(cfg config.Config) []string {
	if cfg.Model == "" {
		return nil
	}
	if c, ok := cfg.Combos[cfg.Model]; ok && len(c.Targets) > 0 {
		return append([]string{}, c.Targets...)
	}
	return []string{cfg.Model}
}

// providers lists every provider the router may reach, with accounts.
func (w workspace) providers(cfg config.Config) []app.Provider {
	regIDs := map[string]free.Entry{}
	for _, e := range free.Registry() {
		regIDs[e.ID] = e
	}
	catNames := map[string]string{}
	for _, e := range catalog.Load() {
		catNames[e.ID] = e.Name
	}
	var out []app.Provider
	seen := map[string]bool{}
	for _, p := range cfg.All() {
		if seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		pr := app.Provider{
			Name: p.Name, Dialect: string(p.Dialect), BaseURL: p.BaseURL, Auth: p.Auth,
		}
		switch {
		case p.Local:
			pr.Kind = "local"
		case regIDs[p.Name].ID != "":
			pr.Kind = "free"
		default:
			if _, ok := plans.Find(p.Name); ok {
				pr.Kind = "plan"
			} else {
				pr.Kind = "paid"
			}
		}
		// A registry or plan entry names a whole offer ("Z.ai GLM Coding Plan"),
		// which is the right label for the provider list. The catalogue and the
		// built-in names are plainer and come second.
		planName := ""
		if pe, ok := plans.Find(p.Name); ok {
			planName = pe.Name
		}
		pr.Title = firstNonEmpty(regIDs[p.Name].Name, planName, catNames[p.Name], displayNames[p.Name], p.Name)
		switch {
		case p.Local:
			state := "none"
			if localUp(p) {
				state = "ready"
			}
			pr.Accounts = []app.Account{{Label: "local", Kind: "local", State: state, Detail: p.BaseURL}}
		case p.Auth != "":
			if accountReady(p.Name) {
				pr.Accounts = []app.Account{{Label: "default", Kind: "signin", State: "ready"}}
			} else {
				pr.Accounts = []app.Account{{Label: "default", Kind: "signin", State: "none", Detail: "not signed in"}}
			}
		case keylessProvider(p):
			// A keyless offer (Kilo, OpenRouter's free tier) answers with no
			// account. It is not ready: only a provider with its own key is,
			// so a row that says ready always means a key is stored for it.
			pr.Accounts = []app.Account{{Label: "default", Kind: "keyless", State: "none", Detail: "no key stored; needs one to count as ready"}}
		}
		// The default account has no label part ("mistral"), later ones do
		// ("mistral.2"), so the empty label is the first key, not a skip.
		for _, a := range accountsOf(p.Name) {
			label := labelOf(a)
			if label == "" {
				label = "default"
			}
			pr.Accounts = append(pr.Accounts, app.Account{Label: label, Kind: "key", State: "ready"})
		}
		if len(pr.Accounts) == 0 {
			pr.Accounts = nil
		}
		for _, m := range w.Models(p.Name) {
			switch m.Verify {
			case app.Verified:
				pr.Verified++
			case app.Blocked, app.NoTools:
				pr.Blocked++
			case app.Unverified:
				pr.Unverified++
			}
		}
		out = append(out, pr)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := out[i].Ready(), out[j].Ready()
		if ri != rj {
			return ri
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// catalogueCache indexes the catalogue once per process. Parsing the 3 MB
// file cost seconds when every provider rebuilt it, which is what made the
// workspace take five seconds to open.
var (
	catalogueMu    sync.Mutex
	catalogueByID  map[string][]string
	catalogueCaps  map[string]map[string]catalog.ModelInfo
	catalogueStamp time.Time
	// liveMu holds model lists a provider answered with. they outrank the
	// catalogue, which lags a provider's own list and may not list a
	// provider at all.
	liveMu   sync.Mutex
	liveSeen = map[string][]string{}
)

// catalogueIndex returns the catalogue as provider -> models, re-read only
// when the file on disk changes.
func catalogueIndex() (map[string][]string, map[string]map[string]catalog.ModelInfo) {
	path := catalog.Path()
	info, statErr := os.Stat(path)
	catalogueMu.Lock()
	defer catalogueMu.Unlock()
	if catalogueByID != nil && statErr == nil && info.ModTime().Equal(catalogueStamp) {
		return catalogueByID, catalogueCaps
	}
	byID := map[string][]string{}
	caps := map[string]map[string]catalog.ModelInfo{}
	for _, e := range catalog.LoadFrom(path) {
		byID[e.ID] = e.Models
		if len(e.Caps) > 0 {
			caps[e.ID] = e.Caps
		}
	}
	catalogueByID, catalogueCaps = byID, caps
	if statErr == nil {
		catalogueStamp = info.ModTime()
	}
	return byID, caps
}

// StartRefresh is the first fetch when the provider screen opens: one call
// for the provider showing, so a key's models are on screen straight away
// instead of behind a keypress nobody knows about.
// Models lists what a provider serves, tool-capable entries first, with the
// cached verification state attached. The catalogue supplies the list; the
// cache says whether this key can actually use each entry.
func (w workspace) Models(name string) []app.Model {
	if name == "" {
		return nil
	}
	byID, caps := catalogueIndex()
	known := mergeModels(seenLive(name), byID[name])
	// One read of the cache for the whole list: reading and parsing it per
	// model was the other half of the slow open.
	states := cachedStates(name)
	var out []app.Model
	seen := make(map[string]bool, len(known))
	for _, raw := range known {
		m := cleanModelText(raw)
		if m == "" || seen[m] || !capableModel(name, m, caps[name]) {
			continue
		}
		seen[m] = true
		v := states[m]
		out = append(out, app.Model{ID: m, Verify: v.State, Note: cleanModelText(v.Note)})
	}
	// The provider's order is kept as sent: verified rows are marked, not
	// pulled to the top, so a check never makes the list jump under the
	// cursor. Only a catalogue-only list (no provider answer yet) is sorted,
	// so it is stable before the first fetch.
	if len(seenLive(name)) == 0 {
		sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	}
	return out
}

// rememberLive keeps a provider's own list for the rest of the process.
func rememberLive(name string, models []string) {
	liveMu.Lock()
	liveSeen[name] = models
	liveMu.Unlock()
}

func seenLive(name string) []string {
	liveMu.Lock()
	defer liveMu.Unlock()
	return liveSeen[name]
}

// mergeModels puts the provider's own list first, in its order, then the
// catalogue's entries it did not mention. A provider the catalogue does not
// carry still shows the models it answered with.
func mergeModels(live, known []string) []string {
	out := make([]string, 0, len(live)+len(known))
	seen := make(map[string]bool, len(live)+len(known))
	for _, group := range [][]string{live, known} {
		for _, m := range group {
			if m == "" || seen[m] {
				continue
			}
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}

// chatOnly keeps the models a coding session can use, in the provider's
// order. It uses the provider's own catalogue entry: the generic filter looks
// the model up under an empty provider name, finds nothing, then leans on a
// name heuristic that rejects nothing, while the same list later fails its
// capability check in Models and vanishes. (That is what left killed models
// "unverified": the rows never reached the screen.)
func chatOnly(provider string, models []string) []string {
	_, caps := catalogueIndex()
	var out []string
	seen := map[string]bool{}
	for _, raw := range models {
		m := cleanModelText(raw)
		if m == "" || seen[m] || !capableModel(provider, m, caps[provider]) {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	return out
}

// cleanModelText makes a model id or note safe to draw. The provider's own
// list is untrusted text: a control character there would run in the
// terminal that draws the row. Escape sequences go whole, then anything
// unprintable is dropped.
func cleanModelText(s string) string {
	s = stripEscapes(s)
	var b strings.Builder
	for _, r := range s {
		if r == '\t' || r == ' ' {
			b.WriteRune(' ')
		} else if unicode.IsPrint(r) {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// capableModel is codingCapableModel against an already-parsed catalogue.
func capableModel(provider string, model string, caps map[string]catalog.ModelInfo) bool {
	if c, ok := caps[model]; ok {
		return c.Tools
	}
	return codingCapableModel(provider, model)
}

// Refresh re-checks a provider against its stored key and answers more than
// once: first with the provider's own list as soon as it arrives, then once
// per probe that lands. The window fills in instead of waiting for the whole
// shortlist, which is what made a refresh look stuck for seconds.
func (w workspace) Refresh(ctx context.Context, name string) <-chan []app.Model {
	if w.noProbe {
		return nil
	}
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	var p provider.Provider
	for _, cand := range cfg.All() {
		if cand.Name == name {
			p = cand
			break
		}
	}
	if p.Name == "" || (!p.Local && readyKeyed(p, config.Keyed()) == 0) {
		return nil
	}
	key := ""
	if !p.Local {
		key, _ = fetchKey(cfg, p)
	}
	// Room for the whole shortlist at probeTimeout with four in flight.
	if _, has := ctx.Deadline(); !has {
		span := time.Duration(len(shortlist(seenLive(name), w.Models(name)))/4+2) * probeTimeout
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, min(span, 6*time.Minute))
		_ = cancel
	}
	ch := make(chan []app.Model, 64)
	go func() {
		defer close(ch)
		_ = forgetProvider(accountsOf(name))
		send := func() bool {
			select {
			case ch <- w.Models(name):
				return true
			case <-ctx.Done():
				return false
			}
		}
		// The provider's own list is the entitlement gate, and its order is
		// the order shown. When it cannot be reached, the catalogue's list is
		// what the window keeps, so it is never silently empty.
		if remote, err := liveModels(ctx, p, key); err == nil {
			if live := chatOnly(name, remote); len(live) > 0 {
				rememberLive(name, live)
				if !send() {
					return
				}
			}
		}
		candidates := shortlist(seenLive(name), w.Models(name))
		for range probeEach(ctx, p, name, key, candidates) {
			if !send() {
				return
			}
		}
	}()
	return ch
}

// shortlist picks the models whose answers are worth the request: the
// provider's own list when it gave one, otherwise the catalogue's, capped.
func shortlist(live []string, known []app.Model) []string {
	var out []string
	if len(live) > 0 {
		out = append(out, live...)
	} else {
		for _, m := range known {
			if m.Verify == app.Verified {
				continue
			}
			out = append(out, m.ID)
		}
	}
	if len(out) > verifyProbeMax {
		out = out[:verifyProbeMax]
	}
	return out
}

// configMu serializes the read-modify-write of the config file, which two
// tsunagi processes can reach at once (one saved a plan, another is polling).
var configMu sync.Mutex

// ReplacePlanTarget swaps one target for a list, keeping the other targets
// and their order: the plan row gets a new model without losing its place.
func (w workspace) ReplacePlanTarget(from string, to []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	plan := w.planOf(cfg)
	out := make([]string, 0, len(plan)+len(to))
	done := false
	for _, t := range plan {
		if t != from {
			out = append(out, t)
			continue
		}
		if !done {
			out = append(out, to...)
			done = true
		}
	}
	if !done {
		out = append(out, to...)
	}
	return (backend{}).SaveChain(out)
}

// SavePlan stores an ordered target list and points new sessions at it.
func (w workspace) SavePlan(targets []string) error {
	configMu.Lock()
	defer configMu.Unlock()
	return backend{}.SaveChain(targets)
}

// SaveKey stores a provider key and probes what it can serve.
func (w workspace) SaveKey(providerName, account, key string) error {
	if err := (backend{}).SaveKey(providerName, account, key); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	for _, p := range cfg.All() {
		if p.Name != providerName || p.Local {
			continue
		}
		acct := account
		if acct == "" {
			acct = providerName
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			live := liveChatModels(ctx, cfg, p)
			if len(live) == 0 {
				return
			}
			cands := live
			if len(cands) > verifyProbeMax {
				cands = cands[:verifyProbeMax]
			}
			probeModels(ctx, p, acct, key, cands)
		}()
		break
	}
	return nil
}

// NextAccount names the account a further key for a provider is stored as.
func (w workspace) NextAccount(name string) string { return backend{}.NextAccount(name) }

// stripProviderTargets drops every target belonging to one provider. A
// removed provider should not stay behind in the plan.
func stripProviderTargets(targets []string, provider string) []string {
	out := make([]string, 0, len(targets))
	for _, t := range targets {
		p := t
		if i := strings.Index(t, "/"); i > 0 {
			p = t[:i]
		}
		if p == provider {
			continue
		}
		out = append(out, t)
	}
	return out
}

// newUISettings stores the appearance the workspace chose and marks setup
// complete, keeping every other ui field as it was.
func (w workspace) SaveUI(ui app.UISettings) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	next := cfg.UI
	if ui.Theme != "" {
		next.Theme = ui.Theme
	}
	if ui.Look != "" {
		next.Look = ui.Look
	}
	if ui.IconColor != "" {
		next.IconColor = ui.IconColor
	}
	anim := ui.Anim
	next.Anim = &anim
	onboarded := true
	next.Onboarded = &onboarded
	return config.SetKey(config.Path(), "ui", next)
}

// CheckUpdate asks GitHub for the latest release and answers once with a
// one-line result.
func (w workspace) CheckUpdate(ctx context.Context) <-chan string {
	ch := make(chan string, 1)
	go func() {
		defer close(ch)
		if w.noProbe {
			ch <- "update check unavailable here"
			return
		}
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet,
			"https://api.github.com/repos/silent9669/tsunagi/releases/latest", nil)
		if err != nil {
			ch <- "could not check for updates"
			return
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "tsunagi")
		resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
		if err != nil {
			ch <- "could not reach GitHub; check your connection"
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			ch <- fmt.Sprintf("could not check for updates (GitHub answered HTTP %d)", resp.StatusCode)
			return
		}
		var rel struct {
			TagName string `json:"tag_name"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel) != nil || rel.TagName == "" {
			ch <- "could not read the latest release"
			return
		}
		ch <- updateMessage(version, rel.TagName)
	}()
	return ch
}

// updateMessage compares two version strings and says what to do next.
func updateMessage(current, latest string) string {
	cur := strings.TrimPrefix(strings.TrimSpace(current), "v")
	lat := strings.TrimPrefix(strings.TrimSpace(latest), "v")
	switch {
	case lat == "":
		return "could not read the latest release"
	case cur == lat:
		return "up to date (" + lat + ")"
	case cur == "dev" || cur == "":
		return "latest release is v" + lat + " (this is a dev build)"
	}
	return "v" + lat + " is available: brew upgrade --cask tsunagi"
}

// RemoveKeys forgets a provider entirely: every account's secret and its
// index entry. Removing a provider is meant to leave no key behind for it,
// so this removes all of them rather than the default one, and revokes a
// ChatGPT sign-in the way `tsunagi logout` does.
func (w workspace) RemoveKeys(name string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	var p provider.Provider
	for _, cand := range cfg.All() {
		if cand.Name == name {
			p = cand
			break
		}
	}
	if p.Name == "" {
		return fmt.Errorf("unknown provider %q", name)
	}
	accounts := accountsOf(name)
	if len(accounts) == 0 && !accountReady(name) {
		return fmt.Errorf("%s has no stored key", name)
	}
	if len(accounts) == 0 {
		accounts = []string{name}
	}
	var first error
	for _, acct := range accounts {
		if p.Auth == "chatgpt" {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			authErr := func() error {
				defer cancel()
				_, err := chatgptFor(labelOf(acct)).SignOut(ctx)
				return err
			}()
			if authErr != nil && first == nil {
				first = authErr
			}
		} else if err := keychain.Delete(acct); err != nil && first == nil {
			first = err
		}
		_ = config.SetKeyed(acct, false, "")
	}
	// Answers belong to the key that made them: a new key is a new tier, so
	// a removed provider starts unverified.
	_ = forgetProvider(accountsOf(name))
	verifyMu.Lock()
	st := loadVerify()
	for acct := range st.Accounts {
		if baseOf(acct) == name {
			delete(st.Accounts, acct)
		}
	}
	_ = saveVerify(st)
	verifyMu.Unlock()
	// A removed provider should not stay in the plan either: drop its targets
	// from the saved plan so the next session never tries them.
	if cfg2, err := config.Load(); err == nil {
		plan := w.planOf(cfg2)
		kept := stripProviderTargets(plan, name)
		if len(kept) != len(plan) {
			if err := (backend{}).SaveChain(kept); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}

// SyncCatalog refreshes the provider catalogue when it is missing or stale,
// in the background, and answers when it is done. A nil channel means there
// was nothing to do.
func (w workspace) SyncCatalog(ctx context.Context) <-chan error {
	return backend{}.SyncCatalog(ctx)
}

// Fix runs one check's repair.
func (w workspace) Fix(name string) error {
	switch name {
	case "config":
		_, err := config.Repair(config.Path())
		return err
	case "claude":
		return fmt.Errorf("install Claude Code first: npm i -g @anthropic-ai/claude-code")
	}
	return fmt.Errorf("%s has nothing to repair automatically", name)
}

// checks turns the doctor output into rows the status page can act on.
func (w workspace) checks() []app.Check {
	var out []app.Check
	for _, c := range doctorChecks() {
		row := app.Check{Name: c.name, OK: c.ok, Detail: c.detail}
		if !c.ok {
			switch c.name {
			case "config":
				row.Fix = "repair the config file"
			case "claude":
				row.Fix = "install Claude Code"
			}
		}
		out = append(out, row)
	}
	return out
}

// traffic reads this session's routing facts: usage per provider, the recent
// requests, and the circuits the router has open. Nothing here comes from
// Claude Code; it is the router's own record.
func (w workspace) traffic() ([]app.Usage, []app.Route, []app.Health) {
	dir, err := events.Dir()
	if err != nil {
		return nil, nil, nil
	}
	latest := events.Latest(dir)
	if latest == "" {
		return nil, nil, nil
	}
	evs := events.ReadAll(dir, time.Now().Add(-12*time.Hour))
	var ours []events.Event
	for _, e := range evs {
		if e.Path != "" || e.Provider != "" {
			ours = append(ours, e)
		}
	}
	usage := map[string]*app.Usage{}
	var order []string
	for _, e := range ours {
		k := e.Provider + "/" + e.Account
		u := usage[k]
		if u == nil {
			u = &app.Usage{Provider: e.Provider, Account: e.Account}
			usage[k] = u
			order = append(order, k)
		}
		u.Requests++
		u.In += e.In
		u.Out += e.Out
		if e.Status >= 400 {
			u.Failures++
		}
	}
	var list []app.Usage
	for _, k := range order {
		list = append(list, *usage[k])
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Requests > list[j].Requests })
	if len(list) > 20 {
		list = list[:20]
	}
	var routes []app.Route
	for _, e := range ours {
		routes = append(routes, app.Route{
			When: e.Time.Format("15:04:05"), Provider: e.Provider, Model: e.Model,
			Status: e.Status, Millis: e.Millis, Skipped: e.Skipped, Via: e.Via,
		})
	}
	if len(routes) > 40 {
		routes = routes[len(routes)-40:]
	}
	return list, routes, nil
}

// localUp reports whether a local server is answering. Without this every
// local entry counts as ready, and a plan can start on a server that is not
// running.
func localUp(p provider.Provider) bool {
	u, err := url.Parse(p.BaseURL)
	if err != nil || u.Host == "" {
		return false
	}
	conn, err := net.DialTimeout("tcp", u.Host, 300*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// accountReady reports whether a provider's default account has a key or a
// stored sign-in.
func accountReady(name string) bool {
	for _, a := range accountsOf(name) {
		if keychain.Has(a) {
			return true
		}
	}
	return false
}
