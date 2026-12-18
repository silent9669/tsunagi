// Package modplugin carries tsunagi's Claude Code mod inside the binary and
// unpacks it for the one session tsunagi starts. A plain `claude` never sees
// it: the directory is created under the per-session state dir, passed with
// --plugin-dir, and removed when the session ends.
package modplugin

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed all:mod
var files embed.FS

// Version is the mod's own version, shown in its manifest.
var Version = "0.13.0"

// Prepare writes the mod under dir and returns its path, ready for
// --plugin-dir. Re-running it replaces the unpacked copy.
func Prepare(dir string) (string, error) {
	out := filepath.Join(dir, "claude-mod")
	if err := os.RemoveAll(out); err != nil {
		return "", err
	}
	err := fs.WalkDir(files, "mod", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel("mod", path)
		if err != nil {
			return err
		}
		target := filepath.Join(out, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		b, err := files.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o600)
	})
	if err != nil {
		return "", fmt.Errorf("prepare tsunagi mod: %w", err)
	}
	return out, nil
}
