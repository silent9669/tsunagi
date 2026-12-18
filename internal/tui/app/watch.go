package app

import (
	"fmt"
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
	"github.com/silent9669/tsunagi/internal/tui/shell"
)

// watchPage shows what the router is doing: each target's circuit, and the
// requests it has routed newest first. This is where a failover explains
// itself: the target that is open, and the request that went around it.
type watchPage struct {
	app    *App
	th     tui.Theme
	table  shell.Table
	health shell.Table
	l      shell.Layout
	focus  int
}

func newWatchPage(a *App, l shell.Layout) *watchPage {
	p := &watchPage{app: a, th: a.theme, l: l}
	p.table = shell.NewTable(a.theme, l.BodyW, l.BodyH)
	p.health = shell.NewTable(a.theme, l.BodyW, 4)
	p.Refresh()
	return p
}

func (p *watchPage) Title() string { return "Watch" }

func (p *watchPage) Refresh() {
	var nodes []shell.Node
	routes := p.app.snap.Routes
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: "RECENT REQUESTS"})
	if len(routes) == 0 {
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeNote, ID: "none",
			Detail: "Nothing routed yet this session.",
		})
	}
	for i := len(routes) - 1; i >= 0; i-- {
		r := routes[i]
		tone := shell.ToneOK
		label := "ok"
		if r.Status >= 400 || r.Status == 0 {
			tone, label = shell.ToneErr, "error"
		}
		if r.Status == 0 {
			label = "unreachable"
		}
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeRow, ID: fmt.Sprintf("r%d", i),
			Cells: []shell.Cell{
				{Text: r.When, Tone: shell.ToneDim},
				{Text: r.Provider},
				{Text: r.Model},
				{Text: label, Tone: tone},
				{Text: fmt.Sprintf("%dms", r.Millis), Align: "right", Tone: shell.ToneDim},
			},
			Detail: skipNote(r.Skipped),
		})
	}
	p.table.SetRows(nodes)

	var hn []shell.Node
	health := p.app.snap.Health
	hn = append(hn, shell.Node{Kind: shell.NodeHead, ID: "TARGET HEALTH"})
	if len(health) == 0 {
		hn = append(hn, shell.Node{Kind: shell.NodeNote, ID: "none", Detail: "No target tried yet."})
	}
	for _, h := range health {
		tone, state := shell.ToneOK, "ready"
		switch {
		case h.Open:
			tone, state = shell.ToneErr, "open until "+h.Until
		case h.Fails > 0:
			tone, state = shell.ToneWarn, fmt.Sprintf("%d failing", h.Fails)
		}
		cell := fmt.Sprintf("%dms", h.Millis)
		if h.Millis == 0 {
			cell = "—"
		}
		hn = append(hn, shell.Node{
			Kind: shell.NodeRow, ID: h.Target,
			Cells: []shell.Cell{
				{Text: h.Target},
				{Text: state, Tone: tone},
				{Text: cell, Align: "right", Tone: shell.ToneDim},
			},
		})
	}
	p.health.SetRows(hn)
}

func skipNote(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf("%d account(s) skipped", n)
}

func (p *watchPage) Body() string {
	lines := []string{p.health.View(), ""}
	return strings.Join(append(lines, p.table.View()), "\n")
}

func (p *watchPage) Hints() []shell.Hint {
	return []shell.Hint{shell.H("j/k", "move"), shell.H("r", "reload"), shell.H("1-6", "tabs")}
}

func (p *watchPage) Init() tea.Cmd { return nil }

func (p *watchPage) FocusNext(int) {}

func (p *watchPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case shell.Sized:
		p.l = p.l.WithBody(v.W, v.H)
		p.table.Width, p.table.Height = min(v.W, 100), max(v.H-len(p.app.snap.Health)-3, 3)
		p.health.Width = min(v.W, 100)
	case tea.KeyPressMsg:
		switch {
		case isRune(v, 'j') || v.Code == tea.KeyDown:
			p.table.Move(1)
		case isRune(v, 'k') || v.Code == tea.KeyUp:
			p.table.Move(-1)
		case isRune(v, 'r'):
			p.app.refresh()
			p.Refresh()
		}
	}
	return p, nil
}

func (p *watchPage) View() tea.View { return tea.NewView(p.Body()) }
