package app

import (
	"context"
	"sort"
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

// State is the provider access state the backend attached to a model row.
type State int

const (
	StateReady State = iota
	StateNoKey
	StateOutOfQuota
	StateFree
)

// ClaudeModel is the backend sentinel for Claude Code's own subscription
// default. The provider-first picker does not offer it; it remains so older
// saved chains and the backend invariant keep their meaning.
const ClaudeModel = "claude"

// PickRow is one launch-model candidate, already merged from the catalogue
// and the live model feeds.
type PickRow struct {
	Name    string // what gets saved and sent as the model
	Label   string // provider/model, as stored
	Prov    string // provider name, "" for combos and special rows
	State   State
	Note    string   // dim annotation, such as a context size
	Used    int      // higher is more recently used; 0 means never
	Targets []string // combo expansion when this row is a combo; nil otherwise
}

// ProviderStub is one catalogue entry the provider browser can open.
type ProviderStub struct {
	Name    string
	Label   string // display name; empty means use Name
	Kind    string // free | plan | paid | local
	HasKey  bool
	Ready   bool   // a usable key/sign-in, keyless access, or a local server
	Keyless bool   // answers with no account and no key
	Detail  string // one short access, price or endpoint note
	Auth    string // sign-in flow used instead of a key, e.g. "chatgpt"
}

// PickBackend is what the three screens need. Package main implements it.
type PickBackend interface {
	// PickModels lists every launchable model: configured and ready first.
	PickModels() []PickRow
	// PickProviders lists catalogue names for the provider browser.
	PickProviders() []ProviderStub
	// SaveChain stores an ordered target list as the launch model; the head
	// is the model the session starts on. Empty clears back to Claude.
	SaveChain(targets []string) error
	// NextAccount is the name a second key for a provider is stored under,
	// so adding one never replaces the key already working.
	NextAccount(provider string) string
	// PollStates re-reads key and quota state without a full reload.
	PollStates() map[string]State
}

type pickMode int

const (
	pickProviders pickMode = iota
	pickModels
)

type pickScreen struct {
	opts tui.Options
	th   tui.Theme
	app  *App
	w, h int

	in        tui.Input
	list      tui.List
	mtop      int
	rows      []PickRow
	stubs     []ProviderStub
	mode      pickMode
	provider  string
	notice    string
	loading   map[string]bool // providers whose live model list is in flight
	fetchable map[string]bool // providers whose live list the backend can fetch
	fallback  bool            // choosing a chain fallback: provider first, then model
	exclude   map[string]bool // targets already in the chain
	vim       vimNav
}

type pickLoadedMsg struct{ rows []PickRow }
type statesMsg map[string]State

// providerKeyMsg asks the root to open the key form for one provider. The
// picker mode, query and fallback context ride along so cancel returns
// exactly where the user was.
type providerKeyMsg struct {
	stub     ProviderStub
	mode     pickMode
	query    string
	fallback bool
	addKey   bool // a second key for a provider that already has one
}

// pickFallbackMsg carries the model chosen for the chain waiting behind the
// browser.
type pickFallbackMsg struct{ name string }

// fallbackBackMsg returns from the fallback browser to its chain.
type fallbackBackMsg struct{}

func newPickScreen(a *App) *pickScreen {
	s := &pickScreen{opts: a.opts, th: a.theme, app: a}
	s.in = s.newInput("")
	s.list = tui.NewList(s.th, a.opts.UTF8)
	f := a.frame(s)
	s.w, s.h = f.bodyW, f.bodyH
	s.size()
	s.reload()
	return s
}

func (s *pickScreen) newInput(value string) tui.Input {
	in := tui.NewInput("", false, s.th, s.opts.UTF8)
	in.SetPrompt("/")
	in.SetValue(value)
	return in
}

func (s *pickScreen) title() string {
	if s.fallback {
		return "Add fallback"
	}
	if s.mode == pickModels {
		return "Models"
	}
	return "Providers"
}

func (s *pickScreen) crumbs() []string {
	crumbs := []string{"Providers"}
	if s.fallback {
		crumbs = []string{"Chain", "Add fallback"}
	}
	if s.mode == pickModels {
		crumbs = append(crumbs, s.providerLabel())
	}
	return crumbs
}

func (s *pickScreen) searchVisible() bool {
	return s.vim.searching || strings.TrimSpace(s.in.Value()) != ""
}

func (s *pickScreen) headerRows() int {
	rows := 0
	if s.searchVisible() {
		rows++
	}
	if s.notice != "" {
		rows++
	}
	if rows > 0 {
		rows++ // one blank row before the list
	}
	return rows
}

func (s *pickScreen) size() {
	head := s.headerRows()
	s.mtop = head
	s.in = fit(s.in, s.w-6, 1).(tui.Input)
	s.list = fit(s.list, s.w, max(s.h-head, 1)).(tui.List)
}

func (s *pickScreen) reload() {
	s.rows = append([]PickRow{}, s.app.pickRows...)
	s.stubs = append([]ProviderStub{}, s.app.pickStubs...)
	sort.SliceStable(s.rows, func(i, j int) bool { return s.rows[i].Used > s.rows[j].Used })
	s.rebuild()
}

func (s *pickScreen) rebuild() {
	if s.mode == pickModels {
		s.list.SetRows(s.modelRows(strings.TrimSpace(s.in.Value())))
		return
	}
	s.list.SetRows(s.providerRows(strings.TrimSpace(s.in.Value())))
}

func (s *pickScreen) modelRows(q string) []tui.ListRow {
	var items []tui.ListRow
	seen := map[string]bool{}
	known, matched := 0, 0
	for _, r := range s.rows {
		if r.Prov != s.provider || seen[r.Name] {
			continue
		}
		seen[r.Name] = true
		known++
		if s.exclude[r.Name] {
			continue // already a target in the chain being edited
		}
		if q != "" && tui.RankMatch(q, r.Label+" "+r.Name) <= 0 {
			continue
		}
		matched++
		label := r.Label
		if strings.HasPrefix(label, s.provider+"/") {
			label = strings.TrimPrefix(label, s.provider+"/")
		}
		items = append(items, tui.ListRow{
			Kind: tui.RowItem, Label: label, Value: "m:" + r.Name,
		})
	}
	head := "MODELS · " + itoa(matched)
	if s.loading[s.provider] {
		ellipsis := "..."
		if s.opts.UTF8 {
			ellipsis = "…"
		}
		head = "MODELS · fetching" + ellipsis
	}
	rows := []tui.ListRow{{Kind: tui.RowHead, Label: head}}
	switch {
	case matched > 0:
		rows = append(rows, items...)
	case known > 0:
		rows = append(rows, tui.ListRow{Kind: tui.RowDim, Label: "No match"})
	case s.loading[s.provider] || s.app.detectCh != nil:
		// the head already says a fetch is running
	case s.fetchable[s.provider]:
		// Nothing is known for this provider and nothing is in flight: a
		// failed fetch is the usual reason, so offer it as a row to choose.
		rows = append(rows, tui.ListRow{
			Kind: tui.RowItem, Label: "Fetch this provider's models", Value: "r:" + s.provider,
		})
	default:
		rows = append(rows, tui.ListRow{Kind: tui.RowDim, Label: "No models found"})
	}
	if s.takesKey() {
		rows = append(rows, tui.ListRow{
			Kind: tui.RowItem, Label: "+ Add another key", Value: "k:" + s.provider,
		})
	}
	return rows
}

// takesKey reports whether this provider's access is a key the user can add
// a second of. Sign-in providers and local servers have nothing to add.
func (s *pickScreen) takesKey() bool {
	for _, p := range s.stubs {
		if p.Name == s.provider {
			return !p.Keyless && p.Auth == "" && providerKind(p) != "local"
		}
	}
	return false
}

// fetch asks the backend for one provider's live models and marks it in
// flight. A nil command means the backend cannot fetch that provider.
func (s *pickScreen) fetch(name string) tea.Cmd {
	be, ok := s.app.be.(DiscoveryBackend)
	if !ok {
		return nil
	}
	ch := be.DetectProvider(context.Background(), name)
	if ch == nil {
		return nil
	}
	if s.loading == nil {
		s.loading = map[string]bool{}
	}
	if s.fetchable == nil {
		s.fetchable = map[string]bool{}
	}
	s.loading[name], s.fetchable[name] = true, true
	return waitProviderModels(ch, name)
}

// providerRows groups the browser by what the user can do next: ready first,
// then free offers, coding plans, paid APIs and local servers. Search keeps
// the same grouping but removes non-matching rows.
func (s *pickScreen) providerRows(q string) []tui.ListRow {
	type group struct {
		title string
		kind  string
	}
	groups := []group{
		{"READY", ""},
		{"FREE", "free"},
		{"PLANS", "plan"},
		{"PAID", "paid"},
		{"LOCAL", "local"},
	}
	var rows []tui.ListRow
	chains := s.chainRows(q)
	for gi, g := range groups {
		if gi == 1 && len(chains) > 0 {
			if len(rows) > 0 {
				rows = append(rows, tui.ListRow{Kind: tui.RowDim})
			}
			rows = append(rows, chains...)
		}
		var items []ProviderStub
		for _, p := range s.stubs {
			ready := providerReady(p)
			if g.title == "READY" {
				if !ready || providerKind(p) == "local" {
					continue
				}
			} else if g.kind == "local" {
				if providerKind(p) != "local" {
					continue
				}
			} else if ready || providerKind(p) != g.kind {
				continue
			}
			if q != "" && tui.RankMatch(q, providerLabel(p)+" "+p.Name+" "+providerKind(p)+" "+p.Detail) <= 0 {
				continue
			}
			items = append(items, p)
		}
		if len(items) == 0 {
			continue
		}
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].Keyless != items[j].Keyless {
				return !items[i].Keyless // keyed accounts come before keyless firehoses
			}
			return strings.ToLower(providerLabel(items[i])) < strings.ToLower(providerLabel(items[j]))
		})
		if len(rows) > 0 {
			rows = append(rows, tui.ListRow{Kind: tui.RowDim})
		}
		rows = append(rows, tui.ListRow{Kind: tui.RowHead, Label: g.title})
		for _, p := range items {
			rows = append(rows, tui.ListRow{
				Kind: tui.RowItem, Label: providerLabel(p), Value: "p:" + p.Name,
			})
		}
	}
	if len(rows) == 0 {
		rows = append(rows, tui.ListRow{Kind: tui.RowDim, Label: "No providers found"})
	}
	return rows
}

