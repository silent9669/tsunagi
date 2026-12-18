package app

import (
	"context"
	"fmt"
	"strings"

	"charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/silent9669/tsunagi/internal/tui"
	"github.com/silent9669/tsunagi/internal/tui/shell"
)

// providersPage is the configuration surface: every provider, its accounts
// and keys, and what its key can serve right now.
//
// It has two regions: the provider list on the left and the selected
// provider's models on the right, so adding a key, checking a model and
// choosing one never leaves the page.
type providersPage struct {
	app   *App
	th    tui.Theme
	l     shell.Layout
	list  shell.Table
	det   shell.Table
	focus int // 0 list, 1 detail

	provider   string
	remove     *removePrompt
	form       *keyForm
	models     []Model
	refreshing bool
	fetched    bool           // a first fetch for this visit already ran
	refCh      <-chan []Model // the refresh still answering, if any
	err        string
	notice     string
}

func newProvidersPage(a *App, l shell.Layout) *providersPage {
	p := &providersPage{app: a, th: a.theme, l: l}
	p.list = shell.NewTable(a.theme, l.BodyW, l.BodyH)
	p.det = shell.NewTable(a.theme, l.BodyW, l.BodyH)
	p.Refresh()
	return p
}

func (p *providersPage) Title() string {
	if p.provider == "" {
		return "Providers"
	}
	return "Providers › " + p.titleOf(p.provider)
}

func (p *providersPage) titleOf(name string) string {
	for _, pr := range p.app.snap.Providers {
		if pr.Name == name {
			if pr.Title != "" {
				return pr.Title
			}
			return name
		}
	}
	return name
}

func (p *providersPage) providerOf(name string) (Provider, bool) {
	for _, pr := range p.app.snap.Providers {
		if pr.Name == name {
			return pr, true
		}
	}
	return Provider{}, false
}

// Refresh rebuilds both regions from the snapshot.
func (p *providersPage) Refresh() {
	p.buildList()
	p.buildDetail()
}

func (p *providersPage) buildList() {
	var nodes []shell.Node
	groups := []struct{ title, kind string }{
		{"READY", ""}, {"FREE", "free"}, {"PLANS", "plan"}, {"PAID", "paid"}, {"LOCAL", "local"},
	}
	seen := map[string]bool{}
	for _, g := range groups {
		var rows []Provider
		for _, pr := range p.app.snap.Providers {
			if seen[pr.Name] {
				continue
			}
			ready := pr.Ready()
			switch {
			case g.kind == "":
				if !ready || pr.Kind == "local" {
					continue
				}
			case g.kind == "local":
				if pr.Kind != "local" {
					continue
				}
			default:
				if ready || pr.Kind != g.kind {
					continue
				}
			}
			seen[pr.Name] = true
			rows = append(rows, pr)
		}
		if len(rows) == 0 {
			continue
		}
		nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: g.title})
		for _, pr := range rows {
			title := pr.Title
			if title == "" {
				title = pr.Name
			}
			cells := []shell.Cell{{Text: title}}
			detail := ""
			switch {
			case len(pr.Accounts) > 1:
				detail = fmt.Sprintf("%d keys", len(pr.Accounts))
			case pr.Auth != "":
				detail = "sign-in"
			case !pr.Ready():
				detail = "needs a key"
			case pr.Verified > 0:
				detail = fmt.Sprintf("%d verified", pr.Verified)
			}
			nodes = append(nodes, shell.Node{Kind: shell.NodeRow, ID: pr.Name, Cells: cells, Detail: detail})
		}
	}
	if len(nodes) == 0 {
		nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "none", Detail: "No providers found."})
	}
	p.list.SetRows(nodes)
	if p.provider == "" {
		p.list.Home()
		if n, ok := p.list.Selected(); ok {
			p.provider = n.ID
		}
	}
	if p.provider != "" {
		p.list.Select(p.provider)
	}
}

func (p *providersPage) buildDetail() {
	if _, ok := p.providerOf(p.provider); !ok {
		p.det.SetRows(nil)
		return
	}
	p.det.SetRows(p.detailNodes())
}

