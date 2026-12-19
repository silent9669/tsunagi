package main

import (
	"strings"
	"testing"
)

// TestCleanModelText: a provider's model list is untrusted, and ids and notes
// are drawn in the terminal and cached. Nothing invisible survives.
func TestCleanModelText(t *testing.T) {
	got := cleanModelText("mistral\x1b[31m-large\x07-\u009bmodel\r\n")
	for _, bad := range []string{"\x1b", "\x07", "\u009b", "\r", "\n"} {
		if strings.Contains(got, bad) {
			t.Errorf("kept %q in %q", bad, got)
		}
	}
	if !strings.Contains(got, "mistral-large-model") {
		t.Errorf("text was mangled: %q", got)
	}
	if got := cleanModelText("\x1b\x1b"); got != "" {
		t.Errorf("an all-control id = %q, want empty", got)
	}
}
