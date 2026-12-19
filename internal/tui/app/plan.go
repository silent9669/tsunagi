package app

import (
	"context"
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
//
// Start is not here: the dashboard is the only place a session begins.
type planPage struct {
	app   *App
	th    tui.Theme
	table shell.Table
	l     shell.Layout
	add   *addDialog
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
		// The rank column is derived from position too: it used to keep the
		// old number after a move, so the top row read "2 primary".
		n.Cells[0].Text = fmt.Sprintf("%d", rank)
		n.Cells[4].Text = role
	}
}

// Refresh rebuilds the rows from the plan and the verification state.
func (p *planPage) Refresh() {
	var nodes []shell.Node
	targets := p.app.planTargets
	for i, t := range targets {
		prov, model := splitTarget(t)
		label, tone := p.app.verifyOf(t).Label()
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
			Detail: "No targets yet. Press a to add the first one.",
		})
	}
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: "ACTIONS"})
	nodes = append(nodes, shell.Node{
		Kind: shell.NodeAction, ID: "add",
		Cells: []shell.Cell{{Text: "+ Add target", Tone: shell.ToneAccent}},
	})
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
	if p.add != nil {
		return p.addView()
	}
	head := p.th.Dim.Render("CHANNEL") + "  " + p.th.Text.Render(p.channelName())
	if p.table.Carried() {
		head += "   " + p.th.Accent.Render("moving · j/k to place · space to drop")
	}
	return strings.Join([]string{head, "", p.table.View()}, "\n")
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
	if p.add != nil {
		return []shell.Hint{shell.H("type", "filter"), shell.H("↑↓", "move"), shell.H("enter", "choose"), shell.H("esc", "back")}
	}
	if p.table.Carried() {
		return []shell.Hint{shell.H("j/k", "place"), shell.H("space", "drop"), shell.H("esc", "cancel")}
	}
	return []shell.Hint{
		shell.H("j/k", "move"), shell.H("space", "grab"), shell.H("J/K", "swap"),
		shell.H("a", "add"), shell.H("d", "remove"),
	}
}

func (p *planPage) Init() tea.Cmd { return nil }

// Typing reports that the add-target dialog owns the keyboard.
func (p *planPage) Typing() bool { return p.add != nil }

func (p *planPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if pm, ok := msg.(tea.PasteMsg); ok && p.add != nil {
		p.add.paste(pm)
		return p, nil
	}
	switch v := msg.(type) {
	case shell.Sized:
		p.l = p.l.WithBody(v.W, v.H)
		p.table.Width, p.table.Height = v.W, max(v.H-3, 1) // head, blank
		return p, nil
	case modelsMsg:
		p.applyModels(v)
		return p, nil
	case tea.KeyPressMsg:
		return p.key(v)
	case tea.MouseClickMsg:
		if p.add != nil {
			return p, nil
		}
		if i, ok := p.table.RowAt(int(v.Y) - 2); ok {
			p.table.ID = p.table.Nodes[i].ID
			if p.table.Nodes[i].Kind == shell.NodeRow {
				return p, nil
			}
			return p, p.choose(p.table.Nodes[i])
		}
	}
	return p, nil
}

func (p *planPage) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if p.add != nil {
		return p.add.key(p, k)
	}
	if p.table.Carried() {
		switch {
		case k.Code == tea.KeyEscape:
			p.table.Drop()
		case isRune(k, ' '):
			p.table.Drop()
			p.roles()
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
	case isRune(k, 'a') || isRune(k, 'A'):
		p.add = newAddDialog(p.app, p.l)
		return p, nil
	case isRune(k, 'd') || isRune(k, 'x'):
		return p, p.remove()
	case isSubmit(k), isRune(k, 'l') || k.Code == tea.KeyRight:
		if n, ok := p.table.Selected(); ok {
			if n.Kind == shell.NodeRow {
				p.add = newEditDialog(p.app, p.l, n.ID)
				return p, p.add.openEdit()
			}
			return p, p.choose(n)
		}
	}
	return p, nil
}

func (p *planPage) choose(n shell.Node) tea.Cmd {
	if n.ID == "add" {
		p.add = newAddDialog(p.app, p.l)
	}
	return nil
}

