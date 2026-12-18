package app

import (
	"fmt"
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
	"github.com/silent9669/tsunagi/internal/tui/shell"
)

// homePage is the saved channel: what a session would start on, whether it
// can start, and the one key that starts it.
type homePage struct {
	app   *App
	th    tui.Theme
	table shell.Table
	l     shell.Layout
}

func newHomePage(a *App, l shell.Layout) *homePage {
	p := &homePage{app: a, th: a.theme, l: l}
	p.table = shell.NewTable(a.theme, l.BodyW, l.BodyH)
	p.Refresh()
	return p
}

func (p *homePage) Title() string { return "Home" }

func (p *homePage) Refresh() {
	var nodes []shell.Node
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: "SAVED CHANNEL"})
	plan := p.app.snap.Plan
	if len(plan) == 0 {
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeNote, ID: "none",
			Detail: "Nothing saved yet. Open Plan to choose the model a session starts on.",
		})
	}
	for i, t := range plan {
		role := "primary"
		if i > 0 {
			role = fmt.Sprintf("fallback %d", i)
		}
		prov, model := splitTarget(t)
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeRow, ID: t,
			Cells: []shell.Cell{
				{Text: model},
				{Text: displayProvider(prov), Tone: shell.ToneDim},
				{Text: role, Tone: shell.ToneDim},
			},
		})
	}
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: "SESSION"})
	ready := len(plan) > 0
	if ready {
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeAction, ID: "start",
			Cells:  []shell.Cell{{Text: "→ Start Claude Code", Tone: shell.ToneAccent}},
			Detail: "on the saved channel",
		})
	} else {
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeAction, ID: "plan",
			Cells:  []shell.Cell{{Text: "Choose a model", Tone: shell.ToneAccent}},
			Detail: "opens the plan",
		})
	}
	p.table.SetRows(nodes)
}

func (p *homePage) Body() string {
	lines := []string{p.th.Dim.Render("HOW THIS SESSION RUNS"), ""}
	if p.app.snap.ClaudePath == "" {
		lines = append(lines, p.th.Err.Render("Claude Code is not in PATH"), "")
	}
	return strings.Join(append(lines, p.table.View()), "\n")
}

func (p *homePage) Hints() []shell.Hint {
	return []shell.Hint{shell.H("j/k", "move"), shell.H("enter", "open"), shell.H("1-6", "tabs")}
}

func (p *homePage) Init() tea.Cmd { return nil }

func (p *homePage) FocusNext(int) {}

func (p *homePage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case shell.Sized:
		p.l = p.l.WithBody(v.W, v.H)
		p.table.Width, p.table.Height = min(v.W, 100), max(v.H-3, 1)
	case modelsMsg, planSavedMsg:
		p.Refresh()
	case tea.KeyPressMsg:
		switch {
		case isRune(v, 'j') || v.Code == tea.KeyDown:
			p.table.Move(1)
		case isRune(v, 'k') || v.Code == tea.KeyUp:
			p.table.Move(-1)
		case isSubmit(v):
			if n, ok := p.table.Selected(); ok {
				return p, p.choose(n)
			}
		}
	}
	return p, nil
}

func (p *homePage) choose(n shell.Node) tea.Cmd {
	switch n.ID {
	case "start":
		return func() tea.Msg { return startMsg{} }
	case "plan":
		return func() tea.Msg { return tabMsg{tab: TabPlan} }
	}
	return nil
}

func (p *homePage) View() tea.View { return tea.NewView(p.Body()) }
