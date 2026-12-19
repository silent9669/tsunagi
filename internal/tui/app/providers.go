package app

import (
	"context"
	"fmt"
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
	"github.com/silent9669/tsunagi/internal/tui/shell"
)

// providersPage lists the providers, and opens one into a full page: its
// configuration, its keys and the models that key can serve. There is one
// column, like every other tab: the sidebar carries navigation, the body
// carries one thing at a time.
type providersPage struct {
	app  *App
	th   tui.Theme
	l    shell.Layout
	list shell.Table
	det  shell.Table

	inDetail bool
	provider string

	in        tui.Input
	searching bool

	remove *removePrompt
	form   *keyForm
	info   *infoDialog

	models     []Model
	refreshing bool
	refCh      <-chan []Model
	refCtx     context.Context // ends when the page stops reading
	cancel     context.CancelFunc
	err        string
	notice     string
}

func newProvidersPage(a *App, l shell.Layout) *providersPage {
	p := &providersPage{app: a, th: a.theme, l: l}
	p.list = shell.NewTable(a.theme, l.BodyW, l.BodyH)
	p.det = shell.NewTable(a.theme, l.BodyW, l.BodyH)
	in := tui.NewInput("type to filter", false, a.theme, a.opts.UTF8)
	in.SetPrompt("/")
	p.in = in
	p.Refresh()
	return p
}

func (p *providersPage) Title() string {
	if p.inDetail && p.provider != "" {
		return "Providers › " + p.titleOf(p.provider)
	}
	return "Providers"
}

// The two-letter icon helpers keep a glyph off a terminal that cannot draw
// it, and keep buttons readable when colour is off.

func (p *providersPage) icon(glyph, fallback string) string {
	if p.app.opts.UTF8 {
		return glyph
	}
	return fallback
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

// Refresh rebuilds both views from the snapshot.
func (p *providersPage) Refresh() {
	p.buildList()
	p.buildDetail()
}

func (p *providersPage) query() string {
	if !p.searching {
		return ""
	}
	return strings.TrimSpace(p.in.Value())
}

func (p *providersPage) buildList() {
	q := p.query()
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
			// READY holds everything that can serve a request today. A
			// local server that is answering is one of them: it needs no
			// key because it is the user's own machine, and leaving it out
			// of READY hid a server the plan could run on. LOCAL lists the
			// ones that are not answering.
			switch {
			case g.kind == "":
				if !ready {
					continue
				}
			case g.kind == "local":
				if pr.Kind != "local" || ready {
					continue
				}
			default:
				if ready || pr.Kind != g.kind {
					continue
				}
			}
			rows = append(rows, pr)
			seen[pr.Name] = true
		}
		var items []shell.Node
		for _, pr := range rows {
			title := pr.Title
			if title == "" {
				title = pr.Name
			}
			state, tone, detail := rowState(pr)
			if q != "" && tui.RankMatch(q, title+" "+pr.Name+" "+pr.Kind+" "+pr.BaseURL+" "+state+" "+detail) <= 0 {
				continue
			}
			items = append(items, shell.Node{
				Kind: shell.NodeRow, ID: pr.Name,
				Cells:  []shell.Cell{{Text: title}, {Text: state, Tone: tone}},
				Detail: detail,
			})
		}
		if len(items) == 0 {
			continue
		}
		if len(nodes) > 0 {
			nodes = append(nodes, shell.Node{Kind: shell.NodeDim, ID: "-" + g.title})
		}
		nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: g.title})
		nodes = append(nodes, items...)
	}
	if len(nodes) == 0 {
		detail := "No providers found."
		if q != "" {
			detail = "No provider matches."
		}
		nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "none", Detail: detail})
	}
	p.list.SetRows(nodes)
}

