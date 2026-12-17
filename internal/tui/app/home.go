package app

import (
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

// homeChangeMsg asks the root to open the picker from the dashboard.
type homeChangeMsg struct{}

// homeScreen is the first thing a returning user sees: the saved launch
// model and its fallbacks, with starting Claude Code one enter away. A user
// who has never saved a model gets the picker instead.
type homeScreen struct {
	opts    tui.Options
	th      tui.Theme
	app     *App
	list    tui.List
	w, h    int
	targets []string
	vim     vimNav
}

func newHomeScreen(a *App) *homeScreen {
	s := &homeScreen{opts: a.opts, th: a.theme, app: a, targets: a.savedTargets()}
	s.list = tui.NewList(s.th, a.opts.UTF8)
	f := a.frame(s)
	s.w, s.h = f.bodyW, f.bodyH
	s.size()
	s.rebuild()
	return s
}

func (s *homeScreen) title() string { return "Home" }

func (s *homeScreen) size() { s.list = fit(s.list, s.w, max(s.h, 1)).(tui.List) }

func (s *homeScreen) rebuild() {
	var rows []tui.ListRow
	rows = append(rows, tui.ListRow{Kind: tui.RowHead, Label: "SAVED SETUP"})
	for i, t := range s.targets {
		role := "primary"
		if i > 0 {
			role = "fallback"
		}
		// Entering the setup starts the session: the glance is the decision.
		rows = append(rows, tui.ListRow{
			Kind: tui.RowItem, Label: s.app.savedTargetLabel(t), Value: "start",
			Note: role, NoteCol: true,
		})
	}
	start := "→ Start Claude Code"
	if !s.opts.UTF8 {
		start = "-> Start Claude Code"
	}
	rows = append(rows,
		tui.ListRow{Kind: tui.RowDim},
		tui.ListRow{Kind: tui.RowItem, Label: start, Value: "start"},
		tui.ListRow{Kind: tui.RowItem, Label: "Change model", Value: "change"},
	)
	s.list.SetRows(rows)
}

func (s *homeScreen) Init() tea.Cmd { return nil }

func (s *homeScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		s.w, s.h = v.Width, v.Height
		s.size()
		s.rebuild()
		return s, nil
	case tui.Chosen:
		return s.choose(v.Value)
	case tea.KeyPressMsg:
		cmd, action := s.vim.normalKey(v, &s.list)
		switch action {
		case vimQuit, vimBack, vimEscape:
			return s, tea.Quit
		}
		return s, cmd
	}
	nm, cmd := s.list.Update(msg)
	s.list = nm.(tui.List)
	return s, cmd
}

func (s *homeScreen) choose(value string) (tea.Model, tea.Cmd) {
	switch value {
	case "start":
		s.app.targets = append([]string{}, s.targets...)
		s.app.action = Start
		return s, tea.Quit
	case "change":
		return s, func() tea.Msg { return homeChangeMsg{} }
	}
	return s, nil
}

func (s *homeScreen) View() tea.View {
	return tea.NewView(s.list.View().Content)
}

// savedTargets expands the launch model into the targets the session will
// try, so the dashboard shows a combo as the chain it is.
func (a *App) savedTargets() []string {
	m := a.snap.LaunchModel
	if m == "" {
		return nil
	}
	for _, r := range a.pickRows {
		if r.Name == m && len(r.Targets) > 0 {
			return append([]string{}, r.Targets...)
		}
	}
	return []string{m}
}

// savedTargetLabel is one target as "Provider · model", with the provider's
// display name.
func (a *App) savedTargetLabel(target string) string {
	prov := providerOf(target)
	if prov == "" {
		return strings.TrimSpace(displayTarget(target))
	}
	return a.providerDisplay(prov) + " · " + strings.TrimPrefix(target, prov+"/")
}
