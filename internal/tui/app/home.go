package app

import (
	"fmt"
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
	"github.com/silent9669/tsunagi/internal/tui/shell"
)

// homePage is the dashboard: the plan a session will run, and the one action
// that starts Claude Code on it. Starting lives here and nowhere else.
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

// onShow puts the cursor on Start every time Home comes into view, so one
// enter starts the session.
func (p *homePage) onShow() {
	if !p.table.Select("start") {
		p.table.Select("plan")
	}
}

func (p *homePage) Refresh() {
	var nodes []shell.Node
	plan := p.app.planTargets
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: "PLAN"})
	if len(plan) == 0 {
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeNote, ID: "none",
			Detail: "No targets yet. Open Plan to add a model.",
		})
	}
	for i, t := range plan {
		prov, model := splitTarget(t)
		role := "primary"
		if i > 0 {
			role = fmt.Sprintf("fallback %d", i)
		}
		label, tone := p.app.verifyOf(t).Label()
		// A plan row is a table row with cells, the same shape as the Plan
		// tab's, so its columns line up and a long name is cut in its own
		// column instead of pushing the rest of the row off the screen.
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeRow, ID: "plan:" + t,
			Cells: []shell.Cell{
				{Text: fmt.Sprintf("%d", i+1), Tone: shell.ToneDim, Align: "right"},
				{Text: model},
				{Text: displayProvider(prov), Tone: shell.ToneDim},
				{Text: label, Tone: toneOf(tone)},
				{Text: role, Tone: shell.ToneDim},
			},
		})
	}
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: "SESSION"})
	if len(plan) > 0 {
		arrow := "→ "
		if !p.app.opts.UTF8 {
			arrow = "-> "
		}
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeAction, ID: "start",
			Cells:  []shell.Cell{{Text: arrow + "Start Claude Code", Tone: shell.ToneAccent}},
			Detail: "saves the plan and starts a session",
		})
	} else {
		arrow := "→ "
		if !p.app.opts.UTF8 {
			arrow = "-> "
		}
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeAction, ID: "plan",
			Cells:  []shell.Cell{{Text: arrow + "Open Plan", Tone: shell.ToneAccent}},
			Detail: "choose a model first",
		})
	}
	p.table.SetRows(nodes)
}

func (p *homePage) Body() string {
	var lines []string
	if p.app.snap.ClaudePath == "" {
		lines = append(lines, p.th.Err.Render("Claude Code is not in PATH"), "")
	}
	return strings.Join(append(lines, p.table.View()), "\n")
}

func (p *homePage) Hints() []shell.Hint {
	if len(p.app.planTargets) == 0 {
		return []shell.Hint{shell.H("j/k", "move"), shell.H("enter", "open")}
	}
	return []shell.Hint{shell.H("j/k", "move"), shell.H("enter", "start")}
}

func (p *homePage) Init() tea.Cmd { return nil }

func (p *homePage) FocusNext(int) {}

func (p *homePage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case shell.Sized:
		p.l = p.l.WithBody(v.W, v.H)
		head := 0
		if p.app.snap.ClaudePath == "" {
			head = 2
		}
		p.table.Width, p.table.Height = v.W, max(v.H-head, 1)
	case modelsMsg:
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
