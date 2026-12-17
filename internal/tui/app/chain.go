package app

import (
	"slices"
	"sort"
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

// pickChainMsg carries the primary the picker chose into the chain screen.
type pickChainMsg struct {
	primary  string
	mode     pickMode
	provider string
	query    string
}

// chainSavedMsg reports the chain was written; the caller launches.
type chainSavedMsg struct{ targets []string }

// chainBackMsg returns to the picker without saving.
type chainBackMsg struct{}

// maxChain is how many targets one launch model may have: the primary plus
// two fallbacks.
const maxChain = 3

// chainScreen orders the targets one model name fans out to. Index 0 is the
// model the session starts on; the rest are tried in order when it fails or
// runs out of quota.
type chainScreen struct {
	opts tui.Options
	th   tui.Theme
	app  *App
	w, h int

	in          tui.Input
	list        tui.List
	targets     []string
	adding      bool
	err         error
	sourceCombo string
	sourceChain []string
	vim         vimNav
}

func newChainScreen(a *App, primary string) *chainScreen {
	targets := []string{primary}
	s := &chainScreen{opts: a.opts, th: a.theme, app: a, targets: targets}
	// A combo row is edited as the chain it already names. This avoids the
	// self-nesting that used to corrupt configs (free/auto inside free/auto),
	// while saving an untouched combo still points at the combo itself.
	for _, row := range a.pickRows {
		if row.Name == primary && len(row.Targets) > 0 {
			s.targets = append([]string{}, row.Targets...)
			s.sourceCombo = primary
			s.sourceChain = append([]string{}, row.Targets...)
			break
		}
	}
	s.in = tui.NewInput("", false, s.th, a.opts.UTF8)
	s.in.SetPrompt("/")
	s.list = tui.NewList(s.th, a.opts.UTF8)
	f := a.frame(s)
	s.w, s.h = f.bodyW, f.bodyH
	s.size()
	s.rebuild()
	return s
}

func (s *chainScreen) title() string { return "Chain" }

func (s *chainScreen) size() {
	rows := 0
	if s.adding {
		rows += 2 // search row and blank
	}
	if s.err != nil {
		rows += 2 // error row and blank
	}
	s.in = fit(s.in, s.w-6, 1).(tui.Input)
	s.list = fit(s.list, s.w, max(s.h-rows, 1)).(tui.List)
}

func (s *chainScreen) rebuild() {
	var rows []tui.ListRow
	if s.adding {
		s.list.SetRows(s.addRows(strings.TrimSpace(s.in.Value())))
		return
	}
	for i, t := range s.targets {
		role := "primary"
		if i > 0 {
			role = "fallback"
		}
		rows = append(rows, tui.ListRow{
			Kind: tui.RowItem, Label: itoa(i+1) + "  " + displayTarget(t), Value: "t:" + t,
			Note: role, NoteCol: true,
		})
	}
	if len(s.targets) < maxChain {
		rows = append(rows, tui.ListRow{Kind: tui.RowItem, Label: "+ Add fallback", Value: "add"})
	}
	start := "→ Start session"
	if !s.opts.UTF8 {
		start = "-> Start session"
	}
	rows = append(rows, tui.ListRow{Kind: tui.RowItem, Label: start, Value: "start"})
	s.list.SetRows(rows)
}

// addRows lists fallback candidates grouped by provider, so the other
// providers are visible instead of hiding under the primary's model list.
// The primary's own provider is the last group, where it stays reachable but
// never fills the first screen.
func (s *chainScreen) addRows(q string) []tui.ListRow {
	primary := providerOf(s.targets[0])
	byProv := map[string][]PickRow{}
	best := map[string]int{}
	for _, r := range s.app.pickRows {
		if r.Name == ClaudeModel || r.Prov == "" || len(r.Targets) > 0 {
			continue // no generic Claude, no combos nesting inside a chain
		}
		if s.inChain(r.Name) {
			continue // already a target
		}
		if q != "" && tui.RankMatch(q, r.Label+" "+r.Name) <= 0 {
			continue
		}
		byProv[r.Prov] = append(byProv[r.Prov], r)
		best[r.Prov] = max(best[r.Prov], r.Used)
	}
	provs := make([]string, 0, len(byProv))
	for p := range byProv {
		provs = append(provs, p)
	}
	sort.SliceStable(provs, func(i, j int) bool {
		if (provs[i] == primary) != (provs[j] == primary) {
			return provs[j] == primary
		}
		if best[provs[i]] != best[provs[j]] {
			return best[provs[i]] > best[provs[j]]
		}
		return strings.ToLower(s.app.providerDisplay(provs[i])) < strings.ToLower(s.app.providerDisplay(provs[j]))
	})
	var rows []tui.ListRow
	for _, p := range provs {
		items := byProv[p]
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].Used != items[j].Used {
				return items[i].Used > items[j].Used
			}
			return items[i].Name < items[j].Name
		})
		if len(rows) > 0 {
			rows = append(rows, tui.ListRow{Kind: tui.RowDim})
		}
		rows = append(rows, tui.ListRow{Kind: tui.RowHead, Label: strings.ToUpper(s.app.providerDisplay(p))})
		for _, r := range items {
			rows = append(rows, tui.ListRow{
				Kind: tui.RowItem, Label: strings.TrimPrefix(r.Label, p+"/"), Value: "f:" + r.Name,
				Note: r.Note, NoteCol: true,
			})
		}
	}
	if len(rows) == 0 {
		rows = append(rows, tui.ListRow{Kind: tui.RowDim, Label: "No match"})
	}
	return rows
}

