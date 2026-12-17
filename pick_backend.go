package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/silent9669/tsunagi/internal/catalog"
	"github.com/silent9669/tsunagi/internal/config"
	"github.com/silent9669/tsunagi/internal/events"
	"github.com/silent9669/tsunagi/internal/free"
	"github.com/silent9669/tsunagi/internal/plans"
	"github.com/silent9669/tsunagi/internal/router"

	"github.com/silent9669/tsunagi/internal/tui/app"
)

// PickModels is the launch-model list: configured combos, then catalogue
// models for providers that can already serve them.
// Unconfigured providers stay in the provider browser instead of filling the
// launch list with rows that cannot start.
func (b backend) PickModels() []app.PickRow {
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	models := map[string][]string{}
	for _, e := range catalog.Load() {
		models[e.ID] = e.Models
	}
	used := launchModelUse()
	freeData := map[string]string{}
	for _, e := range free.Registry() {
		freeData[e.ID] = e.Data
	}
	var out []app.PickRow
	var combos []string
	for n := range cfg.Combos {
		combos = append(combos, n)
	}
	sort.Strings(combos)
	for _, n := range combos {
		out = append(out, app.PickRow{
			Name: n, Label: n, State: app.StateReady,
			Note: comboNote(cfg.Combos[n]), Used: 50 + used[n],
			Targets: append([]string{}, cfg.Combos[n].Targets...),
		})
	}
	keyedAccounts := config.Keyed()
	for _, p := range cfg.All() {
		// The provider-scoped model list is not the whole catalogue:
		// unconfigured providers stay in the provider browser where their key
		// state and limits are visible. Once a provider is usable its full
		// model list is searchable here.
		if !(p.Local || readyKeyed(p, keyedAccounts) > 0 || keylessProvider(p)) {
			continue
		}
		st := app.StateReady
		baseUsed := 20
		if keylessProvider(p) && readyKeyed(p, keyedAccounts) == 0 {
			st = app.StateFree
			baseUsed = 5 // a keyless firehose never buries keyed providers
		}
		for _, m := range models[p.Name] {
			if !codingCapableModel(p.Name, m) {
				continue
			}
			var facts []string
			if keylessProvider(p) && freeData[p.Name] != "" {
				facts = append(facts, freeData[p.Name]) // data policy is essential before a free row is chosen
			}
			if c, ok := catalog.Caps(p.Name, m); ok && c.Context > 0 {
				facts = append(facts, itoa(c.Context/1000)+"k")
			}
			note := strings.Join(facts, " · ")
			out = append(out, app.PickRow{
				Name: p.Name + "/" + m, Label: p.Name + "/" + m,
				Prov: p.Name, State: st, Note: note, Used: baseUsed + used[p.Name+"/"+m],
			})
		}
	}
	return out
}

// codingCapableModel filters models Claude Code cannot use well. Catalogue
// tool-call data wins when present; without it the name heuristic removes
// the obvious non-chat entries a /models endpoint returns (embeddings, OCR,
// transcription, rerankers) while unusual chat models stay visible.
func codingCapableModel(providerName, model string) bool {
	if c, ok := catalog.Caps(providerName, model); ok {
		return c.Tools
	}
	m := strings.ToLower(model)
	for _, bad := range []string{
		"embed", "ocr", "moderation", "rerank", "transcribe", "tts",
		"speech", "whisper", "voxtral", "fim", "classify",
	} {
		if strings.Contains(m, bad) {
			return false
		}
	}
	return true
}

// launchModelUse ranks requested model names by their newest routed event.
// Events are oldest first; each newer sighting replaces the rank, so exact
// launch names (including combo names) rise above the static combo/provider
// ordering without hiding rows that have never been used.
func launchModelUse() map[string]int {
	dir, err := events.Dir()
	if err != nil {
		return nil
	}
	out := map[string]int{}
	for i, e := range events.ReadAll(dir, time.Now().Add(-7*24*time.Hour)) {
		if e.Model != "" {
			out[e.Model] = 1000 + i
		}
	}
	return out
}

func comboNote(c config.Combo) string {
	switch len(c.Targets) {
	case 0:
		return "combo, empty"
	case 1:
		return "combo, 1 target"
	}
	return "combo, " + itoa(len(c.Targets)) + " targets"
}

var builtinDisplayNames = map[string]string{
	"chatgpt":     "ChatGPT",
	"deepseek":    "DeepSeek",
	"fireworks":   "Fireworks",
	"llamacpp":    "llama.cpp",
	"lmstudio":    "LM Studio",
	"mistral":     "Mistral",
	"moonshot":    "Moonshot",
	"openai":      "OpenAI",
	"qwen":        "Qwen",
	"together":    "Together",
	"tokenharbor": "Token Harbor",
	"vllm":        "vLLM",
	"xai":         "xAI",
}