// remove drops the selected target, primary included: the plan is allowed to
// be empty, and Start simply has nothing to run until a target is added.
func (p *planPage) remove() tea.Cmd {
	n, ok := p.table.Selected()
	if !ok || n.Kind != shell.NodeRow {
		return nil
	}
	i := p.target(n.ID)
	if i < 0 {
		return nil
	}
	cur := p.app.planTargets
	p.app.planTargets = append(append([]string{}, cur[:i]...), cur[i+1:]...)
	p.app.planDirty = true
	p.Refresh()
	return nil
}

// markDirty writes the table's order back to the plan and records that it
// differs from what is saved, so the sidebar and the dashboard agree with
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

// dropProviderTargets drops every target of one provider from a plan.
func dropProviderTargets(targets []string, provider string) []string {
	out := make([]string, 0, len(targets))
	for _, t := range targets {
		if prov, _ := splitTarget(t); prov == provider {
			continue
		}
		out = append(out, t)
	}
	return out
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

// isSubmit reports an Enter press. Terminals differ: a real key event carries
// KeyEnter, while some senders (and tmux send-keys) deliver "\r" as text, so
// both forms count. Enter is checked before any letter, never through isRune,
// whose job is to reject a named key that happens to carry printable text.
func isSubmit(k tea.KeyPressMsg) bool {
	return k.Code == tea.KeyEnter || k.Text == "\r" || k.Text == "\n"
}

func (p *planPage) View() tea.View { return tea.NewView(p.Body()) }

// applyModels takes a streamed provider answer: the add dialog redraws while
// its provider is fetching, and the rows re-read verification either way.
func (p *planPage) applyModels(v modelsMsg) {
	if p.add != nil && p.add.step == 1 && p.add.provider == v.provider {
		p.add.models = p.app.be.Models(v.provider)
		if len(p.add.models) == 0 {
			p.add.models = v.models
		}
		p.add.buildModels()
		return
	}
	p.Refresh()
}

// addCtx is the context of the fetch the add dialog is reading. It ends
// when the dialog stops reading, so the app's reader returns.
func (p *planPage) addCtx() context.Context {
	if p.add != nil && p.add.refCtx != nil {
		return p.add.refCtx
	}
	return context.Background()
}

// takeRefresh hands the app the channel the add dialog is still reading.
func (p *planPage) takeRefresh() <-chan []Model {
	if p.add == nil {
		return nil
	}
	return p.add.refCh
}

// endRefresh marks the add dialog's fetch finished.
func (p *planPage) endRefresh(provider string) {
	if p.add != nil && p.add.provider == provider {
		p.add.stopFetch()
		p.add.buildModels()
	}
}

// addDialog is the target picker: providers first, then that provider's
// models. Its search field is always focused, so typing filters at once and
// there is no mode to enter or leave.
type addDialog struct {
	app *App
	th  tui.Theme
	// edit names the plan row this dialog is changing; "" adds a new target.
	edit     string
	step     int // 0 providers, 1 models
	provider string
	title    string
	in       tui.Input
	list     shell.Table
	models   []Model
	loading  bool
	refCh    <-chan []Model
	refCtx   context.Context // ends when the dialog stops reading
	cancel   context.CancelFunc
	err      string
}

// editDialog changes one plan row: it opens on that target's provider with
// its model list, and choosing a model there replaces the row in place.
func newEditDialog(a *App, l shell.Layout, target string) *addDialog {
	d := newAddDialog(a, l)
	d.edit = target
	if prov, model := splitTarget(target); prov != "" {
		d.step = 1
		d.provider = prov
		d.title = d.titleOf(prov)
		d.models = a.be.Models(prov)
		d.buildModels()
		d.list.Select("m:" + model)
	}
	return d
}

func newAddDialog(a *App, l shell.Layout) *addDialog {
	d := &addDialog{app: a, th: a.theme}
	in := tui.NewInput("type to filter", false, a.theme, a.opts.UTF8)
	in.SetPrompt("›")
	if !a.opts.UTF8 {
		in.SetPrompt(">")
	}
	d.in = in
	d.list = shell.NewTable(a.theme, max(l.BodyW-8, 10), addListRows(l.BodyH))
	d.buildProviders()
	return d
}

func addListRows(bodyH int) int { return max(min(bodyH-7, 12), 3) }

func (d *addDialog) query() string { return strings.TrimSpace(d.in.Value()) }

// buildProviders lists the providers a target can actually run on: ready
// means a stored key (or a local server that answers).
func (d *addDialog) buildProviders() {
	q := d.query()
	var nodes []shell.Node
	for _, pr := range d.app.snap.Providers {
		if !pr.Ready() {
			continue
		}
		title := pr.Title
		if title == "" {
			title = pr.Name
		}
		if q != "" && tui.RankMatch(q, title+" "+pr.Name+" "+pr.Kind) <= 0 {
			continue
		}
		detail := "ready"
		if len(pr.Accounts) > 1 {
			detail = fmt.Sprintf("%d keys", len(pr.Accounts))
		}
		nodes = append(nodes, shell.Node{Kind: shell.NodeRow, ID: "p:" + pr.Name, Cells: []shell.Cell{{Text: title}}, Detail: detail})
	}
	if len(nodes) == 0 {
		detail := "No provider matches."
		if q == "" {
			detail = "No provider has a key yet. Open Providers to add one."
		}
		nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "none", Detail: detail})
	}
	d.list.SetRows(nodes)
	d.list.Home()
}