func (s *pickScreen) chainRows(q string) []tui.ListRow {
	var items []PickRow
	for _, r := range s.rows {
		if len(r.Targets) == 0 || chainUsesClaude(r.Targets) {
			continue
		}
		if q != "" && tui.RankMatch(q, r.Label+" "+r.Name) <= 0 {
			continue
		}
		items = append(items, r)
	}
	if len(items) == 0 {
		return nil
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Used != items[j].Used {
			return items[i].Used > items[j].Used
		}
		return items[i].Name < items[j].Name
	})
	rows := []tui.ListRow{{Kind: tui.RowHead, Label: "SAVED CHAINS"}}
	for _, r := range items {
		rows = append(rows, tui.ListRow{
			Kind: tui.RowItem, Label: r.Label, Value: "m:" + r.Name,
		})
	}
	return rows
}

func chainUsesClaude(targets []string) bool {
	for _, target := range targets {
		if target == ClaudeModel || strings.HasPrefix(target, "claude/") {
			return true
		}
	}
	return false
}

func providerLabel(p ProviderStub) string {
	if p.Label != "" {
		return p.Label
	}
	return p.Name
}

// providerDisplay is the display name for a provider row, falling back to the
// provider name when no browser stub carries one.
func (a *App) providerDisplay(name string) string {
	for _, p := range a.pickStubs {
		if p.Name == name {
			return providerLabel(p)
		}
	}
	return name
}