// rowState is a provider row's state column: its tone carries whether it can
// be used, so the eye reads the list by colour rather than by reading every
// line. The note after it stays dim.
func rowState(pr Provider) (string, shell.Tone, string) {
	switch {
	case !pr.Ready():
		if pr.Auth != "" {
			return "sign-in", shell.ToneDim, "not signed in"
		}
		return "no key", shell.ToneDim, ""
	case len(pr.Accounts) > 1:
		return "ready", shell.ToneOK, fmt.Sprintf("%d keys", len(pr.Accounts))
	case pr.Verified > 0:
		return "ready", shell.ToneOK, fmt.Sprintf("%d verified", pr.Verified)
	}
	return "ready", shell.ToneOK, ""
}

func (p *providersPage) buildDetail() {
	if !p.inDetail {
		return
	}
	if _, ok := p.providerOf(p.provider); !ok {
		p.det.SetRows(nil)
		return
	}
	p.det.SetRows(p.detailNodes())
}

// detailNodes is the provider's page: endpoint, keys, models, actions.
func (p *providersPage) detailNodes() []shell.Node {
	pr, ok := p.providerOf(p.provider)
	if !ok {
		return nil
	}
	q := p.query()
	var nodes []shell.Node

	nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "dialect", Detail: apiLine(pr)})
	nodes = append(nodes, shell.Node{Kind: shell.NodeDim, ID: "-dialect"})
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: "KEYS"})
	if len(pr.Accounts) == 0 {
		nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "nokey", Detail: "No key stored."})
	}
	for _, a := range pr.Accounts {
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
	}
	if pr.Auth != "" {
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeNote, ID: "auth",
			Detail: "Sign in with: tsunagi login " + pr.Name,
		})
	}
	if pr.Keyless {
		// A keyless provider is not used until the user chooses it. Until
		// then its page says what that means and offers the choice; after,
		// it offers the way back.
		chosen := keylessChosen(pr)
		nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "keylessguide", Detail: keylessGuide(pr)})
		label, id := p.icon("✓ ", "v ")+"Use with no key", "usekeyless"
		if chosen {
			label, id = p.icon("✕ ", "x ")+"Stop using without a key", "unusekeyless"
		}
		nodes = append(nodes, shell.Node{Kind: shell.NodeAction, ID: id, Cells: []shell.Cell{{Text: label, Tone: shell.ToneAccent}}})
	}
	if pr.Kind != "local" && pr.Auth == "" {
		label := p.icon("+ ", "+") + "Add a key"
		if len(pr.Accounts) > 0 {
			label = p.icon("+ ", "+") + "Add another key"
		}
		nodes = append(nodes, shell.Node{Kind: shell.NodeAction, ID: "addkey", Cells: []shell.Cell{{Text: label, Tone: shell.ToneAccent}}})
	}
	if n := storedKeyCount(pr); n > 0 {
		word := "key"
		if n > 1 {
			word = "keys"
		}
		label := p.icon("✕ ", "x ") + fmt.Sprintf("Remove %d %s", n, word)
		nodes = append(nodes, shell.Node{Kind: shell.NodeAction, ID: "removekeys", Cells: []shell.Cell{{Text: label, Tone: shell.ToneErr}}})
	}

	conferred := p.models
	if len(conferred) == 0 {
		conferred = p.app.be.Models(pr.Name)
	}
	// Some providers answer a model that needs an account with "sign in".
	// That is not a tier block: say where to sign in and that r checks
	// again, so the model can be made usable.
	if hasSignIn(conferred) {
		if pr.LoginURL != "" {
			nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "signin",
				Detail: "Sign in at " + pr.LoginURL + ", then press r to check again."})
			nodes = append(nodes, shell.Node{Kind: shell.NodeAction, ID: "login",
				Cells:  []shell.Cell{{Text: p.icon("↗ ", "-> ") + "Open sign-in page", Tone: shell.ToneAccent}},
				Detail: pr.LoginURL})
		} else {
			nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "signin",
				Detail: "Sign in to this provider, then press r to check again."})
		}
	}
	// A blank row separates the keys and their actions from the models,
	// the way the provider list separates its groups.
	nodes = append(nodes, shell.Node{Kind: shell.NodeDim, ID: "-keys"})
	head := "MODELS"
	shown := conferred
	if q != "" {
		shown = nil
		for _, m := range conferred {
			if tui.RankMatch(q, m.ID+" "+m.Note) > 0 {
				shown = append(shown, m)
			}
		}
	}
	nodes = append(nodes, shell.Node{Kind: shell.NodeHead, ID: head, Detail: modelProgress(conferred)})
	switch {
	case len(conferred) == 0 && p.refreshing:
		nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "fetching", Detail: "Fetching models…"})
	case len(conferred) == 0:
		nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "nomodels", Detail: "No models known. Add a key, then refresh."})
	case len(shown) == 0:
		nodes = append(nodes, shell.Node{Kind: shell.NodeNote, ID: "nomatch", Detail: "No model matches."})
	}
	for _, m := range shown {
		label, tone := m.Verify.Label()
		nodes = append(nodes, shell.Node{
			Kind: shell.NodeRow, ID: "model:" + pr.Name + "/" + m.ID,
			Cells: []shell.Cell{
				{Text: m.ID},
				{Text: label, Tone: toneOf(tone)},
			},
			Detail: modelNote(m),
		})
	}

	refresh := p.icon("↻ ", "~ ") + "Refresh models"
	if p.refreshing {
		refresh = p.icon("↻ ", "~ ") + "Refreshing…"
	}
	nodes = append(nodes, shell.Node{Kind: shell.NodeDim, ID: "-models"})
	nodes = append(nodes, shell.Node{Kind: shell.NodeAction, ID: "refresh", Cells: []shell.Cell{{Text: refresh}}})
	return nodes
}

