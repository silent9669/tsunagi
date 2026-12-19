package main

import (
	"strings"
	"testing"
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
