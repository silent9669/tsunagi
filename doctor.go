package main

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/silent9669/tsunagi/internal/catalog"
	"github.com/silent9669/tsunagi/internal/claudecfg"
	"github.com/silent9669/tsunagi/internal/config"
	"github.com/silent9669/tsunagi/internal/events"

	"github.com/silent9669/tsunagi/internal/ui"
)

// doctorRow is one check's outcome; detail is the good news or the fix.
type doctorRow struct {
	name, detail string
	ok           bool
}

// cmdDoctor checks the things a launch depends on and says what to fix.
// --fix first removes malformed combo targets and dead references from the
// config, keeping the pre-repair file as config.json.bak.
func cmdDoctor(t *ui.Term, args []string) int {
	args, fix := popFlag(args, "--fix")
	if len(args) != 0 {
		return fail(t, "usage: tsunagi doctor [--fix]")
	}
	if fix {
		notes, err := config.Repair(config.Path())
		if err != nil {
			return fail(t, "%v", err)
		}
		if len(notes) == 0 {
			t.Printf("  %s\n", t.Dim("config already clean"))
		} else {
			t.Printf("  %s config repaired (backup: %s)\n", t.Paint(ui.Mint, "[ok]"), config.Path()+".bak")
			for _, note := range notes {
				t.Printf("    %s\n", t.Dim(note))
			}
		}
	}
	bad := 0
	for _, r := range doctorChecks() {
		if r.ok {
			t.Printf("  %s %-10s %s\n", t.Paint(ui.Mint, "[ok]"), r.name, t.Dim(r.detail))
			continue
		}
		bad++
		t.Printf("  %s %-10s %s\n", t.Paint(ui.Rose, "[!!]"), r.name, r.detail)
	}
	if bad > 0 {
		return 1
	}
	return 0
}

// doctorChecks runs every check and returns the rows in display order.
func doctorChecks() []doctorRow {
	var rows []doctorRow
	check := func(ok bool, name, good, fix string) {
		if ok {
			rows = append(rows, doctorRow{name, good, true})
			return
		}
		rows = append(rows, doctorRow{name, fix, false})
	}

	path, err := exec.LookPath("claude")
	ver := ""
	if err == nil {
		if out, e := exec.Command(path, "--version").Output(); e == nil {
			ver = strings.TrimSpace(string(out))
		}
	}
	check(err == nil, "claude", path+" "+ver, "not found in PATH. Install Claude Code first")

	_, err = exec.LookPath("security")
	check(err == nil, "keychain", "macOS security tool found", "the macOS security tool is missing; keys cannot be stored")

	cfg, err := config.Load()
	if err != nil {
		check(false, "config", "", err.Error())
	} else {
		check(true, "config", config.Path(), "")
	}

	if len(catalog.Load()) > 0 {
		st, _ := os.Stat(catalog.Path())
		age := "unknown age"
		if st != nil {
			age = ago(st.ModTime())
		}
		check(true, "catalogue", "synced "+age, "")
	} else {
		check(false, "catalogue", "", "not synced: run tsunagi sync for the provider catalogue (built-in providers work without it)")
	}

	n := 0
	for _, p := range cfg.All() {
		if !p.Local && ready(p) > 0 {
			n++
		}
	}
	check(n > 0, "accounts", strconv.Itoa(n)+" provider(s) ready", "no keys yet: run tsunagi login <provider>")

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err == nil {
		ln.Close()
	}
	check(err == nil, "router", "can listen on 127.0.0.1", "cannot open a loopback port: "+errText(err))

	dir, err := events.Dir()
	if err == nil {
		f := filepath.Join(dir, ".doctor")
		err = os.WriteFile(f, []byte("x"), 0o600)
		os.Remove(f)
	}
	check(err == nil, "state", "cache directory writable", "cannot write the cache directory: "+errText(err))

	cwd, _ := os.Getwd()
	cs := claudecfg.Read(cwd)
	model, scope := cs.Model()
	switch conflicts := cs.Conflicts(""); {
	case len(conflicts) > 0:
		check(false, "settings", "", conflicts[0].Detail)
	case model != "":
		check(true, "settings", "Claude default "+model+" ("+string(scope)+"), read only", "")
	default:
		check(true, "settings", "no conflicts, nothing is changed", "")
	}
	return rows
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