// modelProgress is the line under the MODELS heading: how many models have a
// settled answer, how many are waiting for one, and how many were never
// asked. A list that is still filling in then reads as unfinished work
// rather than as failures.
func modelProgress(models []Model) string {
	if len(models) == 0 {
		return ""
	}
	settled, waiting, never, signin := 0, 0, 0, 0
	for _, m := range models {
		switch {
		case m.Verify.Final():
			settled++
		case m.Verify == Transient:
			waiting++
		case m.Verify == SignIn:
			signin++
		default:
			never++
		}
	}
	parts := []string{fmt.Sprintf("%d of %d checked", settled, len(models))}
	if never > 0 {
		parts = append(parts, fmt.Sprintf("%d not checked yet", never))
	}
	if waiting > 0 {
		parts = append(parts, fmt.Sprintf("%d waiting", waiting))
	}
	if signin > 0 {
		parts = append(parts, fmt.Sprintf("%d need sign-in", signin))
	}
	if len(parts) == 1 {
		return fmt.Sprintf("all %d checked", settled)
	}
	return strings.Join(parts, ", ")
}

// hasSignIn reports whether any model wants a signed-in account.
func hasSignIn(models []Model) bool {
	for _, m := range models {
		if m.Verify == SignIn {
			return true
		}
	}
	return false
}

// modelNote is a model row's note: the provider's words, or for a transient
// answer when the model is asked again.
func modelNote(m Model) string {
	if m.Verify != Transient || m.Retry.IsZero() {
		return m.Note
	}
	return fmt.Sprintf("asked again after %s", m.Retry.Format("15:04"))
}

// keylessChosen reports whether the user has chosen to use this provider
// with no key.
func keylessChosen(pr Provider) bool {
	for _, a := range pr.Accounts {
		if a.Kind == "keyless" && a.State == "ready" {
			return true
		}
	}
	return false
}

// keylessGuide says what using a provider with no key means, so the choice
// is an informed one: its free models answer with no account, are rate
// limited per address, and may train on the traffic.
func keylessGuide(pr Provider) string {
	if keylessChosen(pr) {
		return "Free models answer with no key, rate limited per address. A stored key is used when one exists."
	}
	return "Not used yet. Its free models answer with no key, rate limited per address."
}