// detailNodes builds the detail pane's rows without drawing them.
func (p *providersPage) detailNodes() []shell.Node {
	var nodes []shell.Node
	pr, ok := p.providerOf(p.provider)
	if !ok {
		return nil
	}
	header := pr.Title
	if header == "" {
		header = pr.Name
	}
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: header})
	nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "dialect", Detail: apiLine(pr)})

	if len(pr.Accounts) == 0 {
		nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "nokey", Detail: "No key stored."})
	}
	for i, a := range pr.Accounts {
		style := shell.ToneDim
		if a.State == "ready" {
			style = shell.ToneOK
		}
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeRow, ID: "acct:" + a.Label,
			Cells: []shell.Cell{
				{Text: a.Label},
				{Text: a.Kind, Tone: shell.ToneDim},
				{Text: a.State, Tone: style},
			},
			Detail: a.Detail,
		})
		_ = i
	}
	if pr.Auth != "" {
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeNote, ID: "auth",
			Detail: "Sign in with: tsunagi login " + pr.Name,
		})
	}
	if pr.Kind != "local" && pr.Auth == "" {
		label := "+ Add a key"
		if len(pr.Accounts) > 0 {
			label = "+ Add another key"
		}
		nodes = append(nodes, shell.Node{Kind: shell.NodeAction, ID: "addkey", Cells: []shell.Cell{{Text: label, Tone: shell.ToneAccent}}})
	}

	// Prefer the answer just received: it is the newest truth the page has,
	// and the backend may already have moved on. Without a fetch answer, fall
	// back to what the backend knows.
	conferred := p.models
	if len(conferred) == 0 {
		conferred = p.app.be.Models(pr.Name)
	}
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: "MODELS"})
	if len(conferred) == 0 {
		nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "nomodels", Detail: "No models known. Add a key, then refresh."})
	}
	for _, m := range conferred {
		label, tone := m.Verify.Label()
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeRow, ID: "model:" + pr.Name + "/" + m.ID,
			Cells: []shell.Cell{
				{Text: m.ID},
				{Text: label, Tone: toneOf(tone)},
			},
			Detail: m.Note,
		})
	}
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: "ACTIONS"})
	refresh := "Refresh models"
	if p.refreshing {
		refresh = "Refreshing…"
	}
	nodes = append(nodes, shell.Node{Kind: shell.NodeAction, ID: "refresh", Cells: []shell.Cell{{Text: refresh}}})

	return nodes
}

func apiLine(pr Provider) string {
	kind := pr.Kind
	if kind == "" {
		kind = "paid"
	}
	line := kind + " · " + pr.Dialect
	if pr.BaseURL != "" && pr.Kind != "local" {
		line += " · " + pr.BaseURL
	}
	return line
}

func (p *providersPage) Body() string {
	if p.form != nil {
		return p.form.View()
	}
	if p.remove != nil {
		return p.removeLine()
	}
	left := p.list.View()
	right := p.det.View()
	width := p.l.BodyW
	if width < 70 || !p.l.Sidebar() {
		// one column: the detail under the list
		lines := []string{left, ""}
		if p.err != "" {
			lines = append(lines, p.th.Err.Render(p.err), "")
		}
		if p.notice != "" {
			lines = append(lines, p.th.Dim.Render(p.notice), "")
		}
		return strings.Join(append(lines, right), "\n")
	}
	leftW := providerListW(width, p.list.Nodes)
	rightW := width - leftW - 2
	lp := padBlock(left, leftW)
	rp := padBlock(right, rightW)
	rows := max(len(lp), len(rp))
	var b strings.Builder
	for i := 0; i < rows; i++ {
		l, r := strings.Repeat(" ", leftW), ""
		if i < len(lp) {
			l = lp[i]
		}
		if i < len(rp) {
			r = rp[i]
		}
		b.WriteString(l + "  " + r)
		if i < rows-1 {
			b.WriteString("\n")
		}
	}
	out := b.String()
	if p.err != "" {
		out = p.th.Err.Render(p.err) + "\n\n" + out
	}
	return out
}

