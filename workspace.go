package main

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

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
			pr.Accounts = []app.Account{{Label: "default", Kind: "keyless", State: "ready"}}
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

// Models lists what a provider serves, tool-capable entries first, with the
// cached verification state attached. The catalogue supplies the list; the
// cache says whether this key can actually use each entry.
func (w workspace) Models(name string) []app.Model {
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
	if p.Name == "" {
		return nil
	}
	catalogue := map[string][]string{}
	for _, e := range catalog.Load() {
		catalogue[e.ID] = e.Models
	}
	account := name
	seen := map[string]bool{}
	var out []app.Model
	for _, m := range catalogue[name] {
		if seen[m] || !codingCapableModel(name, m) {
			continue
		}
		seen[m] = true
		state, note, _ := modelState(account, m)
		out = append(out, app.Model{ID: m, Verify: state, Note: note})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Verify != out[j].Verify {
			return out[i].Verify < out[j].Verify
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Refresh re-checks a provider's shortlist against its stored key, in the
// background, and answers when it is done.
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
	ch := make(chan []app.Model, 1)
	go func() {
		defer close(ch)
		_ = forgetProvider(accountsOf(name))
		// The provider's own list is the entitlement gate: anything it omits
		// is not offered to this key at all.
		live := liveChatModels(ctx, cfg, p)
		candidates := shortlist(live, w.Models(name))
		if len(candidates) > 0 {
			probeModels(ctx, p, name, key, candidates)
		}
		select {
		case ch <- w.Models(name):
		case <-ctx.Done():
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