func storedKeyCount(pr Provider) int {
	n := 0
	for _, a := range pr.Accounts {
		switch {
		case a.Kind == "key":
			n++
		case a.Kind == "signin" && a.State == "ready":
			n++
		}
	}
	return n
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

// head is everything drawn above the table: the search field, a notice, or
// an error. It is what the table's height is measured against.
func (p *providersPage) head() []string {
	var out []string
	if p.searching {
		out = append(out, p.in.View().Content)
	}
	if p.err != "" {
		out = append(out, p.th.Err.Render(p.err))
	}
	if p.notice != "" {
		out = append(out, p.th.Dim.Render(p.notice))
	}
	if len(out) > 0 {
		out = append(out, "")
	}
	return out
}

func (p *providersPage) tbl() *shell.Table {
	if p.inDetail {
		return &p.det
	}
	return &p.list
}

func (p *providersPage) resize() {
	w := p.l.BodyW
	h := max(p.l.BodyH-len(p.head()), 1)
	p.list.Width, p.list.Height = w, h
	p.det.Width, p.det.Height = w, h
	nm, _ := p.in.Update(tea.WindowSizeMsg{Width: max(w-2, 8), Height: 1})
	p.in = nm.(tui.Input)
}

func (p *providersPage) Body() string {
	if p.form != nil {
		return p.formView()
	}
	if p.remove != nil {
		return p.removeView()
	}
	if p.info != nil {
		return p.infoView()
	}
	lines := p.head()
	lines = append(lines, p.tbl().View())
	return strings.Join(lines, "\n")
}

func (p *providersPage) Hints() []shell.Hint {
	if p.form != nil {
		return []shell.Hint{shell.H("enter", "save and check"), shell.H("esc", "cancel")}
	}
	if p.remove != nil {
		return []shell.Hint{shell.H("y", "remove"), shell.H("n", "keep"), shell.H("esc", "cancel")}
	}
	if p.info != nil {
		if p.info.link != "" {
			return []shell.Hint{shell.H("o", "open sign-in page"), shell.H("esc", "close")}
		}
		return []shell.Hint{shell.H("esc", "close")}
	}
	if p.searching {
		return []shell.Hint{shell.H("type", "filter"), shell.H("↑↓", "move"), shell.H("enter", "open"), shell.H("esc", "clear")}
	}
	if p.inDetail {
		return []shell.Hint{
			shell.H("j/k", "move"), shell.H("enter", "choose"), shell.H("a", "add key"),
			shell.H("d", "remove keys"), shell.H("r", "refresh"), shell.H("esc", "back"),
		}
	}
	return []shell.Hint{shell.H("j/k", "move"), shell.H("/", "search"), shell.H("enter", "open")}
}

func (p *providersPage) Init() tea.Cmd { return nil }

// Typing reports that a field owns the keyboard, so tab keys and digits go
// into it instead of switching pages.
func (p *providersPage) Typing() bool {
	return p.searching || p.form != nil || p.remove != nil || p.info != nil
}

func (p *providersPage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case shell.Sized:
		p.l = p.l.WithBody(v.W, v.H)
		p.resize()
		return p, nil
	}
	if p.form != nil {
		return p.updateForm(msg)
	}
	if p.remove != nil {
		if k, ok := msg.(tea.KeyPressMsg); ok {
			return p.answerRemove(k)
		}
		return p, nil
	}
	if p.info != nil {
		if k, ok := msg.(tea.KeyPressMsg); ok {
			return p.answerInfo(k)
		}
		return p, nil
	}
	switch v := msg.(type) {
	case modelsMsg:
		p.applyModels(v)
	case tea.KeyPressMsg:
		return p.key(v)
	case tea.PasteMsg:
		if p.searching {
			return p.paste(v)
		}
	case tea.MouseClickMsg:
		return p, nil
	}
	return p, nil
}

