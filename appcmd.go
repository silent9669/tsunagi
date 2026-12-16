package main

import (
	"os"

	"github.com/silent9669/tsunagi/internal/config"
	"github.com/silent9669/tsunagi/internal/tui"
	"github.com/silent9669/tsunagi/internal/tui/app"
	"github.com/silent9669/tsunagi/internal/ui"
)

// appOptions resolves look/theme/anim the same way `tsunagi look` does and
// fills in terminal size and streams for the app.
func appOptions(t *ui.Term) (tui.Options, error) {
	cfg, err := config.Load()
	if err != nil {
		return tui.Options{}, err
	}
	flag := tui.Request{Look: lookFlagLook, Theme: lookFlagTheme}
	env := tui.EnvSources(os.Getenv)
	cfgReq := tui.Request{Look: cfg.UI.Look, Theme: cfg.UI.Theme}
	base := tui.Options{
		Color:     t.Color,
		TrueColor: t.True,
		Anim:      t.Anim,
		UTF8:      tui.DetectUTF8(os.Getenv),
		W:         t.W,
		H:         t.H,
		In:        os.Stdin,
		Out:       t.Out,
	}
	return tui.Resolve(flag, env, cfgReq, cfg.UI.Anim, base)
}

// cmdApp runs the interactive shell. forceWizard opens it straight into the
// first-run wizard (`tsunagi setup`).
func cmdApp(t *ui.Term, forceWizard bool) int {
	opts, err := appOptions(t)
	if err != nil {
		return fail(t, "%v", err)
	}
	be := backend{}
	app.Version = version
	m, err := app.New(opts, be, forceWizard)
	if err != nil {
		return fail(t, "%v", err)
	}
	if _, err := tui.Run(m, opts); err != nil {
		return fail(t, "%v", err)
	}
	if m.Action() == app.Start {
		return launch(t, nil)
	}
	return 0
}

// cmdSetup is the old wizard entry point, now just the one setup step that is
// left: storing a provider's key.
func cmdSetup(t *ui.Term, args []string) int {
	if len(args) == 0 {
		return fail(t, "usage: tsunagi setup <provider>   (tsunagi providers lists the names)")
	}
	return cmdLogin(t, args)
}
