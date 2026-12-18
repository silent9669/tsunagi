package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestModArgsStartThePluginDirectory makes the launched Claude Code load the
// tsunagi mod from this session's private directory.
func TestModArgsStartThePluginDirectory(t *testing.T) {
	base := t.TempDir()
	t.Setenv("HOME", base)
	dir := filepath.Join(base, "Library", "Caches", "tsunagi")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	got := modArgs([]string{"-p", "hi"})
	if len(got) < 3 || got[0] != "--plugin-dir" {
		t.Fatalf("args = %v, want --plugin-dir first", got)
	}
	if !strings.HasPrefix(got[1], dir) {
		t.Errorf("plugin dir = %q, want it under %q", got[1], dir)
	}
	if _, err := os.Stat(filepath.Join(got[1], ".claude-plugin", "plugin.json")); err != nil {
		t.Errorf("the mod was not unpacked: %v", err)
	}
	if got[2] != "-p" || got[3] != "hi" {
		t.Errorf("the original args were lost: %v", got)
	}
}

// TestModArgsLeaveTheUserAlone covers the two ways a session must not change:
// TSUNAGI_NO_MOD, and a plugin dir the user passed themselves.
func TestModArgsLeaveTheUserAlone(t *testing.T) {
	own := []string{"--plugin-dir", "/x", "a"}
	if got := modArgs(own); strings.Join(got, " ") != strings.Join(own, " ") {
		t.Errorf("own plugin dir was replaced: %v", got)
	}
	t.Setenv("TSUNAGI_NO_MOD", "1")
	if got := modArgs([]string{"a"}); len(got) != 1 {
		t.Errorf("TSUNAGI_NO_MOD still injected: %v", got)
	}
}

// TestSweepModsDropsDeadLaunches keeps the cache from collecting a copy of
// the mod per crashed session, without touching the running one.
func TestSweepModsDropsDeadLaunches(t *testing.T) {
	base := t.TempDir()
	live := filepath.Join(base, "mod-"+itoa(os.Getpid()))
	dead := filepath.Join(base, "mod-999999")
	for _, d := range []string{live, dead} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	sweepMods(base)
	if _, err := os.Stat(live); err != nil {
		t.Errorf("the running session's mod was swept: %v", err)
	}
	if _, err := os.Stat(dead); !os.IsNotExist(err) {
		t.Error("a dead session's mod survived the sweep")
	}
}
