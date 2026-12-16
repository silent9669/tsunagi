package main

import (
	"strings"
	"testing"

	"github.com/silent9669/tsunagi/internal/config"
)

func has(env []string, kv string) bool {
	for _, e := range env {
		if e == kv {
			return true
		}
	}
	return false
}

func TestSessionModelEnvLaunchModel(t *testing.T) {
	env := []string{"PATH=/bin", "ANTHROPIC_MODEL=old", "ANTHROPIC_CUSTOM_MODEL_OPTION=old"}
	out := sessionModelEnv(env, config.Config{Model: "mistral/large"})
	for _, want := range []string{
		"ANTHROPIC_MODEL=mistral/large",
		"ANTHROPIC_CUSTOM_MODEL_OPTION=mistral/large",
		"ANTHROPIC_CUSTOM_MODEL_OPTION_NAME=mistral/large",
	} {
		if !has(out, want) {
			t.Fatalf("missing %s in %v", want, out)
		}
	}
	if has(out, "ANTHROPIC_MODEL=old") || has(out, "ANTHROPIC_CUSTOM_MODEL_OPTION=old") {
		t.Fatalf("stale values kept: %v", out)
	}
	if !has(out, "PATH=/bin") {
		t.Fatal("unrelated env dropped")
	}
}

func TestSessionModelEnvTiers(t *testing.T) {
	out := sessionModelEnv([]string{"A=1"}, config.Config{
		Tiers: map[string]string{"sonnet": "free/auto", "haiku": "groq/fast"},
	})
	for _, want := range []string{
		"ANTHROPIC_DEFAULT_SONNET_MODEL=free/auto",
		"ANTHROPIC_DEFAULT_HAIKU_MODEL=groq/fast",
	} {
		if !has(out, want) {
			t.Fatalf("missing %s in %v", want, out)
		}
	}
	for _, e := range out {
		if strings.HasPrefix(e, "ANTHROPIC_DEFAULT_OPUS_MODEL=") {
			t.Fatalf("unset tier must not be pinned: %v", out)
		}
	}
}

func TestSessionModelEnvEmpty(t *testing.T) {
	env := []string{"ANTHROPIC_MODEL=mine"}
	out := sessionModelEnv(env, config.Config{})
	if !has(out, "ANTHROPIC_MODEL=mine") {
		t.Fatal("user's own env must pass through when no launch model is set")
	}
}
