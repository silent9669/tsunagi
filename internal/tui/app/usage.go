package app

import (
	"fmt"
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
	"github.com/silent9669/tsunagi/internal/tui/shell"
)

// usagePage is traffic per provider and account over the windows tsunagi
// keeps, so a plan or a key that is burning quota shows up before the bill.
type usagePage struct {
	app   *App
	th    tui.Theme
	table shell.Table
	l     shell.Layout
}

func newUsagePage(a *App, l shell.Layout) *usagePage {
	p := &usagePage{app: a, th: a.theme, l: l}
	p.table = shell.NewTable(a.theme, l.BodyW, l.BodyH)
	p.Refresh()
	return p
}

func (p *usagePage) Title() string { return "Usage" }

func (p *usagePage) Refresh() {
	usage := p.app.snap.Usage
	var nodes []shell.Node
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: "BY PROVIDER"})
	if len(usage) == 0 {
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeNote, ID: "none",
			Detail: "No routed requests yet. Run a session and it appears here.",
		})
	}
	for _, u := range usage {
		failTone := shell.ToneDim
		if u.Failures > 0 {
			failTone = shell.ToneWarn
		}
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeRow, ID: u.Provider + "/" + u.Account,
			Cells: []shell.Cell{
				{Text: u.Provider},
				{Text: u.Account, Tone: shell.ToneDim},
				{Text: fmt.Sprintf("%d", u.Requests), Align: "right"},
				{Text: fmt.Sprintf("%d", u.In), Align: "right", Tone: shell.ToneDim},
				{Text: fmt.Sprintf("%d", u.Out), Align: "right", Tone: shell.ToneDim},
				{Text: fmt.Sprintf("%d", u.Failures), Align: "right", Tone: failTone},
			},
		})
	}
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: "HEADERS"})
	nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "cols", Detail: "provider  account  requests  in  out  failed"})
	p.table.SetRows(nodes)
}

func (p *usagePage) Body() string {
	lines := []string{
		p.th.Dim.Render("TRAFFIC"),
		p.th.Dim.Render("Counted by the router from requests it already sent; nothing is read from Claude Code."),
		"",
	}
	return strings.Join(append(lines, p.table.View()), "\n")
}

func (p *usagePage) Hints() []shell.Hint {
	return []shell.Hint{shell.H("j/k", "move"), shell.H("G", "end"), shell.H("1-6", "tabs")}
}

func (p *usagePage) Init() tea.Cmd { return nil }

func (p *usagePage) FocusNext(int) {}

func (p *usagePage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case shell.Sized:
		p.l = p.l.WithBody(v.W, v.H)
		p.table.Width, p.table.Height = min(v.W, 100), max(v.H-4, 1)
	case tea.KeyPressMsg:
		switch {
		case isRune(v, 'j') || v.Code == tea.KeyDown:
			p.table.Move(1)
		case isRune(v, 'k') || v.Code == tea.KeyUp:
			p.table.Move(-1)
		case isRune(v, 'g'):
			p.table.Home()
		case isRune(v, 'G'):
			p.table.End()
		}
	}
	return p, nil
}

func (p *usagePage) View() tea.View { return tea.NewView(p.Body()) }