// PickProviders is the provider browser: catalogue and built-in names with
// the facts needed to choose one — whether it is usable, what kind of access
// it is, and the short limits/price/endpoint note.
func (b backend) PickProviders() []app.ProviderStub {
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	regIDs := map[string]free.Entry{}
	for _, e := range free.Registry() {
		regIDs[e.ID] = e
	}
	catalogNames := map[string]string{}
	for _, e := range catalog.Load() {
		catalogNames[e.ID] = e.Name
	}
	var out []app.ProviderStub
	seen := map[string]bool{}
	keyedAccounts := config.Keyed()
	for _, p := range cfg.All() {
		if seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		keyless := keylessProvider(p)
		hasKey := readyKeyed(p, keyedAccounts) > 0
		stub := app.ProviderStub{
			Name: p.Name, HasKey: hasKey, Keyless: keyless,
			Ready: p.Local || hasKey || keyless, Auth: p.Auth,
		}
		switch {
		case p.Local:
			stub.Kind = "local"
			stub.Detail = p.BaseURL
		case regIDs[p.Name].ID != "":
			e := regIDs[p.Name]
			stub.Kind = "free"
			stub.Label = e.Name
			stub.Detail = e.Data
		default:
			if pe, ok := plans.Find(p.Name); ok {
				stub.Kind = "plan"
				stub.Label = pe.Name
				stub.Detail = pe.Price
			} else {
				stub.Kind = "paid"
			}
		}
		if stub.Label == "" {
			stub.Label = catalogNames[p.Name]
		}
		if stub.Label == "" {
			stub.Label = builtinDisplayNames[p.Name]
		}
		out = append(out, stub)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// SaveChain writes an ordered target list and points new sessions at it.
// Claude is special: it has no provider key and no usable opaque model name,
// so a Claude-first chain becomes the normal Claude route with
// claude_fallback behind it. Other chains become a priority combo. One
// non-Claude target is saved as a plain model, keeping the config readable.
func (b backend) SaveChain(targets []string) error {
	clean, err := cleanChain(targets)
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	// Combos cannot contain combos. A single combo name is legitimate — it
	// simply becomes the launch model — but adding fallbacks around one must
	// use its flattened targets instead. The picker expands rows for this;
	// this check is the backend invariant.
	if len(clean) > 1 {
		for _, target := range clean {
			if _, nested := cfg.Combos[target]; nested {
				return fmt.Errorf("combo %q cannot be nested in a new chain", target)
			}
		}
	}
	path := config.Path()
	if len(clean) == 0 {
		return config.SetKeys(path, map[string]any{"model": nil, "claude_fallback": nil})
	}
	if clean[0] == app.ClaudeModel {
		values := map[string]any{"model": nil}
		fallbacks := clean[1:]
		switch len(fallbacks) {
		case 0:
			values["claude_fallback"] = nil
		case 1:
			values["claude_fallback"] = fallbacks[0]
		default:
			name := availableComboName("claude/auto", fallbacks, cfg.Combos)
			if err := config.SetCombo(path, name, fallbacks); err != nil {
				return err
			}
			values["claude_fallback"] = name
		}
		return config.SetKeys(path, values)
	}
	head := clean[0]
	if len(clean) == 1 {
		return config.SetKey(path, "model", head)
	}
	name := chainComboName(head, clean, cfg.Combos)
	if err := config.SetCombo(path, name, clean); err != nil {
		return err
	}
	return config.SetKey(path, "model", name)
}

// chainComboName derives the stable "<provider>/auto" name, but never a
// name that is itself one of the targets or an existing combo with different
// targets. Numeric suffixes keep the name readable and collision-free.
func chainComboName(head string, targets []string, combos map[string]config.Combo) string {
	base := head
	if i := strings.Index(head, "/"); i > 0 {
		base = head[:i] + "/auto"
	}
	return availableComboName(base, targets, combos)
}

func availableComboName(base string, targets []string, combos map[string]config.Combo) string {
	for n := 1; ; n++ {
		name := base
		if n > 1 {
			name = base + "-" + itoa(n)
		}
		if slices.Contains(targets, name) {
			continue // a combo can never contain itself
		}
		if existing, ok := combos[name]; ok && !slices.Equal(existing.Targets, targets) {
			continue // never overwrite a hand-written combo with different targets
		}
		return name
	}
}

// cleanChain trims, deduplicates and validates the targets the chain screen
// can produce. Empty rows never reach the config: they used to corrupt it.
func cleanChain(targets []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(targets))
	for _, raw := range targets {
		target := strings.TrimSpace(raw)
		if target == "" {
			continue
		}
		if strings.ContainsAny(target, " \t\r\n") {
			return nil, fmt.Errorf("bad model name %q", target)
		}
		if seen[target] {
			continue
		}
		if len(out) > 0 && target == app.ClaudeModel {
			return nil, fmt.Errorf("Claude can only be the primary target; use claude/<claude-model> for an explicit Claude fallback")
		}
		seen[target] = true
		out = append(out, target)
	}
	return out, nil
}

// NextAccount names the next key for a provider that already has one, so a
// second account is added beside the first: "tokenharbor.2". The router
// already tries every account of a target before its fallback.
func (b backend) NextAccount(providerName string) string {
	taken := map[string]bool{}
	for _, a := range accountsOf(providerName) {
		taken[labelOf(a)] = true
	}
	for n := 2; ; n++ {
		label := itoa(n)
		if !taken[label] {
			return router.Account(providerName, label)
		}
	}
}

// PollStates re-reads which providers have a key, so the picker's pills can
// refresh after a login without a full reload.
func (b backend) PollStates() map[string]app.State {
	out := map[string]app.State{}
	for _, row := range b.Snapshot().Providers {
		switch {
		case row.Keyless:
			out[row.Name] = app.StateFree
		case row.Ready:
			out[row.Name] = app.StateReady
		default:
			out[row.Name] = app.StateNoKey
		}
	}
	return out
}

// itoa avoids pulling strconv into a file that only needs this.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
