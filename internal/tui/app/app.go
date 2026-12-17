// Package app is the tsunagi interactive shell: pick a provider and model,
// order its fallbacks, start Claude Code on it. It talks to the rest of tsunagi only
// through Backend, so tests can drive it with a fake.
package app

import (
	"context"
	"sort"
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
}

// DiscoveryBackend is optional background model discovery. Package main
// implements it; tests can omit it and no channels are started.
type DiscoveryBackend interface {
	// SyncCatalog refreshes the provider catalogue when stale. Nil means no
	// sync is needed.
	SyncCatalog(ctx context.Context) <-chan error
	// DetectModels probes usable providers whose models the catalogue does
	// not know. Nil means there is nothing to probe.
	DetectModels(ctx context.Context) <-chan map[string][]string
	// DetectProvider fetches one usable provider's live models when its model
	// screen opens. Nil means that provider cannot be fetched.
	DetectProvider(ctx context.Context, name string) <-chan map[string][]string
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
	opts         tui.Options
	theme        tui.Theme
	be           Backend
	snap         Snapshot
	scr          tea.Model
	phase        float64
	action       Action
	targets      []string       // chain the picker saved; the head is the launch model
	pickRows     []PickRow      // every launchable model, shared with the chain's add stage
	pickStubs    []ProviderStub // provider browser rows, loaded once with the models
	seaKey       string
	seaLines     []string
	catalogCh    <-chan error
	detectCh     <-chan map[string][]string
	detected     map[string][]string
	pickMode     pickMode
	pickProvider string
	pickQuery    string
	chain        *chainScreen // chain awaiting a fallback picked in the browser
}

// New builds the app on the dashboard when a launch model is saved, and on
// the provider picker otherwise.
func New(o tui.Options, be Backend, firstRun bool) (*App, error) {
	th, err := o.ThemeOr()
	if err != nil {
		return nil, err
	}
	a := &App{opts: o, theme: th, be: be}
	if be, ok := be.(PickBackend); ok {
		a.pickRows = be.PickModels()
		a.pickStubs = be.PickProviders()
	}
	a.refresh()
	a.startCatalogSync()
	a.startDetection()
	if !firstRun && a.snap.LaunchModel != "" {
		a.setScreen(newHomeScreen(a))
	} else {
		a.setScreen(newPickScreen(a))
	}
	return a, nil
}

// Action reports what main should do after Run returns.
func (a *App) Action() Action { return a.action }

// Targets reports the chain the picker saved, head first.
func (a *App) Targets() []string { return a.targets }

func (a *App) refresh() { a.snap = a.be.Snapshot() }

// nextAccount names the key a second key for a provider is stored under. A
// backend that cannot answer falls back to a suffix the router understands.
func (a *App) nextAccount(provider string) string {
	if be, ok := a.be.(PickBackend); ok {
		if name := be.NextAccount(provider); name != "" {
			return name
		}
	}
	return provider + ".2"
}

// Init starts the animation tick.
func (a *App) Init() tea.Cmd {
	var cmds []tea.Cmd
	if a.scr != nil {
		if c := a.scr.Init(); c != nil {
			cmds = append(cmds, c)
		}
	}
	if a.catalogCh != nil {
		cmds = append(cmds, waitCatalog(a.catalogCh))
	}
	if a.detectCh != nil {
		cmds = append(cmds, waitDetected(a.detectCh))
	}
	if a.opts.Anim {
		cmds = append(cmds, a.tickCmd())
	}
	return tea.Batch(cmds...)
}

// catalogSyncMsg reports the background catalogue refresh. A nil error means
// new provider and model data is ready to read.
type catalogSyncMsg struct{ err error }

// modelsDetectedMsg carries live provider -> model discoveries.
type modelsDetectedMsg map[string][]string

// providerModelsMsg is one provider's live model list, fetched when its model
// screen opened.
type providerModelsMsg struct {
	provider string
	models   []string
}

func waitProviderModels(ch <-chan map[string][]string, provider string) tea.Cmd {
	return func() tea.Msg {
		models := <-ch
		return providerModelsMsg{provider: provider, models: models[provider]}
	}
}

func waitCatalog(ch <-chan error) tea.Cmd {
	return func() tea.Msg {
		err, ok := <-ch
		if !ok {
			return nil
		}
		return catalogSyncMsg{err: err}
	}
}

func waitDetected(ch <-chan map[string][]string) tea.Cmd {
	return func() tea.Msg {
		models, ok := <-ch
		if !ok {
			return nil
		}
		return modelsDetectedMsg(models)
	}
}

func (a *App) startCatalogSync() {
	if a.catalogCh != nil {
		return
	}
	if be, ok := a.be.(DiscoveryBackend); ok {
		a.catalogCh = be.SyncCatalog(context.Background())
	}
}

func (a *App) startDetection() bool {
	if a.detectCh != nil {
		return false
	}
	if be, ok := a.be.(DiscoveryBackend); ok {
		a.detectCh = be.DetectModels(context.Background())
	}
	return a.detectCh != nil
}

func (a *App) tickCmd() tea.Cmd {
	return tea.Tick(artTickDur, func(time.Time) tea.Msg { return tickMsg{} })
}

const artTickDur = 83 * time.Millisecond