// alreadyInPlan is the note on a model the plan already holds.
const alreadyInPlan = "already in the plan"

func (d *addDialog) buildModels() {
	q := d.query()
	var nodes []shell.Node
	for _, m := range d.models {
		if q != "" && tui.RankMatch(q, m.ID+" "+m.Note) <= 0 {
			continue
		}
		label, tone := m.Verify.Label()
		detail := m.Note
		for _, t := range d.app.planTargets {
			if t == d.provider+"/"+m.ID {
				detail = alreadyInPlan
				break
			}
		}
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeRow, ID: "m:" + m.ID,
			Cells:  []shell.Cell{{Text: m.ID}, {Text: label, Tone: toneOf(tone)}},
			Detail: detail,
		})
	}
	if len(nodes) == 0 {
		detail := "No models known for this provider."
		switch {
		case d.loading:
			detail = "Fetching models…"
		case q != "":
			detail = "No model matches."
		}
		nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "none", Detail: detail})
	} else if d.edit == "" {
		// When adding: say up front when there is nothing left to add,
		// rather than offering rows that can only answer "already in the
		// plan". The rows stay, so it is plain which models are taken.
		taken := 0
		for _, n := range nodes {
			if n.Kind == shell.NodeRow && n.Detail == alreadyInPlan {
				taken++
			}
		}
		if taken == len(nodes) {
			nodes = append([]shell.Node{shell.Node{
				Kind: shell.NodeNote, ID: "alltaken", Detail: "Every model of this provider is already in the plan.",
			}}, nodes...)
		}
	}
	d.list.SetRows(nodes)
	d.list.Home()
}

func (d *addDialog) titleOf(name string) string {
	for _, pr := range d.app.snap.Providers {
		if pr.Name == name && pr.Title != "" {
			return pr.Title
		}
	}
	return name
}

// openProvider moves to that provider's models and fetches them when nothing
// is known yet, so a provider the catalogue does not list still works.
func (d *addDialog) openProvider(name string) tea.Cmd {
	d.step = 1
	d.provider = name
	d.title = d.titleOf(name)
	d.in.SetValue("")
	d.err = ""
	d.stopFetch()
	d.models = d.app.be.Models(name)
	d.buildModels()
	if len(d.models) == 0 {
		return d.fetch(name)
	}
	return nil
}

// fetch asks the backend for the provider's models and keeps reading the
// stream until it ends or the dialog stops it.
func (d *addDialog) fetch(provider string) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	d.refCtx, d.cancel = ctx, cancel
	ch := d.app.be.Refresh(ctx, provider)
	if ch == nil {
		d.stopFetch()
		return nil
	}
	d.loading = true
	d.refCh = ch
	d.buildModels()
	return waitModels(ctx, ch, provider)
}

// stopFetch cancels the fetch the dialog is reading.
func (d *addDialog) stopFetch() {
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	d.loading = false
	d.refCh = nil
	d.refCtx = nil
}

// back returns to the provider list from the model list.
func (d *addDialog) back() {
	d.step = 0
	d.provider = ""
	d.title = ""
	d.in.SetValue("")
	d.err = ""
	d.stopFetch()
	d.models = nil
	d.buildProviders()
}