func (s *pickScreen) providerLabel() string {
	for _, p := range s.stubs {
		if p.Name == s.provider {
			return providerLabel(p)
		}
	}
	return s.provider
}

func providerKind(p ProviderStub) string {
	if p.Kind != "" {
		return p.Kind
	}
	return "paid"
}

func providerReady(p ProviderStub) bool {
	return p.Ready || p.HasKey || p.Keyless
}

func (s *pickScreen) Init() tea.Cmd { return s.in.Init() }

func (s *pickScreen) View() tea.View {
	var lines []string
	if s.searchVisible() {
		if s.vim.searching {
			lines = append(lines, s.in.View().Content)
		} else {
			lines = append(lines, s.th.Dim.Render("/ "+s.in.Value()))
		}
	}
	if s.notice != "" {
		lines = append(lines, s.th.Err.Render(s.notice))
	}
	if len(lines) > 0 {
		lines = append(lines, "")
	}
	lines = append(lines, s.list.View().Content)
	return tea.NewView(strings.Join(lines, "\n"))
}

func (s *pickScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		s.w, s.h = v.Width, v.Height
		s.size()
		s.rebuild()
		return s, nil
	case pickLoadedMsg:
		s.rows = v.rows
		s.rebuild()
		return s, nil
	case statesMsg:
		for i := range s.rows {
			if st, ok := v[s.rows[i].Prov]; ok {
				s.rows[i].State = st
			}
		}
		s.rebuild()
		return s, nil
	case tui.Chosen:
		return s.choose(v.Value)
	case tea.KeyPressMsg:
		if s.vim.searching {
			cmd := s.vim.searchKey(v, &s.in, &s.list, func() {
				s.notice = ""
				s.rebuild()
				s.list.Reset()
			})
			return s, cmd
		}
		cmd, action := s.vim.normalKey(v, &s.list)
		switch action {
		case vimSearch:
			s.vim.startSearch()
			s.size()
			s.rebuild()
			return s, nil
		case vimEscape:
			return s.escape()
		case vimBack:
			return s.back()
		case vimQuit:
			return s, tea.Quit
		}
		if cmd != nil {
			return s, cmd
		}
		return s, nil
	}
	if v, ok := msg.(tea.MouseClickMsg); ok {
		mo := tea.Mouse(v)
		mo.Y -= s.mtop // the rows above the list are not list rows
		if mo.Y < 0 {
			return s, nil
		}
		msg = tea.MouseClickMsg(mo)
	}
	nm, cmd := s.list.Update(msg)
	s.list = nm.(tui.List)
	return s, cmd
}

