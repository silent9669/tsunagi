package app

import (
	"fmt"
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
	"github.com/silent9669/tsunagi/internal/tui/shell"
)

// planPage is the ordered channel a session runs on, and the only place a
// target's position changes. Reordering is grab and move: space picks a row
// up, j/k carries it, space drops it; J/K swaps one step. The cursor always
// stays on the row you moved, so a second press moves the same target.
type planPage struct {
	app   *App
	th    tui.Theme
	table shell.Table
	l     shell.Layout
	err   string
}

func newPlanPage(a *App, l shell.Layout) *planPage {
	p := &planPage{app: a, th: a.theme, l: l}
	p.table = shell.NewTable(a.theme, l.BodyW, l.BodyH)
	p.Refresh()
	return p
}

func (p *planPage) Title() string { return "Plan" }

func (p *planPage) target(id string) int {
	for i, t := range p.app.planTargets {
		if t == id {
			return i
		}
	}
	return -1
}

// roles derives each row's label from its position. A role is never stored in
// the row, because a stored role keeps saying "primary" after the row moves.
func (p *planPage) roles() {
	rank := 0
	for i := range p.table.Nodes {
		n := &p.table.Nodes[i]
		if n.Kind != shell.NodeRow || len(n.Cells) < 5 {
			continue
		}
		rank++
		role := "primary"
		if rank > 1 {
			role = fmt.Sprintf("fallback %d", rank-1)
		}
		n.Cells[4].Text = role
	}
}

// Refresh rebuilds rows through roles, so a refresh after a move always shows
// the order that is actually saved.
// Refresh rebuilds the rows from the plan and the verification state.
func (p *planPage) Refresh() {
	var nodes []shell.Node
	targets := p.app.planTargets
	for i, t := range targets {
		prov, model := splitTarget(t)
		verify := p.app.verifyOf(t)
		label, tone := verify.Label()
		role := "primary"
		if i > 0 {
			role = fmt.Sprintf("fallback %d", i)
		}
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeRow, ID: t,
			Cells: []shell.Cell{
				{Text: fmt.Sprintf("%d", i+1), Tone: shell.ToneDim, Align: "right"},
				{Text: model},
				{Text: displayProvider(prov), Tone: shell.ToneDim},
				{Text: label, Tone: toneOf(tone)},
				{Text: role, Tone: shell.ToneDim},
			},
		})
	}
	if len(nodes) == 0 {
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeNote, ID: "empty",
			Detail: "No targets yet. Press a to add the model this session starts on.",
		})
	}
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: "ACTIONS"})
	nodes = append(nodes,
		shell.Node{Kind: shell.NodeAction, ID: "add", Cells: []shell.Cell{{Text: "+ Add target"}}},
	)
	if len(targets) > 0 {
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeAction, ID: "start",
			Cells:  []shell.Cell{{Text: "→ Start session", Tone: shell.ToneAccent}},
			Detail: "saves the plan and starts Claude Code",
		})
	}
	p.table.SetRows(nodes)
	p.roles()
}

// verifyOf reads a target's verification from the provider's model list.
func (a *App) verifyOf(target string) Verify {
	prov, model := splitTarget(target)
	if prov == "" {
		return Unverified
	}
	for _, m := range a.be.Models(prov) {
		if m.ID == model {
			return m.Verify
		}
	}
	return Unverified
}

func toneOf(s string) shell.Tone {
	switch s {
	case "ok":
		return shell.ToneOK
	case "warn":
		return shell.ToneWarn
	case "err":
		return shell.ToneErr
	case "dim":
		return shell.ToneDim
	}
	return shell.ToneText
}

func (p *planPage) Body() string {
	head := p.th.Dim.Render("CHANNEL") + "  " + p.th.Text.Render(p.channelName())
	if p.table.Carried() {
		head += "   " + p.th.Accent.Render("moving · j/k to place · space to drop")
	}
	lines := []string{head, ""}
	if p.err != "" {
		lines = append(lines, p.th.Err.Render(p.err), "")
	}
	return strings.Join(append(lines, p.table.View()), "\n")
}

// channelName is the model a session starts on: the primary target, or the
// whole chain when it has fallbacks.
func (p *planPage) channelName() string {
	n := len(p.app.planTargets)
	switch n {
	case 0:
		return "nothing chosen"
	case 1:
		return p.app.planTargets[0]
	}
	return fmt.Sprintf("%s +%d fallback", p.app.planTargets[0], n-1)
}

func (p *planPage) Hints() []shell.Hint {
	if p.table.Carried() {
		return []shell.Hint{shell.H("j/k", "place"), shell.H("space", "drop"), shell.H("esc", "cancel")}
	}
	return []shell.Hint{
		shell.H("j/k", "move"), shell.H("space", "grab"), shell.H("J/K", "swap"),
		shell.H("a", "add"), shell.H("d", "remove"), shell.H("enter", "start"),
	}
}

func (p *planPage) Init() tea.Cmd { return nil }

func (p *planPage) FocusNext(int) {}

func (p *planPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case shell.Sized:
		p.l = p.l.WithBody(v.W, v.H)
		p.table.Width, p.table.Height = min(v.W, 100), max(v.H-3, 1) // head, blank, err
		return p, nil
	case modelsMsg:
		p.Refresh()
		return p, nil
	case tea.KeyPressMsg:
		return p.key(v)
	case tea.MouseClickMsg:
		if i, ok := p.table.RowAt(int(v.Y) - 2); ok {
			p.table.ID = p.table.Nodes[i].ID
			if p.table.Nodes[i].Kind == shell.NodeRow {
				return p, nil
			}
			return p.choose(p.table.Nodes[i])
		}
	}
	return p, nil
}

