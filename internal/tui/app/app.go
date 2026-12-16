// Package app is the tsunagi interactive shell: pick a model, order its
// fallbacks, start Claude Code on it. It talks to the rest of tsunagi only
// through Backend, so tests can drive it with a fake.
package app

import (
	"context"
	"time"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

// ProviderRow is one provider, as the launch checks see it.
type ProviderRow struct {
	Name    string
	Group   string // "free", "plan", "paid" or "local"
	Ready   bool   // a key or sign-in (or local) is stored
	Keyless bool   // answers with no account and no key
}

// Snapshot is the world as the screens see it; Backend.Snapshot builds it.
type Snapshot struct {
	ClaudePath  string // "" when claude is not in PATH
	ConfigPath  string
	LaunchModel string // model new sessions start on, "" means Claude's own
	Providers   []ProviderRow
}

// Backend is everything the screens need from tsunagi. Package main
// implements it; the app never touches keychain, network, files or exec.
type Backend interface {
	Snapshot() Snapshot
	// Status reports setup problems, in launch-check order. An empty result
	// means the session can start.
	Status() []StatusRow
	// SaveKey stores a provider's key; name is the provider, key its secret.
	SaveKey(provider, account, key string) error
	// ProbeLocals reports which local providers answer, once, in the
	// background. A nil channel means "no probe".
	ProbeLocals(ctx context.Context) <-chan map[string]bool
}

// StatusRow is one setup check.
type StatusRow struct {
	Name   string
	OK     bool
	Detail string
}

// Action is what the app asks main to do when it exits.
type Action int

const (
	None  Action = iota
	Start        // run claude through the router
	Quit         // exit without launching
)

// Version is shown in the brand bar; main stamps it from its own var.
var Version = "dev"

// App is the root model.
type App struct {
	opts     tui.Options
	theme    tui.Theme
	be       Backend
	snap     Snapshot
	scr      tea.Model
	phase    float64
	action   Action
	targets  []string  // chain the picker saved; the head is the launch model
	pickRows []PickRow // every launchable model, shared with the chain's add stage
	seaKey   string
	seaLines []string
	locals   map[string]bool
	localCh  <-chan map[string]bool
}

// New builds the app on the model picker.
func New(o tui.Options, be Backend, firstRun bool) (*App, error) {
	th, err := o.ThemeOr()
	if err != nil {
		return nil, err
	}
	a := &App{opts: o, theme: th, be: be}
	a.refresh()
	if ch := be.ProbeLocals(context.Background()); ch != nil {
		a.localCh = ch
	}
	if be, ok := be.(PickBackend); ok {
		a.pickRows = be.PickModels()
	}
	a.setScreen(newPickScreen(a))
	return a, nil
}

// Action reports what main should do after Run returns.
func (a *App) Action() Action { return a.action }

// Targets reports the chain the picker saved, head first.
func (a *App) Targets() []string { return a.targets }

func (a *App) refresh() { a.snap = a.be.Snapshot() }

// Init starts the animation tick.
func (a *App) Init() tea.Cmd {
	var cmds []tea.Cmd
	if a.scr != nil {
		if c := a.scr.Init(); c != nil {
			cmds = append(cmds, c)
		}
	}
	if a.opts.Anim {
		cmds = append(cmds, a.tickCmd())
	}
	return tea.Batch(cmds...)
}

func (a *App) tickCmd() tea.Cmd {
	return tea.Tick(artTickDur, func(time.Time) tea.Msg { return tickMsg{} })
}

const artTickDur = 83 * time.Millisecond

type tickMsg struct{}
type localsMsg map[string]bool

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		// Screens size their scroll view to the content area: the wordmark,
		// blank lines and whatever eel room remains are chrome, not theirs.
		a.opts.W, a.opts.H = v.Width, v.Height
		if a.scr != nil {
			f := a.frame(a.scr)
			msg = tea.WindowSizeMsg{Width: f.bodyW, Height: f.bodyH}
		}
	case tea.MouseClickMsg, tea.MouseWheelMsg:
		m, ok := a.bodyMouse(msg)
		if !ok {
			return a, nil
		}
		msg = m
	case tickMsg:
		a.phase += 0.35
		if a.opts.Anim {
			return a, a.tickCmd()
		}
	case localsMsg:
		a.locals = msg.(localsMsg)
	case pickChainMsg:
		return a, a.setScreen(newChainScreen(a, v.primary))
	case chainSavedMsg:
		a.targets = v.targets
		a.action = Start
		return a, a.setScreen(newCardScreen(a))
	case cardDoneMsg:
		if _, ok := a.scr.(*cardScreen); !ok {
			return a, nil
		}
		return a, tea.Quit
	case chainErrMsg:
		return a, nil
	case tea.QuitMsg:
		if a.action == None {
			a.action = Quit
		}
		return a, tea.Quit
	}
	if a.localCh != nil {
		select {
		case v := <-a.localCh:
			a.localCh = nil
			a.locals = v
			a.refresh()
		default:
		}
	}
	if a.scr == nil {
		return a, nil
	}
	nm, cmd := a.scr.Update(msg)
	a.scr = nm
	return a, cmd
}

// screenModel is implemented by screens that need snapshot/local updates.
type screenModel interface {
	setSnap(Snapshot)
	setLocals(map[string]bool)
}

// fit resizes a freshly built component to the area the screen last saw;
// constructors default to 80x24, which overflows small terminals.
func fit(m tea.Model, w, h int) tea.Model {
	if w <= 0 || h <= 0 {
		return m
	}
	nm, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return nm
}

func (a *App) setScreen(s tea.Model) tea.Cmd {
	a.scr = s
	if sm, ok := s.(screenModel); ok {
		sm.setSnap(a.snap)
		if a.locals != nil {
			sm.setLocals(a.locals)
		}
	}
	if s == nil {
		return nil
	}
	// WindowSizeMsg only arrives once, at startup; screens created later get
	// the current content size injected here.
	if a.opts.W > 0 && a.opts.H > 0 {
		f := a.frame(s)
		nm, _ := s.Update(tea.WindowSizeMsg{Width: f.bodyW, Height: f.bodyH})
		a.scr = nm
	}
	return a.scr.Init()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}
