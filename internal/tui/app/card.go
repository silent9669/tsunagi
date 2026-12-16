package app

import (
	"time"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

// cardHold is how long the launch card shows before the terminal is handed
// to Claude Code. Enter skips the wait.
const cardHold = 600 * time.Millisecond

// cardScreen is the last thing drawn before launch: the sea, then what the
// session is actually connected to.
type cardScreen struct {
	opts    tui.Options
	th      tui.Theme
	targets []string
	art     string
	done    bool
}

type cardDoneMsg struct{}

func newCardScreen(a *App) *cardScreen {
	return &cardScreen{opts: a.opts, th: a.theme, targets: a.targets}
}

func (c *cardScreen) title() string    { return "Start" }
func (c *cardScreen) legend() []string { return []string{"↵|start"} }

func (c *cardScreen) Init() tea.Cmd {
	return tea.Tick(cardHold, func(time.Time) tea.Msg { return cardDoneMsg{} })
}

func (c *cardScreen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case cardDoneMsg:
		c.done = true
	case tea.KeyPressMsg:
		if v.Code == tea.KeyEnter {
			c.done = true
			return c, func() tea.Msg { return cardDoneMsg{} }
		}
	}
	return c, nil
}

func (c *cardScreen) View() tea.View {
	line := "starting on Claude"
	if len(c.targets) > 0 {
		line = "starting on " + displayTarget(c.targets[0])
		sep := " → "
		if !c.opts.UTF8 {
			sep = " -> "
		}
		for _, t := range c.targets[1:] {
			line += sep + displayTarget(t)
		}
	}
	return tea.NewView(c.th.Accent.Render(line))
}

// finished reports whether the card has played out.
func (c *cardScreen) finished() bool { return c.done }
