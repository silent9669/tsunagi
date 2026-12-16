package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// Repair removes combo targets the loader rejects: empty entries, duplicates,
// nested combos and malformed names. A combo left empty is removed, together
// with references that would point at it. The file is rewritten only when
// something changed; unknown keys are preserved. It returns what changed in
// plain language.
func Repair(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	comboNames := map[string]bool{}
	for name := range f.Combos {
		comboNames[name] = true
	}
	var notes []string
	changed := false
	fixed := map[string]Combo{}
	removed := map[string]bool{}
	for name, c := range f.Combos {
		seen := map[string]bool{}
		var targets []string
		for _, raw := range c.Targets {
			t := strings.TrimSpace(raw)
			switch {
			case t == "":
				notes = append(notes, fmt.Sprintf("combo %q: removed an empty target", name))
			case seen[t]:
				notes = append(notes, fmt.Sprintf("combo %q: removed duplicate target %q", name, t))
			case t == name:
				notes = append(notes, fmt.Sprintf("combo %q: removed self-target %q", name, t))
			default:
				if err := checkComboTarget(t, comboNames); err != nil {
					notes = append(notes, fmt.Sprintf("combo %q: removed %v", name, err))
					break
				}
				seen[t] = true
				targets = append(targets, t)
				continue
			}
			changed = true
		}
		if len(c.Weights) > 0 {
			for target := range c.Weights {
				if !seen[target] {
					notes = append(notes, fmt.Sprintf("combo %q: removed weight for %q", name, target))
					delete(c.Weights, target)
					changed = true
				}
			}
			if len(c.Weights) == 0 {
				c.Weights = nil
			}
		}
		if !slices.Equal(targets, c.Targets) {
			c.Targets = targets
			changed = true
		}
		if len(targets) == 0 {
			notes = append(notes, fmt.Sprintf("combo %q: removed the empty combo", name))
			removed[name] = true
			changed = true
			continue
		}
		fixed[name] = c
	}
	if !changed {
		return nil, nil
	}

	if len(fixed) == 0 {
		delete(doc, "combos")
	} else {
		raw, err := json.Marshal(fixed)
		if err != nil {
			return nil, err
		}
		doc["combos"] = raw
	}
	if removed[f.Model] {
		delete(doc, "model")
		notes = append(notes, fmt.Sprintf("model: cleared %q because its combo was removed", f.Model))
	}
	if removed[f.ClaudeFallback] {
		delete(doc, "claude_fallback")
		notes = append(notes, fmt.Sprintf("claude_fallback: cleared %q because its combo was removed", f.ClaudeFallback))
	}
	if len(f.Tiers) > 0 {
		tiers := map[string]string{}
		for k, v := range f.Tiers {
			if removed[v] {
				notes = append(notes, fmt.Sprintf("tiers.%s: cleared %q because its combo was removed", k, v))
				continue
			}
			tiers[k] = v
		}
		setStringMap(doc, "tiers", tiers)
	}
	if len(f.Scenarios) > 0 {
		scenarios := map[string]string{}
		for k, v := range f.Scenarios {
			if removed[v] {
				notes = append(notes, fmt.Sprintf("scenarios.%s: cleared %q because its combo was removed", k, v))
				continue
			}
			scenarios[k] = v
		}
		setStringMap(doc, "scenarios", scenarios)
	}
	backup := path + ".bak"
	if err := os.WriteFile(backup, b, 0o600); err != nil {
		return nil, fmt.Errorf("%s: %w", backup, err)
	}
	if err := os.Chmod(backup, 0o600); err != nil {
		return nil, fmt.Errorf("%s: %w", backup, err)
	}
	if err := writeDoc(path, doc); err != nil {
		return nil, err
	}
	return notes, nil
}

func setStringMap(doc map[string]json.RawMessage, key string, values map[string]string) {
	if len(values) == 0 {
		delete(doc, key)
		return
	}
	if raw, err := json.Marshal(values); err == nil {
		doc[key] = raw
	}
}
