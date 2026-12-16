package main

import (
	"strings"

	"github.com/silent9669/tsunagi/internal/config"
	"github.com/silent9669/tsunagi/internal/router"
	"github.com/silent9669/tsunagi/internal/ui"
)

// cmdModel shows or sets the launch model new sessions start on. "claude"
// (or --clear) removes it. The name must already route somewhere ready.
func cmdModel(t *ui.Term, args []string) int {
	clear := false
	var rest []string
	for _, a := range args {
		if a == "--clear" || a == "claude" {
			clear = true
		} else {
			rest = append(rest, a)
		}
	}
	if len(rest) > 1 || (clear && len(rest) > 0) {
		return fail(t, "usage: tsunagi model [<provider/model>|combo|claude-*] [--clear]")
	}
	cfg, err := config.Load()
	if err != nil {
		return fail(t, "%v", err)
	}
	if len(rest) == 0 && !clear {
		if cfg.Model == "" {
			t.Printf("  %s\n", t.Dim("no launch model; sessions start on Claude. Set one: tsunagi model <name>"))
		} else {
			t.Printf("  %s %s\n", t.Dim("launch model"), cfg.Model)
		}
		return 0
	}
	v := ""
	if !clear {
		v = rest[0]
		if strings.ContainsAny(v, " \t") {
			return fail(t, "bad model name %q", v)
		}
		ok := false
		for _, s := range newRouter(cfg, "", "").Plan(v, router.Need{Tools: true}).Steps {
			if s.Status == "ready" {
				ok = true
			}
		}
		if !ok {
			return fail(t, "%q routes nowhere ready. Run: tsunagi route %s", v, v)
		}
	}
	var val any
	if v != "" {
		val = v
	}
	if err := config.SetKey(config.Path(), "model", val); err != nil {
		return fail(t, "%v", err)
	}
	if v == "" {
		t.Printf("  %s launch model cleared; sessions start on Claude\n", t.Paint(ui.Mint, "[ok]"))
	} else {
		t.Printf("  %s sessions now start on %s\n", t.Paint(ui.Mint, "[ok]"), v)
	}
	return 0
}