type tickMsg struct{}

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
	case catalogSyncMsg:
		a.catalogCh = nil
		if v.err == nil {
			a.reloadPicks()
		}
		return a, nil
	case modelsDetectedMsg:
		a.detectCh = nil
		a.mergeDetected(map[string][]string(v))
		return a, nil
	case providerModelsMsg:
		a.mergeDetected(map[string][]string{v.provider: v.models})
		if ps, ok := a.scr.(*pickScreen); ok {
			delete(ps.loading, v.provider)
			ps.rebuild()
		}
		return a, nil
	case pickChainMsg:
		a.pickMode = v.mode
		a.pickProvider = v.provider
		a.pickQuery = v.query
		return a, a.setScreen(newChainScreen(a, v.primary))
	case providerKeyMsg:
		return a, a.setScreen(newKeyScreen(a, v.stub, v.mode, v.query, v.fallback, v.addKey))
	case keyDoneMsg:
		if v.saved {
			a.reloadPicks() // catalogue rows for the newly keyed provider appear immediately
		}
		ps := newPickScreen(a)
		ps.fallback = v.fallback
		var fetch tea.Cmd
		if v.saved {
			fetch = ps.showProvider(v.provider)
		} else {
			provider := ""
			if v.mode == pickModels {
				provider = v.provider // cancelling an extra key returns to its models
			}
			ps.restore(v.mode, provider, v.query)
		}
		cmd := a.setScreen(ps)
		if v.saved && a.startDetection() {
			cmd = tea.Batch(cmd, waitDetected(a.detectCh))
		}
		if fetch != nil {
			cmd = tea.Batch(cmd, fetch)
		}
		return a, cmd
	case homeChangeMsg:
		ps := newPickScreen(a)
		ps.selectSaved()
		return a, a.setScreen(ps)
	case chainAddMsg:
		c, ok := a.scr.(*chainScreen)
		if !ok || len(c.targets) >= maxChain {
			return a, nil
		}
		a.chain = c
		ps := newPickScreen(a)
		ps.fallback = true
		ps.exclude = map[string]bool{}
		for _, t := range c.targets {
			ps.exclude[t] = true
		}
		return a, a.setScreen(ps)
	case pickFallbackMsg:
		c := a.chain
		if c == nil {
			return a, nil
		}
		a.chain = nil
		c.addTarget(v.name)
		return a, a.setScreen(c)
	case fallbackBackMsg:
		c := a.chain
		if c == nil {
			return a, nil
		}
		a.chain = nil
		return a, a.setScreen(c)
	case chainSavedMsg:
		a.refresh() // the card shows the current provider readiness chips
		a.targets = v.targets
		a.action = Start
		return a, a.setScreen(newCardScreen(a))
	case chainBackMsg:
		ps := newPickScreen(a)
		ps.restore(a.pickMode, a.pickProvider, a.pickQuery)
		return a, a.setScreen(ps)
	case cardDoneMsg:
		if _, ok := a.scr.(*cardScreen); !ok {
			return a, nil
		}
		return a, tea.Quit
	case tea.QuitMsg:
		if a.action == None {
			a.action = Quit
		}
		return a, tea.Quit
	}
	if a.scr == nil {
		return a, nil
	}
	nm, cmd := a.scr.Update(msg)
	a.scr = nm
	return a, cmd
}

// reloadPicks re-reads model and provider rows after a catalogue sync and
// updates the picker in place; the chain screen reads pickRows from App when
// its add stage opens, so it needs no direct update.
func (a *App) reloadPicks() {
	be, ok := a.be.(PickBackend)
	if !ok {
		return
	}
	a.pickRows = be.PickModels()
	if len(a.detected) > 0 {
		states := be.PollStates()
		a.pickRows = mergeDetectedRows(a.pickRows, a.detected, states)
	}
	sort.SliceStable(a.pickRows, func(i, j int) bool { return a.pickRows[i].Used > a.pickRows[j].Used })
	a.pickStubs = be.PickProviders()
	if ps, ok := a.scr.(*pickScreen); ok {
		ps.rows = a.pickRows
		ps.stubs = a.pickStubs
		ps.rebuild()
	}
}

// mergeDetected adds live-discovered models without replacing catalogue rows.
func (a *App) mergeDetected(detected map[string][]string) {
	if len(detected) == 0 {
		return
	}
	states := map[string]State{}
	if be, ok := a.be.(PickBackend); ok {
		states = be.PollStates()
	}
	if a.detected == nil {
		a.detected = map[string][]string{}
	}
	for prov, models := range detected {
		a.detected[prov] = models
	}
	a.pickRows = mergeDetectedRows(a.pickRows, detected, states)
	sort.SliceStable(a.pickRows, func(i, j int) bool { return a.pickRows[i].Used > a.pickRows[j].Used })
	if ps, ok := a.scr.(*pickScreen); ok {
		ps.rows = a.pickRows
		ps.rebuild()
	}
}

func mergeDetectedRows(rows []PickRow, detected map[string][]string, states map[string]State) []PickRow {
	seen := map[string]bool{}
	for _, r := range rows {
		seen[r.Name] = true
	}
	providers := make([]string, 0, len(detected))
	for name := range detected {
		providers = append(providers, name)
	}
	sort.Strings(providers)
	out := append([]PickRow{}, rows...)
	for _, prov := range providers {
		st := StateReady
		if x, ok := states[prov]; ok {
			st = x
		}
		for _, model := range detected[prov] {
			name := prov + "/" + model
			if seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, PickRow{Name: name, Label: name, Prov: prov, State: st, Used: 20})
		}
	}
	return out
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