func (p *providersPage) Hints() []shell.Hint {
	if p.form != nil {
		return p.form.Hints()
	}
	if p.remove != nil {
		return []shell.Hint{shell.H("y", "remove"), shell.H("n", "keep")}
	}
	if p.focus == 1 {
		return []shell.Hint{shell.H("j/k", "move"), shell.H("enter", "choose"), shell.H("a", "add key"), shell.H("d", "remove"), shell.H("r", "refresh"), shell.H("h", "back")}
	}
	return []shell.Hint{shell.H("j/k", "move"), shell.H("enter", "open"), shell.H("q", "quit")}
}

func (p *providersPage) Init() tea.Cmd { return nil }

// Typing reports that the key form owns the keyboard, so tab numbers and the
// tab key go into the field instead of switching pages.
func (p *providersPage) Typing() bool { return p.form != nil || p.remove != nil }

func (p *providersPage) FocusNext(d int) {
	p.focus = (p.focus + d + 2) % 2
}

func (p *providersPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if p.form != nil {
		return p.updateForm(msg)
	}
	if p.remove != nil {
		if k, ok := msg.(tea.KeyPressMsg); ok {
			return p.answerRemove(k)
		}
		return p, nil
	}
	switch v := msg.(type) {
	case shell.Sized:
		p.l = p.l.WithBody(v.W, v.H)
		p.resize()
	case modelsMsg:
		if v.provider == p.provider {
			p.models = v.models
			p.refreshing = false
		}
		p.Refresh()
	case tea.KeyPressMsg:
		return p.key(v)
	case tea.MouseClickMsg:
		return p, nil
	}
	return p, nil
}

func (p *providersPage) resize() {
	h := max(p.l.BodyH, 1)
	leftW := providerListW(p.l.BodyW, p.list.Nodes)
	p.list.Width, p.list.Height = min(leftW, 100), h
	p.det.Width, p.det.Height = min(p.l.BodyW-leftW-2, 100), h
}

// providerListW sizes the provider column to its own content: wide enough
// that no name or note is cut, and never more than a third of the body. The
// fixed 38 the first version used starved the detail column on wide
// terminals, which is what cut the model list to an ellipsis.
func providerListW(bodyW int, nodes []shell.Node) int {
	want := 0
	for _, n := range nodes {
		if n.Kind == shell.NodeHead || n.Kind == shell.NodeNote {
			continue
		}
		cols := 0
		for _, c := range n.Cells {
			cols += lipgloss.Width(c.Text) + 2
		}
		cols += lipgloss.Width(n.Detail) + 4 // the cursor column
		want = max(want, cols)
	}
	left := max(min(want, bodyW*2/5), 20)
	left = min(left, max(bodyW-32, 12))
	return left
}

func (p *providersPage) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	t := &p.list
	if p.focus == 1 {
		t = &p.det
	}
	switch {
	case isRune(k, 'j') || k.Code == tea.KeyDown:
		t.Move(1)
		if p.focus == 0 {
			return p, p.selectProvider()
		}
	case isRune(k, 'k') || k.Code == tea.KeyUp:
		t.Move(-1)
		if p.focus == 0 {
			return p, p.selectProvider()
		}
	case isRune(k, 'g'):
		t.Home()
	case isRune(k, 'G'):
		t.End()
	case k.Code == tea.KeyEscape:
		if p.focus == 1 {
			p.focus = 0
		}
	case isSubmit(k):
		if p.focus == 0 {
			if n, ok := p.list.Selected(); ok {
				p.provider = n.ID
				p.models = nil
				p.focus = 1
				p.buildDetail()
				return p, p.startRefresh()
			}
			return p, nil
		}
		if n, ok := p.det.Selected(); ok {
			return p.chooseDetail(n)
		}
	case isRune(k, 'l') || isRune(k, 'h') || k.Code == tea.KeyTab || k.Code == tea.KeyRight || k.Code == tea.KeyLeft:
		// After enter, so returning a key covers both: enter opens the
		// provider and j/k walk its keys, while l and tab move the focus.
		p.FocusNext(1)
	case isRune(k, 'a'):
		// Adding a key only ever means "for the provider showing", so the key
		// works from either region; the detail pane's cursor is a list of keys
		// and models, not a menu of providers.
		return p.openKeyForm()
	case isRune(k, 'r'):
		// Works from either region: refresh always means the provider shown.
		return p, p.startRefresh()
	case isRune(k, 'd') || isRune(k, 'x'):
		// Removing a provider removes every key it holds, so it asks first.
		if p.form == nil && p.remove != nil {
			return p, p.confirmRemove()
		}
		if _, ok := p.det.Selected(); ok && p.focus == 1 {
			p.remove = &removePrompt{provider: p.provider, accounts: p.accountCount(), title: p.titleOf(p.provider)}
			return p, nil
		}
	}
	return p, nil
}

