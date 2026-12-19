package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/silent9669/tsunagi/internal/tui/app"
)

func TestStripProviderTargets(t *testing.T) {
	plan := []string{"mistral/mistral-large-latest", "tokenharbor/deepseek-v4", "mistral/mistral-small"}
	got := stripProviderTargets(plan, "mistral")
	if len(got) != 1 || got[0] != "tokenharbor/deepseek-v4" {
		t.Fatalf("kept = %v, want only tokenharbor", got)
	}
	if got := stripProviderTargets(plan, "nobody"); len(got) != len(plan) {
		t.Errorf("unrelated provider changed the plan: %v", got)
	}
	if got := stripProviderTargets([]string{"mistral/m"}, "mistral"); len(got) != 0 {
		t.Errorf("last target = %v, want empty", got)
	}
	// a plain model with no provider prefix is never matched by a provider name
	if got := stripProviderTargets([]string{"plain-model"}, "mistral"); len(got) != 1 {
		t.Errorf("plain model was dropped: %v", got)
	}
}

func TestUpdateMessage(t *testing.T) {
	cases := []struct {
		cur, latest, want string
	}{
		{"0.14.0", "v0.14.0", "up to date (0.14.0)"},
		{"0.14.0", "v0.15.0", "v0.15.0 is available: brew upgrade --cask tsunagi"},
		{"dev", "v0.15.0", "latest release is v0.15.0 (this is a dev build)"},
		{"0.14.0", "", "could not read the latest release"},
	}
	for _, c := range cases {
		if got := updateMessage(c.cur, c.latest); got != c.want {
			t.Errorf("updateMessage(%q,%q) = %q, want %q", c.cur, c.latest, got, c.want)
		}
	}
}

func TestCleanModelTextRejectsAllControl(t *testing.T) {
	if got := cleanModelText("ok-model\x1b]0;x\x07\u009b"); strings.ContainsAny(got, "\x1b\x07\u009b") {
		t.Errorf("control survived: %q", got)
	}
}

// TestTheIntroSettingIsStoredOnItsOwn: turning the intro off is saved beside
// animation, and a config that has never mentioned it keeps the intro on.
func TestTheIntroSettingIsStoredOnItsOwn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".config", "tsunagi")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"ui":{"anim":true,"onboarded":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// never mentioned: the intro is on
	w := workspace{noProbe: true}
	if !w.Snapshot().UI.Intro {
		t.Fatal("a config that does not mention the intro has it off")
	}
	// turning it off leaves animation on
	anim := true
	if err := w.SaveUI(app.UISettings{Theme: "colour", Look: "braille", IconColor: "accent", Anim: anim, Intro: false, Onboarded: true}); err != nil {
		t.Fatal(err)
	}
	ui := w.Snapshot().UI
	if ui.Intro || !ui.Anim {
		t.Fatalf("after turning the intro off: intro=%v anim=%v, want off and on", ui.Intro, ui.Anim)
	}
	// turning it back on removes the setting again
	if err := w.SaveUI(app.UISettings{Theme: "colour", Look: "braille", IconColor: "accent", Anim: anim, Intro: true, Onboarded: true}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), `"intro"`) {
		t.Errorf("an on intro was written to the file: %s", b)
	}
}
