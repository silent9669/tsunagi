// Package keyprefix guesses which provider an API key belongs to from its
// prefix. Only unambiguous prefixes ever return a name; the key itself is
// never logged or returned.
package keyprefix

import (
	"errors"
	"strings"
)

// ErrClaudeKey marks a Claude key: Claude uses the user's own login.
var ErrClaudeKey = errors.New("Claude uses your own login, not a key")

var prefixes = []struct {
	prefix string
	name   string
}{
	{"sk-or-v1-", "openrouter"},
	{"gsk_", "groq"},
	{"nvapi-", "nvidia"},
	{"xai-", "xai"},
	{"csk-", "cerebras"},
	{"pplx-", "perplexity"},
	{"fw_", "fireworks"},
	{"thk_live_", "tokenharbor"},
	{"hf_", "huggingface"},
	{"sk-proj-", "openai"},
	{"oc_sk_", "opencode-go"},
	{"oc_sk_", "opencode"},
	{"sk-sp-", "alibaba-coding-plan"},
	{"sk-cp-", "minimax"},
}

// Detect returns the provider names a key's prefix names, in table order; a
// prefix can name more than one provider (a plan and the pay-as-you-go
// endpoint share it). A Claude key (sk-ant-...) and anything unrecognised
// return none.
func Detect(key string) []string {
	key = strings.TrimSpace(key)
	if key == "" || strings.HasPrefix(key, "sk-ant-") {
		return nil
	}
	if strings.HasPrefix(key, "AIza") && len(key) == 39 {
		return []string{"google"}
	}
	var out []string
	for _, p := range prefixes {
		if strings.HasPrefix(key, p.prefix) {
			out = append(out, p.name)
		}
	}
	return out
}

// Known reports whether this table can recognise keys for provider. Custom
// provider names are deliberately outside it: a user-run gateway may validly
// accept another provider's key even when its name differs.
func Known(provider string) bool {
	if provider == "google" {
		return true
	}
	for _, p := range prefixes {
		if p.name == provider {
			return true
		}
	}
	return false
}

// Check is Detect with the Claude refusal as an error.
func Check(key string) ([]string, error) {
	if strings.HasPrefix(strings.TrimSpace(key), "sk-ant-") {
		return nil, ErrClaudeKey
	}
	return Detect(key), nil
}
