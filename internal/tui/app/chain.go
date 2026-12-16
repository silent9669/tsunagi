package app

import (
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

// pickChainMsg carries the primary the picker chose into the chain screen.
type pickChainMsg struct{ primary string }

// chainSavedMsg reports the chain was written; the caller launches.
type chainSavedMsg struct{ targets []string }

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

	in      tui.Input
	list    tui.List
	targets []string
	adding  bool
}

func newChainScreen(a *App, primary string) *chainScreen {
	s := &chainScreen{opts: a.opts, th: a.theme, app: a, targets: []string{primary}}
	ph := "Search a fallback model..."
	if a.opts.UTF8 {
		ph = "Search a fallback model…"
	}
	s.in = tui.NewInput(ph, false, s.th, a.opts.UTF8)
	s.list = tui.NewList(s.th, a.opts.UTF8)
	f := a.frame(s)
	s.w, s.h = f.bodyW, f.bodyH
	s.size()
	s.rebuild()
	return s
}

func (s *chainScreen) setSnap(Snapshot)          {}
func (s *chainScreen) setLocals(map[string]bool) {}
func (s *chainScreen) title() string             { return "Chain" }

func (s *chainScreen) legend() []string {
	if s.adding {
		return []string{"↑↓|move", "↵|add", "esc|cancel"}
	}
	return []string{"a|add fallback", "d|remove", "↵|save and start", "esc|back"}
}

func (s *chainScreen) size() {
	rows := 1
	if s.adding {
		rows = 3
	}
	s.in = fit(s.in, s.w-6, 1).(tui.Input)
	s.list = fit(s.list, s.w, max(s.h-rows, 1)).(tui.List)
}

func (s *chainScreen) rebuild() {
	var rows []tui.ListRow
	if s.adding {
		q := strings.TrimSpace(s.in.Value())
		for _, r := range s.app.pickRows {
			if q != "" && tui.RankMatch(q, r.Label+" "+r.Name) <= 0 {
				continue
			}
			if s.inChain(r.Name) {
				continue // already a target
			}
			rows = append(rows, tui.ListRow{
				Kind: tui.RowItem, Label: r.Label, Value: "f:" + r.Name,
				Note: stateBadge(r.State), NoteCol: true,
			})
		}
		if len(rows) == 0 {
			rows = append(rows, tui.ListRow{Kind: tui.RowDim, Label: "No match"})
		}
		s.list.SetRows(rows)
		return
	}
	for i, t := range s.targets {
		role := "primary"
		if i > 0 {
			role = "fallback " + itoa(i+1)
		}
		rows = append(rows, tui.ListRow{
			Kind: tui.RowItem, Label: itoa(i+1) + "  " + t, Value: "t:" + t,
			Note: role, NoteCol: true,
		})
	}
	if len(s.targets) < maxChain {
		rows = append(rows, tui.ListRow{Kind: tui.RowItem, Label: "+ add a target", Value: "add"})
	}
	s.list.SetRows(rows)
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

func (s *chainScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		s.w, s.h = v.Width, v.Height
		s.size()
		s.rebuild()
		return s, nil
	case tui.Chosen:
		return s.choose(v.Value)
	case tui.Quit, tui.Skipped:
		if s.adding {
			s.adding = false
			s.size()
			s.rebuild()
			return s, nil
		}
		return s, func() tea.Msg { return pickChainMsg{primary: ""} }
	}
	if k, ok := keyOf(msg); ok && !s.adding {
		switch k {
		case "a":
			return s.startAdding(), nil
		case "d":
			return s.removeSelected(), nil
		}
	}
	if s.adding {
		// the search box takes the typing, the list takes the arrows and enter
		if k, ok := msg.(tea.KeyPressMsg); ok && k.Code == tea.KeyEnter {
			nm, cmd := s.list.Update(msg)
			s.list = nm.(tui.List)
			return s, cmd
		}
		nm, cmd := s.in.Update(msg)
		s.in = nm.(tui.Input)
		s.rebuild()
		return s, cmd
	}
	nm, cmd := s.list.Update(msg)
	s.list = nm.(tui.List)
	return s, cmd
}

func (s *chainScreen) startAdding() tea.Model {
	s.adding = true
	s.in.SetValue("")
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
			s.targets = append(s.targets[:i], s.targets[i+1:]...)
			break
		}
	}
	s.rebuild()
	return s
}

func (s *chainScreen) choose(value string) (tea.Model, tea.Cmd) {
	switch {
	case value == "add":
		return s.startAdding(), nil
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
	s.size()
	s.rebuild()
	return s
}

func (s *chainScreen) save() (tea.Model, tea.Cmd) {
	if be, ok := s.app.be.(PickBackend); ok {
		if err := be.SaveChain(s.targets); err != nil {
			return s, func() tea.Msg { return chainErrMsg{err: err} }
		}
	}
	targets := append([]string{}, s.targets...)
	return s, func() tea.Msg { return chainSavedMsg{targets: targets} }
}

type chainErrMsg struct{ err error }

// keyOf returns a printable single-character key for shortcut handling.
func keyOf(msg tea.Msg) (string, bool) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return "", false
	}
	s := k.String()
	if len(s) == 1 {
		return s, true
	}
	return "", false
}

func (s *chainScreen) View() tea.View {
	lines := []string{s.in.View().Content}
	lines = append(lines, "")
	lines = append(lines, s.list.View().Content)
	return tea.NewView(strings.Join(lines, "\n"))
}

// keyOf returns a printable single-character key for shortcut handling.