func (s *pickScreen) escape() (tea.Model, tea.Cmd) {
	if strings.TrimSpace(s.in.Value()) != "" {
		s.in.SetValue("")
		s.notice = ""
		s.vim.searching = false
		s.size()
		s.list.Reset()
		s.rebuild()
		return s, nil
	}
	return s.back()
}

func (s *pickScreen) back() (tea.Model, tea.Cmd) {
	if s.mode == pickModels {
		return s.backToProviders(), nil
	}
	if s.fallback {
		return s, func() tea.Msg { return fallbackBackMsg{} }
	}
	return s, tea.Quit
}

// selectSaved puts the cursor on the provider of the saved launch model, so
// reopening setup lands where the user left off.
func (s *pickScreen) selectSaved() {
	if prov := providerOf(s.app.snap.LaunchModel); prov != "" {
		s.list.Select("p:" + prov)
	}
}

func (s *pickScreen) choose(value string) (tea.Model, tea.Cmd) {
	if strings.HasPrefix(value, "p:") {
		return s.openProvider(strings.TrimPrefix(value, "p:"))
	}
	if strings.HasPrefix(value, "r:") {
		cmd := s.fetch(strings.TrimPrefix(value, "r:"))
		s.rebuild() // the head switches to "fetching…" while the call runs
		return s, cmd
	}
	if strings.HasPrefix(value, "k:") {
		name := strings.TrimPrefix(value, "k:")
		stub := ProviderStub{Name: name}
		for _, p := range s.stubs {
			if p.Name == name {
				stub = p
				break
			}
		}
		mode, query, fallback := s.mode, s.in.Value(), s.fallback
		return s, func() tea.Msg {
			return providerKeyMsg{stub: stub, mode: mode, query: query, fallback: fallback, addKey: true}
		}
	}
	name := strings.TrimPrefix(value, "m:")
	if s.fallback {
		return s, func() tea.Msg { return pickFallbackMsg{name: name} }
	}
	mode, provider, query := s.mode, s.provider, s.in.Value()
	return s, func() tea.Msg {
		return pickChainMsg{primary: name, mode: mode, provider: provider, query: query}
	}
}

// openProvider either jumps straight to the provider's models (when it is
// usable) or opens the key form. Choosing a provider is therefore never a
// dead end, unlike the old catalogue row.
func (s *pickScreen) openProvider(name string) (tea.Model, tea.Cmd) {
	var stub ProviderStub
	for _, p := range s.stubs {
		if p.Name == name {
			stub = p
			break
		}
	}
	if stub.Name == "" {
		stub = ProviderStub{Name: name, Kind: "paid"}
	}
	if !providerReady(stub) && stub.Auth != "" {
		s.notice = "sign in: tsunagi login " + stub.Name
		s.size()
		s.rebuild()
		return s, nil
	}
	if providerReady(stub) {
		return s, s.showProvider(stub.Name)
	}
	return s, func() tea.Msg {
		return providerKeyMsg{stub: stub, mode: s.mode, query: s.in.Value(), fallback: s.fallback}
	}
}

// showProvider opens one provider's models and starts a live fetch for it, so
// the list holds what that provider serves now, key included, not just what
// the catalogue remembers.
func (s *pickScreen) showProvider(name string) tea.Cmd {
	s.notice = ""
	s.provider = name
	s.mode = pickModels
	s.vim = vimNav{}
	s.in = s.newInput("")
	s.size()
	s.list.Reset()
	cmd := s.fetch(name)
	s.rebuild()
	return cmd
}

func (s *pickScreen) backToProviders() tea.Model {
	s.notice = ""
	s.provider = ""
	s.mode = pickProviders
	s.vim = vimNav{}
	s.in = s.newInput("")
	s.size()
	s.list.Reset()
	s.rebuild()
	return s
}

func (s *pickScreen) restore(mode pickMode, provider, query string) {
	s.mode = mode
	s.provider = provider
	s.vim = vimNav{}
	s.in = s.newInput(query)
	s.size()
	s.list.Reset()
	s.rebuild()
}
