package app

import (
	"sort"
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

// State is what a model row's pill reports, so colour carries meaning.
type State int

const (
	StateReady State = iota
	StateNoKey
	StateOutOfQuota
	StateFree
)

// PickRow is one launch-model candidate, already merged from the catalogue
// and the live model feeds.
type PickRow struct {
	Name  string // what gets saved and sent as the model
	Label string // provider · model, as shown
	Prov  string // provider name, "" for the Claude default
	State State
	Note  string // dim annotation, e.g. "subscription" or a context size
	Used  int    // higher is more recently used; 0 means never
}

// ProviderStub is one catalogue entry offered by Add a provider.
type ProviderStub struct {
	Name   string
	Kind   string // free | plan | paid | local
	HasKey bool
}

// PickBackend is what the three screens need. Package main implements it.
type PickBackend interface {
	// PickModels lists every launchable model: configured and ready first.
	PickModels() []PickRow
	// PickProviders lists catalogue names for the Add a provider section.
	PickProviders() []ProviderStub
	// SaveChain stores an ordered target list as the launch model; the head
	// is the model the session starts on. Empty clears back to Claude.
	SaveChain(targets []string) error
	// PollStates re-reads key and quota state without a full reload.
	PollStates() map[string]State
}

type pickScreen struct {
	opts tui.Options
	th   tui.Theme
	app  *App
	w, h int

	in    tui.Input
	list  tui.List
	mtop  int
	rows  []PickRow
	stubs []ProviderStub
}

type pickLoadedMsg struct{ rows []PickRow }
type statesMsg map[string]State

func newPickScreen(a *App) *pickScreen {
	s := &pickScreen{opts: a.opts, th: a.theme, app: a}
	ph := "Search models..."
	if a.opts.UTF8 {
		ph = "Search models…"
	}
	s.in = tui.NewInput(ph, false, s.th, a.opts.UTF8)
	s.list = tui.NewList(s.th, a.opts.UTF8)
	f := a.frame(s)
	s.w, s.h = f.bodyW, f.bodyH
	s.size()
	s.reload()
	return s
}

func (s *pickScreen) setSnap(Snapshot)          {}
func (s *pickScreen) setLocals(map[string]bool) {}
func (s *pickScreen) title() string             { return "Models" }
func (s *pickScreen) legend() []string {
	return []string{"↑↓|move", "↵|choose", "tab|providers", "/|search", "q|quit"}
}

func (s *pickScreen) size() {
	s.in = fit(s.in, s.w-6, 1).(tui.Input)
	s.list = fit(s.list, s.w, max(s.h-3, 1)).(tui.List)
}

func (s *pickScreen) reload() {
	if be, ok := s.app.be.(PickBackend); ok {
		s.rows = be.PickModels()
		s.stubs = be.PickProviders()
	}
	sort.SliceStable(s.rows, func(i, j int) bool { return s.rows[i].Used > s.rows[j].Used })
	s.rebuild()
}

func (s *pickScreen) rebuild() {
	q := strings.TrimSpace(s.in.Value())
	var rows []tui.ListRow
	rows = append(rows, tui.ListRow{Kind: tui.RowHead, Label: "YOUR MODELS"})
	seen := map[string]bool{}
	for _, r := range s.rows {
		if seen[r.Name] {
			continue
		}
		if q != "" && tui.RankMatch(q, r.Label+" "+r.Name) <= 0 {
			continue
		}
		seen[r.Name] = true
		rows = append(rows, tui.ListRow{
			Kind: tui.RowItem, Label: r.Label, Value: "m:" + r.Name,
			Note: r.Note, NoteCol: true, Badges: []string{stateBadge(r.State)},
		})
	}
	if len(rows) == 0 && q != "" {
		rows = append(rows, tui.ListRow{Kind: tui.RowDim, Label: "No match"})
	}
	rows = append(rows, tui.ListRow{Kind: tui.RowDim})
	rows = append(rows, tui.ListRow{Kind: tui.RowHead, Label: "ADD A PROVIDER"})
	for _, p := range s.stubs {
		if q != "" && tui.RankMatch(q, p.Name) <= 0 {
			continue
		}
		rows = append(rows, tui.ListRow{
			Kind: tui.RowItem, Label: p.Name, Value: "p:" + p.Name, Note: p.Kind, NoteCol: true,
		})
	}
	s.list.SetRows(rows)
}

func stateBadge(st State) string {
	switch st {
	case StateReady:
		return "ready"
	case StateNoKey:
		return "no key"
	case StateOutOfQuota:
		return "out of quota"
	default:
		return "free"
	}
}

func (s *pickScreen) Init() tea.Cmd { return s.in.Init() }

func (s *pickScreen) View() tea.View {
	lines := []string{s.in.View().Content}
	lines = append(lines, "")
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
			if st, ok := v[s.rows[i].Name]; ok {
				s.rows[i].State = st
			}
		}
		s.rebuild()
		return s, nil
	case tui.Chosen:
		return s.choose(v.Value)
	}
	nm, cmd := s.in.Update(msg)
	s.in = nm.(tui.Input)
	nm, cmd2 := s.list.Update(msg)
	s.list = nm.(tui.List)
	if cmd2 != nil {
		return s, cmd2
	}
	s.rebuild()
	return s, cmd
}

func (s *pickScreen) choose(value string) (tea.Model, tea.Cmd) {
	name := strings.TrimPrefix(value, "m:")
	if strings.HasPrefix(value, "p:") {
		name = strings.TrimPrefix(value, "p:")
		if be, ok := s.app.be.(interface{ AddProviderStub(string) error }); ok {
			_ = be.AddProviderStub(name)
		}
		s.reload()
		return s, nil
	}
	return s, func() tea.Msg { return pickChainMsg{primary: name} }
}
