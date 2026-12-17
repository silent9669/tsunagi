package app

import (
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

// keyDoneMsg closes the key form. saved is false on cancel; mode and query
// restore the picker exactly as it was.
type keyDoneMsg struct {
	provider string
	saved    bool
	mode     pickMode
	query    string
	fallback bool
}

// keyScreen is the one-purpose form opened from a provider row. The secret
// is masked and never echoed back into the screen.
type keyScreen struct {
	opts tui.Options
	th   tui.Theme
	app  *App
	w, h int

	stub     ProviderStub
	mode     pickMode
	query    string
	fallback bool
	addKey   bool
	in       tui.Input
	err      error
}

func newKeyScreen(a *App, stub ProviderStub, mode pickMode, query string, fallback, addKey bool) *keyScreen {
	s := &keyScreen{
		opts: a.opts, th: a.theme, app: a, stub: stub,
		mode: mode, query: query, fallback: fallback, addKey: addKey,
	}
	ph := "Paste the " + providerLabel(stub) + " key"
	if addKey {
		ph = "Paste another " + providerLabel(stub) + " key"
	}
	s.in = tui.NewInput(ph, true, s.th, a.opts.UTF8)
	f := a.frame(s)
	s.w, s.h = f.bodyW, f.bodyH
	s.size()
	return s
}

func (s *keyScreen) title() string { return "Provider key" }
func (s *keyScreen) crumbs() []string {
	return []string{"Providers", providerLabel(s.stub), "Key"}
}

func (s *keyScreen) size() { s.in = fit(s.in, s.w-6, 1).(tui.Input) }

func (s *keyScreen) Init() tea.Cmd { return s.in.Init() }

func (s *keyScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		s.w, s.h = v.Width, v.Height
		s.size()
		return s, nil
	case tui.Submitted:
		key := strings.TrimSpace(v.Value)
		if key == "" {
			s.err = errEmptyKey{}
			return s, nil
		}
		account := ""
		if s.addKey {
			account = s.app.nextAccount(s.stub.Name)
		}
		if err := s.app.be.SaveKey(s.stub.Name, account, key); err != nil {
			s.err = err
			return s, nil
		}
		provider := s.stub.Name
		mode, query, fallback := s.mode, s.query, s.fallback
		return s, func() tea.Msg {
			return keyDoneMsg{provider: provider, saved: true, mode: mode, query: query, fallback: fallback}
		}
	case tui.Cancelled:
		provider := s.stub.Name
		mode, query, fallback := s.mode, s.query, s.fallback
		return s, func() tea.Msg {
			return keyDoneMsg{provider: provider, mode: mode, query: query, fallback: fallback}
		}
	}
	nm, cmd := s.in.Update(msg)
	s.in = nm.(tui.Input)
	return s, cmd
}

func (s *keyScreen) View() tea.View {
	lines := []string{s.in.View().Content}
	if s.err != nil {
		lines = append(lines, "", s.th.Err.Render(s.err.Error()))
	}
	return tea.NewView(strings.Join(lines, "\n"))
}

type errEmptyKey struct{}

func (errEmptyKey) Error() string { return "paste a key first" }