// paste puts pasted text into the search field. A paste arrives as its own
// message, not as key presses, so a screen that only handles KeyPressMsg
// silently drops it.
func (p *providersPage) paste(pm tea.PasteMsg) (tea.Model, tea.Cmd) {
	before := p.in.Value()
	nm, _ := p.in.Update(pm)
	p.in = nm.(tui.Input)
	if p.in.Value() != before {
		p.rebuildActive()
	}
	return p, nil
}

func (p *providersPage) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if k.Mod&tea.ModCtrl != 0 && k.Code == 'c' {
		return p, tea.Quit
	}
	if p.searching {
		return p.searchKey(k)
	}
	switch {
	case isRune(k, 'j') || k.Code == tea.KeyDown:
		p.tbl().Move(1)
	case isRune(k, 'k') || k.Code == tea.KeyUp:
		p.tbl().Move(-1)
	case isRune(k, 'g'):
		p.tbl().Home()
	case isRune(k, 'G'):
		p.tbl().End()
	case k.Code == tea.KeyPgDown || (k.Mod&tea.ModCtrl != 0 && k.Code == 'f'):
		p.tbl().Page(1)
	case k.Code == tea.KeyPgUp || (k.Mod&tea.ModCtrl != 0 && k.Code == 'b'):
		p.tbl().Page(-1)
	case k.Mod&tea.ModCtrl != 0 && k.Code == 'd':
		p.tbl().HalfPage(1)
	case k.Mod&tea.ModCtrl != 0 && k.Code == 'u':
		p.tbl().HalfPage(-1)
	case isRune(k, '/') || isRune(k, 'i'):
		p.startSearch()
	case k.Code == tea.KeyEscape:
		if p.inDetail {
			return p, p.back()
		}
	case isRune(k, 'h') || k.Code == tea.KeyLeft:
		if p.inDetail {
			return p, p.back()
		}
	case isSubmit(k):
		return p, p.chooseCurrent()
	case isRune(k, 'l') || k.Code == tea.KeyRight:
		if !p.inDetail {
			return p, p.openProvider()
		}
	}
	if p.inDetail {
		switch {
		case isRune(k, 'a') || isRune(k, 'A'):
			return p, p.openKeyForm()
		case isRune(k, 'd') || isRune(k, 'x'):
			return p, p.askRemove()
		case isRune(k, 'r'):
			return p, p.startRefresh()
		}
	}
	return p, nil
}

// chooseCurrent is Enter: it opens a provider from the list, or picks the
// highlighted row of a provider page.
func (p *providersPage) chooseCurrent() tea.Cmd {
	if !p.inDetail {
		return p.openProvider()
	}
	n, ok := p.det.Selected()
	if !ok {
		return nil
	}
	return p.chooseDetail(n)
}

func (p *providersPage) searchKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if k.Mod&tea.ModCtrl != 0 && k.Code == 'c' {
		return p, tea.Quit
	}
	switch {
	case k.Code == tea.KeyEscape:
		p.stopSearch()
		return p, nil
	case k.Code == tea.KeyUp:
		p.tbl().Move(-1)
		return p, nil
	case k.Code == tea.KeyDown:
		p.tbl().Move(1)
		return p, nil
	case isSubmit(k):
		return p, p.chooseCurrent()
	}
	before := p.in.Value()
	nm, cmd := p.in.Update(k)
	p.in = nm.(tui.Input)
	if p.in.Value() != before {
		p.rebuildActive()
	}
	return p, cmd
}

func (p *providersPage) startSearch() {
	p.searching = true
	p.in.SetValue("")
	p.in.SetPrompt("/")
	p.rebuildActive()
	p.resize()
}

func (p *providersPage) stopSearch() {
	p.searching = false
	p.in.SetValue("")
	p.rebuildActive()
	p.resize()
}

func (p *providersPage) rebuildActive() {
	if p.inDetail {
		p.buildDetail()
	} else {
		p.buildList()
	}
}