func (d *addDialog) key(p *planPage, k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if k.Mod&tea.ModCtrl != 0 && k.Code == 'c' {
		return p, tea.Quit
	}
	switch {
	case k.Code == tea.KeyEscape:
		if d.step == 1 && d.edit == "" {
			d.back()
			return p, nil
		}
		// From the provider list, or from an edit (which has no provider
		// list to go back to), escape closes the dialog.
		d.stopFetch()
		p.add = nil
		return p, nil
	case k.Code == tea.KeyUp:
		d.list.Move(-1)
		return p, nil
	case k.Code == tea.KeyDown:
		d.list.Move(1)
		return p, nil
	case isSubmit(k):
		return p, d.choose(p)
	}
	before := d.in.Value()
	nm, cmd := d.in.Update(k)
	d.in = nm.(tui.Input)
	if d.in.Value() != before {
		d.err = ""
		if d.step == 0 {
			d.buildProviders()
		} else {
			d.buildModels()
		}
	}
	return p, cmd
}

// replace swaps the edited row for the chosen model of the shown provider.
// It saves the whole plan so the order other rows have is kept.
func (d *addDialog) replace(p *planPage, model string) tea.Cmd {
	from := d.edit
	to := d.provider + "/" + model
	if from == to {
		p.add = nil
		return nil
	}
	kept := make([]string, 0, len(p.app.planTargets))
	for _, t := range p.app.planTargets {
		if t == to {
			d.err = "already in the plan"
			return nil
		}
	}
	for _, t := range p.app.planTargets {
		if t == from {
			kept = append(kept, to)
			continue
		}
		kept = append(kept, t)
	}
	if pb, ok := d.app.be.(PlanBackend); ok {
		if err := pb.ReplacePlanTarget(from, []string{to}); err != nil {
			d.err = err.Error()
			return nil
		}
	}
	p.app.planTargets = kept
	p.app.planDirty = true
	p.add = nil
	p.app.refresh()
	p.Refresh()
	p.table.Select(to)
	p.app.rebuild(TabHome)
	return nil
}

// openEdit fetches the provider's models when the dialog opens on a row whose
// provider is not known yet, so the list is never blank.
func (d *addDialog) openEdit() tea.Cmd {
	if len(d.models) > 0 {
		d.models = d.app.be.Models(d.provider)
		if len(d.models) > 0 {
			d.buildModels()
			return nil
		}
	}
	return d.fetch(d.provider)
}

// paste puts pasted text into the dialog's filter field.
func (d *addDialog) paste(pm tea.PasteMsg) {
	before := d.in.Value()
	nm, _ := d.in.Update(pm)
	d.in = nm.(tui.Input)
	if d.in.Value() != before {
		d.err = ""
		if d.step == 0 {
			d.buildProviders()
		} else {
			d.buildModels()
		}
	}
}

func (d *addDialog) choose(p *planPage) tea.Cmd {
	n, ok := d.list.Selected()
	if !ok {
		return nil
	}
	if d.step == 0 {
		return d.openProvider(strings.TrimPrefix(n.ID, "p:"))
	}
	model := strings.TrimPrefix(n.ID, "m:")
	target := d.provider + "/" + model
	if d.edit != "" {
		return d.replace(p, model)
	}
	for _, t := range p.app.planTargets {
		if t == target {
			d.err = "already in the plan"
			return nil
		}
	}
	p.app.planTargets = append(p.app.planTargets, target)
	p.app.planDirty = true
	p.add = nil
	p.Refresh()
	p.table.Select(target)
	return nil
}

// addView draws the dialog in the middle of the body. The box is as wide
// as what it shows needs: the list is first laid out for the full room the
// page has, the box is measured from those lines, and the list is then laid
// out once more for the box. A model name and its note are therefore shown
// whole whenever the terminal has the space.
func (p *planPage) addView() string {
	d := p.add
	verb := "Add target"
	if d.edit != "" {
		verb = "Change model"
	}
	title := verb
	if d.step == 1 {
		title = verb + " · " + d.title
	}
	room := max(p.l.BodyW-4, 20)
	const footer = "↑↓ move · enter choose · esc back"
	body := func() []string {
		d.list.Width = room - 4
		d.list.Height = addListRows(p.l.BodyH)
		lines := []string{d.in.View().Content, ""}
		if d.err != "" {
			lines = append(lines, p.th.Err.Render(d.err), "")
		}
		return append(lines, splitLines(d.list.View())...)
	}
	box := shell.Box{Title: title, Body: body(), Footer: footer}
	w := shell.DialogWidth(box, room)
	d.list.Width = w - 4 // the box is narrower than the room: fit the rows to it
	box.Body = body()
	return strings.Join(shell.Center(shell.Dialog(p.th, w, p.app.opts.UTF8, box), p.l.BodyW), "\n")
}