func (p *planPage) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// Enter means start everywhere, even mid-carry: a user who lands on the
	// start row and presses enter wants the session, not a dropped row.
	if isSubmit(k) {
		p.table.Drop()
		p.markDirty()
		return p, func() tea.Msg { return startMsg{} }
	}
	if p.table.Carried() {
		switch {
		case k.Code == tea.KeyEscape:
			p.table.Drop()
		case isRune(k, ' '):
			p.table.Drop()
			p.markDirty()
		case isRune(k, 'j') || k.Code == tea.KeyDown:
			p.table.Shift(1)
			p.roles()
			p.markDirty()
		case isRune(k, 'k') || k.Code == tea.KeyUp:
			p.table.Shift(-1)
			p.roles()
			p.markDirty()
		}
		return p, nil
	}
	switch {
	case isRune(k, 'j') || k.Code == tea.KeyDown:
		p.table.Move(1)
	case isRune(k, 'k') || k.Code == tea.KeyUp:
		p.table.Move(-1)
	case isRune(k, 'g'):
		p.table.Home()
	case isRune(k, 'G'):
		p.table.End()
	case k.Mod&tea.ModCtrl != 0 && k.Code == 'd':
		p.table.HalfPage(1)
	case k.Mod&tea.ModCtrl != 0 && k.Code == 'u':
		p.table.HalfPage(-1)
	case k.Mod&tea.ModCtrl != 0 && k.Code == 'f':
		p.table.Page(1)
	case k.Mod&tea.ModCtrl != 0 && k.Code == 'b':
		p.table.Page(-1)
	case isRune(k, ' ') || isRune(k, 'm'):
		if p.table.Hold() {
			return p, nil
		}
	case isRune(k, 'J'):
		if p.table.Shift(1) {
			p.roles()
			p.markDirty()
		}
	case isRune(k, 'K'):
		if p.table.Shift(-1) {
			p.roles()
			p.markDirty()
		}
	case isRune(k, 'a'):
		return p, func() tea.Msg { return addTargetMsg{} }
	case isRune(k, 'd') || isRune(k, 'x'):
		return p, p.remove()
	case isSubmit(k):
		if n, ok := p.table.Selected(); ok {
			return p.choose(n)
		}
	}
	return p, nil
}

func (p *planPage) choose(n shell.Node) (tea.Model, tea.Cmd) {
	switch n.ID {
	case "start":
		return p, func() tea.Msg { return startMsg{} }
	case "add":
		return p, func() tea.Msg { return addTargetMsg{} }
	}
	return p, nil
}

// remove drops the selected target. The primary is the channel itself, so it
// cannot be removed: choosing another model replaces it instead.
func (p *planPage) remove() tea.Cmd {
	n, ok := p.table.Selected()
	if !ok || n.Kind != shell.NodeRow {
		return nil
	}
	i := p.target(n.ID)
	if i <= 0 {
		p.err = "the primary target is the channel itself; choose another model instead"
		return nil
	}
	cur := p.app.planTargets
	p.app.planTargets = append(append([]string{}, cur[:i]...), cur[i+1:]...)
	p.err = ""
	p.app.planDirty = true
	p.Refresh()
	return nil
}

// markDirty writes the table's order back to the plan and records that it
// differs from what is saved, so the sidebar and the start action agree with
// what the screen shows.
func (p *planPage) markDirty() {
	var targets []string
	for _, n := range p.table.Nodes {
		if n.Kind == shell.NodeRow {
			targets = append(targets, n.ID)
		}
	}
	p.app.planTargets = targets
	p.app.planDirty = true
}

// Display helpers shared by the pages.

// splitTarget splits "provider/model" at the first slash. A name with no
// slash is a plain model, which the router sends to the default provider.
func splitTarget(t string) (prov, model string) {
	i := strings.Index(t, "/")
	if i <= 0 || i == len(t)-1 {
		return "", t
	}
	return t[:i], t[i+1:]
}

func displayProvider(name string) string {
	if name == "" {
		return "default"
	}
	return name
}

// isRune reports whether a press is the plain letter r. A named key (return,
// tab, arrows) carries its own code and must never answer for a letter, even
// when its text happens to be "\r".
func isRune(k tea.KeyPressMsg, r rune) bool {
	if k.Code != 0 && k.Code != r {
		if k.Code > 0x20 && k.Code < 0x7f {
			return k.Code == r
		}
		return false
	}
	if k.Text != "" {
		return k.Text == string(r)
	}
	return k.Code == r
}

// addTargetMsg asks the app to open the target browser for the plan.
type addTargetMsg struct{}

func (p *planPage) View() tea.View { return tea.NewView(p.Body()) }

func (p *planPage) applyModels(modelsMsg) { p.Refresh() }

// debugPlan reports the plan as the page sees it; used by the save test.
func (p *planPage) debugPlan() (int, int) {
	return len(p.app.planTargets), len(p.table.Nodes)
}

// isSubmit reports an Enter press. Terminals differ: a real key event carries
// KeyEnter, while some senders (and tmux send-keys) deliver "\r" as text, so
// both forms count. Enter is checked before any letter, never through isRune,
// whose job is to reject a named key that happens to carry printable text.
func isSubmit(k tea.KeyPressMsg) bool {
	return k.Code == tea.KeyEnter || k.Text == "\r" || k.Text == "\n"
}
