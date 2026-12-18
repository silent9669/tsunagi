package modplugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPrepareUnpacksAValidPlugin checks the embedded mod lands as the three
// files Claude Code needs, with contents the plugin validator accepts.
func TestPrepareUnpacksAValidPlugin(t *testing.T) {
	dir := t.TempDir()
	out, err := Prepare(filepath.Join(dir, "mod-123"))
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".claude-plugin/plugin.json", "hooks/hooks.json", "hooks/register.js"} {
		if _, err := os.Stat(filepath.Join(out, rel)); err != nil {
			t.Fatalf("%s missing: %v", rel, err)
		}
	}
	var manifest struct {
		Name string `json:"name"`
	}
	b, _ := os.ReadFile(filepath.Join(out, ".claude-plugin", "plugin.json"))
	if err := json.Unmarshal(b, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Name != "tsunagi" {
		t.Errorf("manifest name = %q, want tsunagi", manifest.Name)
	}
	var hooks struct {
		Modules []string `json:"modules"`
	}
	b, _ = os.ReadFile(filepath.Join(out, "hooks", "hooks.json"))
	if err := json.Unmarshal(b, &hooks); err != nil {
		t.Fatal(err)
	}
	if len(hooks.Modules) != 1 || hooks.Modules[0] != "./register.js" {
		t.Errorf("modules = %v, want ./register.js", hooks.Modules)
	}
}

// TestPrepareReplacesAnEarlierCopy keeps a reload from stacking a second copy
// of the mod next to the first.
func TestPrepareReplacesAnEarlierCopy(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mod-1")
	out, err := Prepare(dir)
	if err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(out, "hooks", "stray.js")
	if err := os.WriteFile(stray, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Fatal("a stale file survived the second prepare")
	}
}

// TestModIsInertOutsideTsunagi guards the promise: the module must never
// read anything unless the session was started by tsunagi.
func TestModIsInertOutsideTsunagi(t *testing.T) {
	b, err := files.ReadFile("mod/hooks/register.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, "ANTHROPIC_BASE_URL") {
		t.Fatal("the module must take its router address from ANTHROPIC_BASE_URL")
	}
	for _, banned := range []string{".claude/settings", "stats-cache", "transcript_path"} {
		if strings.Contains(src, banned) {
			t.Errorf("the module reaches %q; a mod must not read Claude Code's own data", banned)
		}
	}
}
