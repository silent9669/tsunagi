package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/silent9669/tsunagi/internal/config"
	"github.com/silent9669/tsunagi/internal/router"
)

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
	// use its flattened targets instead.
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
	if clean[0] == claudeModel {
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

// chainComboName derives the stable "<provider>/auto" name, but never a name
// that is itself one of the targets or an existing combo with different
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

// cleanChain trims, deduplicates and validates the targets the plan screen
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
		if len(out) > 0 && target == claudeModel {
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
