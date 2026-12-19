package app

import (
	"context"
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
	"github.com/silent9669/tsunagi/internal/tui/shell"
)

// settingsPage shows the appearance the workspace is using and the two
// things a user changes from here: re-run the setup wizard, or check whether
// a newer release is out.
type settingsPage struct {
	app    *App
	th     tui.Theme
	table  shell.Table
	l      shell.Layout
	update string
}

func newSettingsPage(a *App, l shell.Layout) *settingsPage {
	p := &settingsPage{app: a, th: a.theme, l: l}
	p.table = shell.NewTable(a.theme, l.BodyW, l.BodyH)
	p.Refresh()
	return p
}

func (p *settingsPage) Title() string { return "Settings" }

// onOff is a boolean setting as the Settings page shows it.
func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func (p *settingsPage) Refresh() {
	ui := p.app.settings()
	anim := "off"
	if ui.Anim {
		anim = "on"
	}
	nodes := []shell.Node{
		{Kind: shell.NodeHead, ID: "APPEARANCE"},
		{Kind: shell.NodeNote, ID: "theme", Detail: "theme  " + ui.Theme},
		{Kind: shell.NodeNote, ID: "icon", Detail: "icon color  " + ui.IconColor},
		{Kind: shell.NodeNote, ID: "icons", Detail: "icons  " + ui.Icons},
		{Kind: shell.NodeNote, ID: "spacing", Detail: "spacing  " + ui.Spacing},
		{Kind: shell.NodeNote, ID: "anim", Detail: "animation  " + anim},
		{Kind: shell.NodeNote, ID: "intro", Detail: "boot intro  " + onOff(ui.Intro)},
		{Kind: shell.NodeHead, ID: "ACTIONS"},
		{Kind: shell.NodeAction, ID: "setup", Cells: []shell.Cell{{Text: p.app.glyph("✦ ", "* ") + "Run setup again", Tone: shell.ToneAccent}}, Detail: "theme, icons, spacing, animation"},
		{Kind: shell.NodeAction, ID: "update", Cells: []shell.Cell{{Text: p.app.glyph("↻ ", "~ ") + "Check for updates", Tone: shell.ToneAccent}}, Detail: "latest release on GitHub"},
	}
	if p.update != "" {
		nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "update-result", Detail: p.update})
	}
	nodes = append(nodes,
		shell.Node{Kind: shell.NodeHead, ID: "ABOUT"},
		shell.Node{Kind: shell.NodeNote, ID: "ver", Detail: "version  " + Version},
		shell.Node{Kind: shell.NodeNote, ID: "cfg", Detail: "config  " + p.app.snap.ConfigPath},
	)
	p.table.SetRows(nodes)
}

func (p *settingsPage) Body() string {
	return p.table.View()
}

func (p *settingsPage) Hints() []shell.Hint {
	return []shell.Hint{shell.H("j/k", "move"), shell.H("enter", "open")}
}

func (p *settingsPage) Init() tea.Cmd { return nil }

func (p *settingsPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case shell.Sized:
		p.l = p.l.WithBody(v.W, v.H)
		p.table.Width, p.table.Height = v.W, max(v.H, 1)
	case updateMsg:
		p.update = v.text
		p.Refresh()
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
		case isSubmit(v):
			if n, ok := p.table.Selected(); ok {
				return p, p.choose(n)
			}
		}
	}
	return p, nil
}

func (p *settingsPage) choose(n shell.Node) tea.Cmd {
	switch n.ID {
	case "setup":
		p.app.setup = newSetupWizard(p.app, false)
		return nil
	case "update":
		return p.checkUpdate()
	}
	return nil
}

// checkUpdate asks the backend for the latest release and shows the answer.
func (p *settingsPage) checkUpdate() tea.Cmd {
	ub, ok := p.app.be.(UpdateBackend)
	if !ok {
		p.update = "update check is not available in this build"
		p.Refresh()
		return nil
	}
	ch := ub.CheckUpdate(context.Background())
	if ch == nil {
		p.update = "update check is not available right now"
		p.Refresh()
		return nil
	}
	p.update = "checking for updates…"
	p.Refresh()
	return waitUpdate(ch)
}

type updateMsg struct{ text string }

func waitUpdate(ch <-chan string) tea.Cmd {
	return func() tea.Msg {
		text, ok := <-ch
		if !ok {
			return nil
		}
		return updateMsg{text: text}
	}
}

func (p *settingsPage) View() tea.View { return tea.NewView(strings.Join(splitLines(p.Body()), "\n")) }
