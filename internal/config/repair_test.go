package config

import (
	"os"
	"strings"
	"testing"
)

func TestRepairDropsBadTargetsAndKeepsValidCombo(t *testing.T) {
	p := writeConfig(t, `{
		"model": "free/auto",
		"combos": {
			"free/auto": {"targets": ["free/auto", "", "openrouter/good", "openrouter/good"], "weights": {"openrouter/good": 2, "free/auto": 9}, "strategy": "weighted"},
			"other": {"targets": ["groq/x"]}
		},
		"custom": {"keep": true}
	}`)
	notes, err := Repair(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) == 0 {
		t.Fatal("repair reported no changes")
	}
	cfg, err := LoadFrom(p)
	if err != nil {
		t.Fatal(err)
	}
	got := cfg.Combos["free/auto"].Targets
	if len(got) != 1 || got[0] != "openrouter/good" {
		t.Fatalf("targets = %v", got)
	}
	if cfg.Model != "free/auto" {
		t.Fatalf("model = %q", cfg.Model)
	}
	if cfg.Combos["free/auto"].Weights["free/auto"] != 0 {
		t.Fatalf("stale weight kept: %+v", cfg.Combos["free/auto"].Weights)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), `"custom"`) {
		t.Fatalf("unknown key lost:\n%s", b)
	}
}

func TestRepairRemovesEmptyComboAndReferences(t *testing.T) {
	p := writeConfig(t, `{
		"model": "free/auto",
		"claude_fallback": "free/auto",
		"tiers": {"haiku": "free/auto", "sonnet": "groq/x"},
		"scenarios": {"think": "free/auto", "web_search": "groq/x"},
		"combos": {"free/auto": {"targets": ["free/auto", ""]}}
	}`)
	notes, err := Repair(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) == 0 {
		t.Fatal("repair reported no changes")
	}
	cfg, err := LoadFrom(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.Combos["free/auto"]; ok {
		t.Fatal("empty combo survived")
	}
	if cfg.Model != "" || cfg.ClaudeFallback != "" {
		t.Fatalf("references not cleared: model=%q fallback=%q", cfg.Model, cfg.ClaudeFallback)
	}
	if cfg.Tiers["haiku"] != "" || cfg.Scenarios["think"] != "" {
		t.Fatalf("tier/scenario references not cleared: %+v %+v", cfg.Tiers, cfg.Scenarios)
	}
	if cfg.Tiers["sonnet"] != "groq/x" || cfg.Scenarios["web_search"] != "groq/x" {
		t.Fatalf("valid references lost: %+v %+v", cfg.Tiers, cfg.Scenarios)
	}
}

func TestRepairLeavesValidConfigUntouched(t *testing.T) {
	body := `{"combos":{"ok":{"targets":["groq/x"]}},"model":"ok"}`
	p := writeConfig(t, body)
	before, _ := os.ReadFile(p)
	notes, err := Repair(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 0 {
		t.Fatalf("notes = %v", notes)
	}
	after, _ := os.ReadFile(p)
	if string(before) != string(after) {
		t.Fatalf("valid config rewritten:\n%s", after)
	}
}