// providerOf is the provider part of a provider/model target.
func providerOf(target string) string {
	if i := strings.Index(target, "/"); i > 0 {
		return target[:i]
	}
	return ""
}

func (s *chainScreen) inChain(name string) bool {
	for _, t := range s.targets {
		if t == name {
			return true
		}
	}
	return false
}

func (s *chainScreen) Init() tea.Cmd { return s.in.Init() }

func (s *chainScreen) listTop() int {
	top := 0
	if s.adding {
		top += 2 // search row and blank
	}
	if s.err != nil {
		top += 2 // error row and blank
	}
	return top
}

func (s *chainScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		s.w, s.h = v.Width, v.Height
		s.size()
		s.rebuild()
		return s, nil
	case tui.Chosen:
		return s.choose(v.Value)
	case chainErrMsg:
		s.err = v.err
		s.size()
		s.rebuild()
		return s, nil
	case tea.KeyPressMsg:
		return s.key(v)
	case tui.Quit, tui.Skipped, tui.Cancelled:
		if s.adding {
			return s.cancelAdding(), nil
		}
		return s, func() tea.Msg { return chainBackMsg{} }
	}
	if v, ok := msg.(tea.MouseClickMsg); ok {
		mo := tea.Mouse(v)
		mo.Y -= s.listTop()
		if mo.Y < 0 {
			return s, nil
		}
		msg = tea.MouseClickMsg(mo)
	}
	nm, cmd := s.list.Update(msg)
	s.list = nm.(tui.List)
	return s, cmd
}

func (s *chainScreen) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if ctrlRune(k, 'c') {
		return s, tea.Quit
	}
	if s.adding {
		if s.vim.searching {
			cmd := s.vim.searchKey(k, &s.in, &s.list, func() {
				s.rebuild()
				s.list.Reset()
			})
			return s, cmd
		}
		cmd, action := s.vim.normalKey(k, &s.list)
		switch action {
		case vimSearch:
			s.vim.startSearch()
			return s, nil
		case vimBack, vimEscape, vimQuit:
			return s.cancelAdding(), nil
		}
		if cmd != nil {
			return s, cmd
		}
		if keyRune(k, 'a') {
			s.vim.startSearch()
		}
		return s, nil
	}

	cmd, action := s.vim.normalKey(k, &s.list)
	switch action {
	case vimSearch:
		return s.startAdding(), nil
	case vimBack, vimEscape:
		return s, func() tea.Msg { return chainBackMsg{} }
	case vimQuit:
		return s, tea.Quit
	}
	if cmd != nil {
		return s, cmd
	}
	switch {
	case keyRune(k, 'a'):
		return s.startAdding(), nil
	case keyRune(k, 'd') || keyRune(k, 'x'):
		return s.removeSelected(), nil
	case keyRune(k, 'K') || keyRune(k, '['):
		return s.moveSelected(-1), nil
	case keyRune(k, 'J') || keyRune(k, ']'):
		return s.moveSelected(1), nil
	}
	return s, nil
}