func (p *providersPage) selectProvider() tea.Cmd {
	if n, ok := p.list.Selected(); ok && n.ID != p.provider {
		p.provider = n.ID
		p.models = nil
		p.buildDetail()
	}
	return nil
}

func (p *providersPage) chooseDetail(n shell.Node) (tea.Model, tea.Cmd) {
	switch n.ID {
	case "addkey":
		return p.openKeyForm()
	case "refresh":
		return p, p.startRefresh()
	}
	return p, nil
}

func (p *providersPage) openKeyForm() (tea.Model, tea.Cmd) {
	pr, ok := p.providerOf(p.provider)
	if !ok {
		return p, nil
	}
	if pr.Auth != "" {
		p.err = "this provider signs in; run: tsunagi login " + pr.Name
		return p, nil
	}
	account := ""
	if len(pr.Accounts) > 0 {
		account = p.app.be.NextAccount(pr.Name)
	}
	p.form = newKeyForm(p.th, p.titleOf(pr.Name), account != "", p.l.BodyW)
	return p, nil
}

func (p *providersPage) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case shell.Sized:
		p.l = p.l.WithBody(v.W, v.H)
		p.form.Resize(min(v.W, 100))
		return p, nil
	case tea.KeyPressMsg:
		if v.Code == tea.KeyEscape {
			p.form = nil
			return p, nil
		}
		if isSubmit(v) {
			key := strings.TrimSpace(p.form.Value())
			if key == "" {
				p.form.err = "paste a key first"
				return p, nil
			}
			pr, ok := p.providerOf(p.provider)
			if !ok {
				p.form = nil
				return p, nil
			}
			account := ""
			if len(pr.Accounts) > 0 {
				account = p.app.be.NextAccount(pr.Name)
			}
			if err := p.app.be.SaveKey(pr.Name, account, key); err != nil {
				p.form.err = err.Error()
				return p, nil
			}
			p.form = nil
			p.app.refresh()
			p.Refresh()
			p.notice = "key stored; checking what it can serve"
			return p, p.startRefresh()
		}
		p.form.Update(v)
		return p, nil
	case modelsMsg:
		return p.Update(msg)
	}
	return p, nil
}

// startRefresh asks the backend to re-check this provider's models against
// the stored key, so a tier limit shows up as a row rather than as a failed
// request later.
func (p *providersPage) startRefresh() tea.Cmd {
	if p.provider == "" {
		return nil
	}
	ch := p.app.be.Refresh(context.Background(), p.provider)
	if ch == nil {
		p.notice = "this provider cannot be checked here"
		return nil
	}
	p.refreshing = true
	p.refCh = ch
	p.buildDetail()
	return waitModels(context.Background(), ch, p.provider)
}

// takeRefresh hands back the channel a running refresh is still reading, so
// the app can ask for its next answer.
func (p *providersPage) takeRefresh() <-chan []Model { return p.refCh }

// endRefresh marks a refresh finished when its channel closes.
func (p *providersPage) endRefresh(provider string) {
	if provider != p.provider {
		return
	}
	p.refreshing = false
	p.refCh = nil
	p.buildDetail()
}

