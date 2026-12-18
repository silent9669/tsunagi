package app

import (
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
	"github.com/silent9669/tsunagi/internal/tui/shell"
)

// statusPage is the launch checks, each with the action that repairs it.
// It is the old doctor output, made into rows you can act on.
type statusPage struct {
	app   *App
	th    tui.Theme
	table shell.Table
	l     shell.Layout
	err   string
}

func newStatusPage(a *App, l shell.Layout) *statusPage {
	p := &statusPage{app: a, th: a.theme, l: l}
	p.table = shell.NewTable(a.theme, l.BodyW, l.BodyH)
	p.Refresh()
	return p
}

func (p *statusPage) Title() string { return "Status" }

func (p *statusPage) Refresh() {
	var nodes []shell.Node
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: "CHECKS"})
	for _, c := range p.app.snap.Checks {
		tone, mark := shell.ToneOK, "ok"
		if !c.OK {
			tone, mark = shell.ToneErr, "broken"
		}
		detail := c.Detail
		if c.Fix != "" {
			detail = c.Fix
		}
		nodes = append(nodes, shell.Node{
			Kind:   shell.NodeRow,
			ID:     c.Name,
			Cells:  []shell.Cell{{Text: c.Name}, {Text: mark, Tone: tone}},
			Detail: detail,
		})
	}
	if len(p.app.snap.Checks) == 0 {
		nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "none", Detail: "Nothing checked."})
	}
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: "PATHS"})
	nodes = append(nodes,
		shell.Node{Kind: shell.NodeNote, ID: "cfg", Detail: p.app.snap.ConfigPath},
		shell.Node{Kind: shell.NodeNote, ID: "claude", Detail: "claude: " + orNone(p.app.snap.ClaudePath)},
	)
	p.table.SetRows(nodes)
}

func orNone(s string) string {
	if s == "" {
		return "not found in PATH"
	}
	return s
}

func (p *statusPage) Body() string {
	lines := []string{p.th.Dim.Render("LAUNCH CHECKS"), ""}
	if p.err != "" {
		lines = append(lines, p.th.Err.Render(p.err), "")
	}
	return strings.Join(append(lines, p.table.View()), "\n")
}

func (p *statusPage) Hints() []shell.Hint {
	return []shell.Hint{shell.H("j/k", "move"), shell.H("enter", "fix"), shell.H("r", "recheck")}
}

func (p *statusPage) Init() tea.Cmd { return nil }

func (p *statusPage) FocusNext(int) {}

func (p *statusPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case shell.Sized:
		p.l = p.l.WithBody(v.W, v.H)
		p.table.Width, p.table.Height = min(v.W, 100), max(v.H-3, 1)
	case tea.KeyPressMsg:
		switch {
		case isRune(v, 'j') || v.Code == tea.KeyDown:
			p.table.Move(1)
		case isRune(v, 'k') || v.Code == tea.KeyUp:
			p.table.Move(-1)
		case isRune(v, 'r'):
			p.app.refresh()
			p.Refresh()
		case isSubmit(v):
			return p, p.fix()
		}
	}
	return p, nil
}

// fix runs the selected check's repair, then re-reads the snapshot so the
// row changes to what is actually true.
func (p *statusPage) fix() tea.Cmd {
	n, ok := p.table.Selected()
	if !ok {
		return nil
	}
	if err := p.app.be.Fix(n.ID); err != nil {
		p.err = err.Error()
		return nil
	}
	p.err = ""
	p.app.refresh()
	p.Refresh()
	return nil
}

func (p *statusPage) View() tea.View { return tea.NewView(p.Body()) }