// openProvider opens the highlighted provider's page and fetches its models.
func (p *providersPage) openProvider() tea.Cmd {
	n, ok := p.list.Selected()
	if !ok {
		return nil
	}
	p.inDetail = true
	p.provider = n.ID
	p.models = nil
	p.err, p.notice = "", ""
	p.searching = false
	p.in.SetValue("")
	p.buildDetail()
	p.resize()
	return p.startRefresh()
}

// back returns to the provider list.
func (p *providersPage) back() tea.Cmd {
	p.inDetail = false
	p.provider = ""
	p.models = nil
	p.stopRefresh()
	p.err, p.notice = "", ""
	p.searching = false
	p.in.SetValue("")
	p.buildList()
	p.resize()
	return nil
}

func (p *providersPage) chooseDetail(n shell.Node) tea.Cmd {
	switch n.ID {
	case "addkey":
		return p.openKeyForm()
	case "removekeys":
		return p.askRemove()
	case "usekeyless", "unusekeyless":
		return p.useWithoutKey(n.ID == "usekeyless")
	case "login":
		return p.openLogin()
	case "refresh":
		return p.startRefresh()
	}
	return nil
}

func (p *providersPage) openKeyForm() tea.Cmd {
	pr, ok := p.providerOf(p.provider)
	if !ok {
		return nil
	}
	if pr.Auth != "" {
		p.err = "this provider signs in; run: tsunagi login " + pr.Name
		return nil
	}
	p.form = newKeyForm(p.th, p.titleOf(pr.Name), storedKeyCount(pr) > 0, p.app.opts.UTF8)
	p.resize()
	return nil
}

// openLogin opens the provider's sign-in page in the browser and says what
// to do next.
func (p *providersPage) openLogin() tea.Cmd {
	pr := p.accountsOf()
	if pr.LoginURL == "" {
		return nil
	}
	if err := p.app.be.OpenURL(pr.LoginURL); err != nil {
		p.err = err.Error()
		p.buildDetail()
		return nil
	}
	p.err = ""
	p.notice = "opened " + pr.LoginURL + "; sign in, then press r to check again"
	p.buildDetail()
	p.resize()
	return nil
}

// useWithoutKey records the user's choice to use a provider with no key,
// or to stop, and redraws the page from what was saved.
func (p *providersPage) useWithoutKey(on bool) tea.Cmd {
	if err := p.app.be.UseWithoutKey(p.provider, on); err != nil {
		p.err = err.Error()
		p.buildDetail()
		return nil
	}
	p.err = ""
	p.app.refresh()
	if on {
		// Say what using it without a key means and where to sign in for
		// the models that need an account, then check the models.
		pr := p.accountsOf()
		lines := []string{
			p.th.Text.Render(p.titleOf(p.provider) + " now runs without a key."), "",
			p.th.Dim.Render("Free models answer with no key, rate limited per address."),
		}
		footer, link := "esc close", ""
		if pr.LoginURL != "" {
			link = pr.LoginURL
			lines = append(lines, "",
				p.th.Dim.Render("Some models need you to sign in at:"),
				p.th.Accent.Render(pr.LoginURL),
				p.th.Dim.Render("Sign in there, then press r to check the models again."))
			footer = "o open sign-in page · esc close"
		}
		p.info = &infoDialog{title: "Use without a key", lines: lines, footer: footer, link: link}
		cmd := p.startRefresh()
		p.resize()
		return cmd
	}
	p.notice = "no longer used without a key"
	p.buildDetail()
	p.resize()
	return nil
}

// infoDialog is a short modal message after an action, with a link that can
// be opened from it.
type infoDialog struct {
	title  string
	lines  []string
	footer string
	link   string
}

func (p *providersPage) infoView() string {
	d := p.info
	b := shell.Box{Title: d.title, Body: d.lines, Footer: d.footer}
	room := max(p.l.BodyW-4, 20)
	w := shell.DialogWidth(b, room)
	return strings.Join(shell.Center(shell.Dialog(p.th, w, p.app.opts.UTF8, b), p.l.BodyW), "\n")
}