// applyModels takes a refresh answer and redraws. Storing the list without
// rebuilding the detail pane is what left the window on "Refreshing..." with
// the models already in hand.
func (p *providersPage) applyModels(v modelsMsg) {
	if v.provider != p.provider {
		return
	}
	p.models = p.app.be.Models(v.provider)
	if len(p.models) == 0 {
		p.models = v.models
	}
	p.det.SetRows(p.detailNodes())
}

// accountCount is how many keys the provider holds, for the prompt's words.
func (p *providersPage) accountCount() int {
	pr, ok := p.providerOf(p.provider)
	if !ok {
		return 0
	}
	return len(pr.Accounts)
}

// removePrompt asks before a provider's keys go. It is a row, not a screen:
// y confirms, anything else cancels.
type removePrompt struct {
	provider string
	accounts int
	title    string
}

func (p *providersPage) confirmRemove() tea.Cmd { return nil }

// removeLine is the question, drawn under the page title.
func (p *providersPage) removeLine() string {
	keys := "key"
	if p.remove.accounts > 1 {
		keys = fmt.Sprintf("%d keys", p.remove.accounts)
	}
	who := p.remove.title
	if who == "" {
		who = p.remove.provider
	}
	return strings.Join([]string{
		p.th.Err.Render("Remove " + who + "?"),
		"",
		p.th.Text.Render("This deletes " + keys + " for " + who + " from the keychain."),
		p.th.Dim.Render("The provider stays in the list; add a key again to use it."),
		"",
		p.th.Accent.Render("y") + p.th.Dim.Render(" remove") + "   " +
			p.th.Accent.Render("n") + p.th.Dim.Render(" keep"),
	}, "\n")
}

// answerRemove carries out or cancels a pending removal.
func (p *providersPage) answerRemove(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	pending := p.remove
	p.remove = nil
	if !isRune(k, 'y') && !isRune(k, 'Y') {
		return p, nil
	}
	if pending == nil {
		return p, nil
	}
	if err := p.app.be.RemoveKeys(pending.provider); err != nil {
		p.err = err.Error()
		return p, nil
	}
	p.err = ""
	p.notice = pending.provider + " removed"
	p.models = nil
	p.app.refresh()
	p.Refresh()
	return p, nil
}

// keyForm is the masked key field. The secret is never echoed back.
type keyForm struct {
	in      tui.Input
	th      tui.Theme
	title   string
	another bool
	err     string
	width   int
}

func newKeyForm(th tui.Theme, provider string, another bool, width int) *keyForm {
	placeholder := "Paste the " + provider + " key"
	if another {
		placeholder = "Paste another " + provider + " key"
	}
	in := tui.NewInput(placeholder, true, th, true)
	in.SetPrompt("key › ")
	return &keyForm{in: in, th: th, title: provider, another: another, width: width}
}

func (f *keyForm) Value() string { return f.in.Value() }

func (f *keyForm) Update(k tea.KeyPressMsg) {
	nm, _ := f.in.Update(k)
	f.in = nm.(tui.Input)
}

func (f *keyForm) Resize(w int) { f.width = w }

func (f *keyForm) Hints() []shell.Hint {
	return []shell.Hint{shell.H("enter", "save and check"), shell.H("esc", "cancel")}
}

func (f *keyForm) View() string {
	lines := []string{
		f.th.Dim.Render("STORE A KEY"), "",
		f.th.Text.Render(f.title), "",
		f.in.View().Content, "",
		f.th.Dim.Render("It goes to the macOS keychain. tsunagi then checks which of this key's models can serve tool calls."),
	}
	if f.err != "" {
		lines = append(lines, "", f.th.Err.Render(f.err))
	}
	return strings.Join(lines, "\n")
}

// padBlock splits a block into lines and pads to at least w columns, so two
// blocks can be printed side by side.
func padBlock(s string, w int) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		out = append(out, shell.PadRight(l, w))
	}
	return out
}

func (p *providersPage) View() tea.View { return tea.NewView(p.Body()) }