func (s *chainScreen) startAdding() tea.Model {
	if len(s.targets) >= maxChain {
		return s
	}
	s.adding = true
	s.err = nil
	s.in.SetValue("")
	s.vim = vimNav{searching: true}
	s.size()
	s.rebuild()
	return s
}

func (s *chainScreen) cancelAdding() tea.Model {
	s.adding = false
	s.err = nil
	s.in.SetValue("")
	s.vim = vimNav{}
	s.size()
	s.rebuild()
	return s
}

func (s *chainScreen) removeSelected() tea.Model {
	r, ok := s.list.Selected()
	if !ok || !strings.HasPrefix(r.Value, "t:") {
		return s
	}
	name := strings.TrimPrefix(r.Value, "t:")
	for i, t := range s.targets {
		if t == name {
			if i == 0 {
				return s // the primary is the chain; choose another model instead
			}
			s.targets = append(s.targets[:i], s.targets[i+1:]...)
			break
		}
	}
	s.rebuild()
	return s
}

func (s *chainScreen) moveSelected(delta int) tea.Model {
	r, ok := s.list.Selected()
	if !ok || !strings.HasPrefix(r.Value, "t:") {
		return s
	}
	name := strings.TrimPrefix(r.Value, "t:")
	for i, target := range s.targets {
		if target != name {
			continue
		}
		j := i + delta
		if j < 0 || j >= len(s.targets) {
			return s
		}
		s.targets[i], s.targets[j] = s.targets[j], s.targets[i]
		break
	}
	s.rebuild()
	return s
}

func displayTarget(target string) string {
	if target == ClaudeModel {
		return "Claude (your subscription)"
	}
	return target
}

func (s *chainScreen) choose(value string) (tea.Model, tea.Cmd) {
	switch {
	case value == "add":
		return s.startAdding(), nil
	case value == "start":
		return s.save()
	case strings.HasPrefix(value, "f:"):
		return s.addTarget(strings.TrimPrefix(value, "f:")), nil
	case strings.HasPrefix(value, "t:"):
		// Enter on an existing row saves the chain and starts.
		return s.save()
	}
	return s, nil
}

func (s *chainScreen) addTarget(name string) tea.Model {
	for _, t := range s.targets {
		if t == name {
			return s
		}
	}
	if len(s.targets) >= maxChain {
		return s
	}
	s.targets = append(s.targets, name)
	s.adding = false
	s.vim = vimNav{}
	s.in.SetValue("")
	s.size()
	s.rebuild()
	return s
}

func (s *chainScreen) save() (tea.Model, tea.Cmd) {
	s.err = nil
	targets := s.targets
	if s.sourceCombo != "" && slices.Equal(s.targets, s.sourceChain) {
		targets = []string{s.sourceCombo}
	}
	if be, ok := s.app.be.(PickBackend); ok {
		if err := be.SaveChain(targets); err != nil {
			return s, func() tea.Msg { return chainErrMsg{err: err} }
		}
	}
	saved := append([]string{}, s.targets...)
	return s, func() tea.Msg { return chainSavedMsg{targets: saved} }
}

type chainErrMsg struct{ err error }

func (s *chainScreen) View() tea.View {
	var lines []string
	if s.adding {
		search := s.th.Dim.Render("/ " + s.in.Value())
		if s.vim.searching {
			search = s.in.View().Content
		}
		lines = append(lines, search, "")
	}
	if s.err != nil {
		lines = append(lines, s.th.Err.Render(s.err.Error()), "")
	}
	lines = append(lines, s.list.View().Content)
	return tea.NewView(strings.Join(lines, "\n"))
}