func (p *providersPage) answerInfo(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if k.Mod&tea.ModCtrl != 0 && k.Code == 'c' {
		return p, tea.Quit
	}
	switch {
	case isRune(k, 'o') || isRune(k, 'O'):
		if p.info != nil && p.info.link != "" {
			return p, p.openLogin()
		}
	case k.Code == tea.KeyEscape || isSubmit(k) || isRune(k, 'q'):
		p.info = nil
		p.buildDetail()
		p.resize()
	}
	return p, nil
}

// askRemove always asks before deleting: every key of the provider goes.
func (p *providersPage) askRemove() tea.Cmd {
	if p.provider == "" || storedKeyCount(p.accountsOf()) == 0 {
		p.err = "this provider has no key to remove"
		return nil
	}
	pr := p.accountsOf()
	p.remove = &removePrompt{provider: p.provider, accounts: storedKeyCount(pr), title: p.titleOf(p.provider)}
	p.resize()
	return nil
}

// accountsOf is the provider shown, for the removal prompt and the key form.
func (p *providersPage) accountsOf() Provider {
	pr, _ := p.providerOf(p.provider)
	return pr
}

func (p *providersPage) formView() string {
	f := p.form
	lines := []string{
		p.th.Text.Render(f.title), "",
		f.in.View().Content, "",
		p.th.Dim.Render("Stored in the macOS keychain, then checked for tool calls."),
	}
	if f.err != "" {
		lines = append(lines, "", p.th.Err.Render(f.err))
	}
	return p.dialog(shell.Box{Title: "Store a key", Body: lines, Footer: "enter save · esc cancel"})
}

// dialog draws one dialog centred in the page, as wide as its content needs.
func (p *providersPage) dialog(b shell.Box) string {
	room := max(p.l.BodyW-4, 20)
	w := shell.DialogWidth(b, room)
	return strings.Join(shell.Center(shell.Dialog(p.th, w, p.app.opts.UTF8, b), p.l.BodyW), "\n")
}

func (p *providersPage) removeView() string {
	r := p.remove
	word := "key"
	if r.accounts > 1 {
		word = fmt.Sprintf("%d keys", r.accounts)
	}
	lines := []string{
		p.th.Err.Render("Remove " + word + " for " + r.title + "?"), "",
		p.th.Dim.Render("The provider stays in the list; add a key again to use it."),
		p.th.Dim.Render("Its targets also leave the plan."), "",
	}
	return p.dialog(shell.Box{Title: "Remove keys", Body: lines, Footer: "y remove · n keep · esc cancel"})
}

func (p *providersPage) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case shell.Sized:
		p.l = p.l.WithBody(v.W, v.H)
		p.resize()
		return p, nil
	case tea.PasteMsg:
		p.form.Update(v)
		return p, nil
	case tea.KeyPressMsg:
		if v.Mod&tea.ModCtrl != 0 && v.Code == 'c' {
			return p, tea.Quit
		}
		if v.Code == tea.KeyEscape {
			p.form = nil
			p.resize()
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
				p.resize()
				return p, nil
			}
			account := ""
			if storedKeyCount(pr) > 0 {
				account = p.app.be.NextAccount(pr.Name)
			}
			if err := p.app.be.SaveKey(pr.Name, account, key); err != nil {
				p.form.err = err.Error()
				return p, nil
			}
			p.form = nil
			p.app.refresh()
			p.notice = "key stored; checking what it can serve"
			p.buildDetail()
			p.resize()
			return p, p.startRefresh()
		}
		p.form.Update(v)
		return p, nil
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
	p.stopRefresh()
	// One context for the sweep and for the page's reading of it: cancelling
	// it stops the backend asking anything more and ends the reader.
	ctx, cancel := context.WithCancel(context.Background())
	p.refCtx, p.cancel = ctx, cancel
	ch := p.app.be.Refresh(ctx, p.provider)
	if ch == nil {
		p.stopRefresh()
		if pr, ok := p.providerOf(p.provider); ok && storedKeyCount(pr) == 0 && pr.Kind != "local" {
			p.notice = "no key stored; add one to check its models"
		} else {
			p.notice = "this provider cannot be checked here"
		}
		p.buildDetail()
		return nil
	}
	p.notice = ""
	p.refreshing = true
	p.refCh = ch
	p.buildDetail()
	return waitModels(ctx, ch, p.provider)
}

