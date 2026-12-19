package app

import (
	"strings"
	"time"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
	"github.com/silent9669/tsunagi/internal/tui/shell"
)

const (
	introTickDur = 70 * time.Millisecond
	introTicks   = 14 // about one second of boot screen
)

type introTickMsg struct{}

func introTick() tea.Cmd {
	return tea.Tick(introTickDur, func(time.Time) tea.Msg { return introTickMsg{} })
}

// introView is the boot screen: the wordmark and the moving sea, then one
// dim line that any key skips it. It only plays on an animated terminal.
func (a *App) introView() string {
	w, h := a.w, a.h
	if w <= 0 || h <= 0 {
		w, h = 80, 24
	}
	wm := tui.Wordmark(w, a.theme, a.opts.UTF8)
	ao := a.opts
	ao.W = min(max(w-10, 20), 76)
	ao.H = min(max(h/4, 3), 7)
	phase := a.introPhase
	if !a.opts.Anim {
		phase = 36.0
	}
	sea := shell.Center(strings.Split(tui.OceanArt(ao, a.theme, phase), "\n"), w)
	for len(sea) > 0 && strings.TrimSpace(sea[len(sea)-1]) == "" {
		sea = sea[:len(sea)-1]
	}
	hint := shell.Center([]string{a.theme.Dim.Render("press any key")}, w)
	total := len(wm) + 1 + len(sea) + 1 + len(hint)
	top := max((h-total)/2, 0)
	lines := make([]string, 0, h)
	for i := 0; i < top; i++ {
		lines = append(lines, "")
	}
	lines = append(lines, wm...)
	lines = append(lines, "")
	lines = append(lines, sea...)
	lines = append(lines, "")
	lines = append(lines, hint...)
	for len(lines) < h {
		lines = append(lines, "")
	}
	if len(lines) > h {
		lines = lines[:h]
	}
	return strings.Join(lines, "\n")
}