// stopRefresh cancels the sweep the page is reading, so leaving the page or
// starting another sweep does not leave the old one spending requests that
// nobody reads.
func (p *providersPage) stopRefresh() {
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.refreshing = false
	p.refCh = nil
	p.refCtx = nil
}

func (p *providersPage) takeRefresh() <-chan []Model { return p.refCh }

// refreshCtx is the context of the sweep the page is reading. It ends when
// the page stops reading, so the app's reader returns instead of waiting
// for a stream nobody is producing.
func (p *providersPage) refreshCtx() context.Context {
	if p.refCtx != nil {
		return p.refCtx
	}
	return context.Background()
}

func (p *providersPage) endRefresh(provider string) {
	if provider != p.provider {
		return
	}
	p.stopRefresh()
	p.buildDetail()
}

// applyModels takes a streamed answer and redraws. Storing the list without
// rebuilding the page is what left the window on "Refreshing..." with the
// models already in hand.
func (p *providersPage) applyModels(v modelsMsg) {
	if v.provider != p.provider {
		return
	}
	p.models = p.app.be.Models(v.provider)
	if len(p.models) == 0 {
		p.models = v.models
	}
	p.buildDetail()
}

func (p *providersPage) answerRemove(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// The prompt promises "y remove · n keep · esc cancel", so those are
	// the keys it answers. Any other key leaves it open: a key pressed by
	// accident, such as j, must not dismiss a question this destructive.
	confirm := isRune(k, 'y') || isRune(k, 'Y')
	cancel := isRune(k, 'n') || isRune(k, 'N') || k.Code == tea.KeyEscape
	if !confirm && !cancel {
		return p, nil
	}
	pending := p.remove
	p.remove = nil
	if !confirm || pending == nil {
		p.resize()
		return p, nil
	}
	if err := p.app.be.RemoveKeys(pending.provider); err != nil {
		p.err = err.Error()
		p.resize()
		return p, nil
	}
	p.err = ""
	before := append([]string{}, p.app.planTargets...)
	kept := dropProviderTargets(before, pending.provider)
	removed := len(before) - len(kept)
	p.app.planTargets = kept
	p.notice = pending.provider + " keys removed"
	if removed > 0 {
		p.notice += fmt.Sprintf(" and %d plan target(s)", removed)
	}
	p.app.rebuild(TabPlan, TabHome)
	p.models = nil
	p.app.refresh()
	p.buildList()
	p.buildDetail()
	p.resize()
	return p, nil
}

// keyForm is the masked key field. The secret is never echoed back.
type keyForm struct {
	in      tui.Input
	th      tui.Theme
	title   string
	another bool
	err     string
}

func newKeyForm(th tui.Theme, provider string, another bool, utf8 bool) *keyForm {
	placeholder := "Paste the " + provider + " key"
	if another {
		placeholder = "Paste another " + provider + " key"
	}
	in := tui.NewInput(placeholder, true, th, utf8)
	in.SetPrompt("key ›")
	if !utf8 {
		in.SetPrompt("key >")
	}
	return &keyForm{in: in, th: th, title: provider, another: another}
}

func (f *keyForm) Value() string { return f.in.Value() }

func (f *keyForm) Update(msg tea.Msg) {
	nm, _ := f.in.Update(msg)
	f.in = nm.(tui.Input)
}

// removePrompt asks before a provider's keys go: y confirms, anything else
// cancels.
type removePrompt struct {
	provider string
	accounts int
	title    string
}

func (p *providersPage) View() tea.View { return tea.NewView(p.Body()) }
