package app

import (
	"context"
	"fmt"
	"strings"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
	"github.com/silent9669/tsunagi/internal/tui/shell"
)

// Page is one tab's body. Pages own their rows and what choosing one means;
// the App owns the tab strip, the status line and the launch decision.
type Page interface {
	tea.Model
	Title() string
	Body() string        // already-framed lines, or tea.View-free text
	Hints() []shell.Hint // key legend for the current focus
	Refresh()            // re-read from the backend
}

// Action is what the app asks main to do when it exits.
type Action int

const (
	None  Action = iota
	Start        // run claude through the router on the saved plan
	Quit         // exit without launching
)

// Version is shown in the brand bar; main stamps it from its own var.
var Version = "dev"

// App is the root model: brand bar, tab sidebar, one page, hint row.
type App struct {
	opts  tui.Options
	theme tui.Theme
	be    Backend
	snap  Snapshot

	tab    Tab
	pages  map[Tab]Page
	action Action
	err    string
	notice string

	planTargets []string // the plan being edited, head first
	planDirty   bool

	ui         UISettings
	intro      bool
	introPhase float64
	introTicks int
	setup      *setupWizard

	refreshCh <-chan []Model
	w, h      int
}

// New builds the workspace on the tab that matters for the current state: the
// plan when one is saved, the providers page when nothing is set up.
func New(o tui.Options, be Backend) (*App, error) {
	th, err := o.ThemeOr()
	if err != nil {
		return nil, err
	}
	a := &App{opts: o, theme: th, be: be, pages: map[Tab]Page{}, w: o.W, h: o.H}
	a.refresh()
	a.ui = a.settings()
	a.applyAppearance()
	// The intro plays when animation is on and the user has not turned the
	// intro itself off.
	a.intro = o.Anim && a.ui.Intro
	if !a.snap.UI.Onboarded {
		a.setup = newSetupWizard(a, true)
	}
	a.tab = a.startTab()
	a.buildPage(a.tab)
	if a.w > 0 && a.h > 0 {
		a.SetSize(a.w, a.h)
	}
	a.onShow()
	return a, nil
}

// glyph returns the UTF-8 glyph when the terminal can draw it, else the
// ASCII fallback.
func (a *App) glyph(utf, ascii string) string {
	if a.opts.UTF8 {
		return utf
	}
	return ascii
}

// settings is the appearance the workspace is using, with defaults filled in
// for a config that has never been written.
func (a *App) settings() UISettings {
	ui := a.snap.UI
	if ui.Theme == "" {
		ui.Theme = a.theme.Name
	}
	if ui.IconColor == "" {
		ui.IconColor = "accent"
	}
	if ui.Icons == "" {
		ui.Icons = "solid"
	}
	if ui.Spacing == "" {
		ui.Spacing = "comfortable"
	}
	return ui
}

// applyAppearance puts the appearance settings into the theme the pages
// are drawn with: spacing lives on the theme so every table reads it.
func (a *App) applyAppearance() {
	a.theme.Spaced = a.settings().Spacing == "comfortable"
}

// onShow lets the visible page pick its default cursor when it appears.
func (a *App) onShow() {
	if s, ok := a.page().(interface{ onShow() }); ok {
		s.onShow()
	}
}

// startTab always lands on Home. A first run sees the one row that opens the
// plan, so nothing is hidden behind a tab the user has not found yet.
func (a *App) startTab() Tab { return TabHome }

// Action reports what main should do after Run returns.
func (a *App) Action() Action { return a.action }

// Targets reports the plan the session should start on, head first.
func (a *App) Targets() []string { return a.planTargets }

func (a *App) refresh() {
	a.snap = a.be.Snapshot()
	if !a.planDirty {
		a.planTargets = append([]string{}, a.snap.Plan...)
	}
}

// buildPage constructs a tab's page on first visit.
func (a *App) buildPage(t Tab) {
	if a.pages[t] != nil {
		return
	}
	l := a.layout()
	var p Page
	switch t {
	case TabHome:
		p = newHomePage(a, l)
	case TabPlan:
		p = newPlanPage(a, l)
	case TabProviders:
		p = newProvidersPage(a, l)
	case TabUsage:
		p = newUsagePage(a, l)
	case TabStatus:
		p = newStatusPage(a, l)
	case TabSettings:
		p = newSettingsPage(a, l)
	default:
		return
	}
	a.pages[t] = p
}

// layout divides the terminal for the current tab count.
func (a *App) layout() shell.Layout {
	w, h := a.w, a.h
	if w <= 0 || h <= 0 {
		w, h = 80, 24
	}
	return shell.Mount(w, h, len(TabList))
}

// page returns the current tab's page, building it when missing.
func (a *App) page() Page {
	a.buildPage(a.tab)
	return a.pages[a.tab]
}

// setTab switches pages, keeping each page's own state.
func (a *App) setTab(t Tab) {
	if t == a.tab {
		return
	}
	a.setTabCmd(t)
}

// setTabCmd switches pages and hands back whatever work the new page starts
// on arrival.
func (a *App) setTabCmd(t Tab) tea.Cmd {
	if t == a.tab {
		return nil
	}
	a.tab = t
	a.buildPage(t)
	a.page().Refresh()
	a.SetSize(a.w, a.h)
	a.onShow()
	return nil
}

// Init starts the intro, the current page and the catalogue sync.
func (a *App) Init() tea.Cmd {
	var cmds []tea.Cmd
	if a.intro {
		cmds = append(cmds, introTick())
	}
	if a.setup == nil {
		if p := a.page(); p != nil {
			cmds = append(cmds, p.Init())
		}
	}
	// A first launch after an upgrade may have no catalogue at all, which
	// leaves every provider with an empty model list. Refresh it in the
	// background; the workspace is usable while it runs.
	if cb, ok := a.be.(CatalogBackend); ok {
		if ch := cb.SyncCatalog(context.Background()); ch != nil {
			cmds = append(cmds, waitCatalog(ch))
		}
	}
	return tea.Batch(cmds...)
}

// catalogMsg reports the background catalogue refresh.
type catalogMsg struct{ err error }

func waitCatalog(ch <-chan error) tea.Cmd {
	return func() tea.Msg {
		err, ok := <-ch
		if !ok {
			return nil
		}
		return catalogMsg{err: err}
	}
}

// tabs draws the sidebar, with a badge for the pages that need attention.
func (a *App) tabs() []shell.Tab {
	out := make([]shell.Tab, 0, len(TabList))
	for _, t := range TabList {
		tb := shell.Tab{Key: t.Label(), Label: t.Label()}
		if a.opts.UTF8 {
			style := a.settings().Icons
			g := t.SolidIcon()
			if style == "line" {
				g = t.Icon()
			}
			if style == "badge" {
				// A filled block around the glyph makes the icon larger; the
				// reverse style itself is applied by iconStyle.
				g = " " + g + " "
			}
			tb.Icon = g
		}
		switch t {
		case TabPlan:
			if a.planDirty {
				tb.Badge = "edited"
			} else if n := len(a.planTargets); n > 0 {
				tb.Badge = fmt.Sprintf("%d", n)
			}
		case TabProviders:
			// A local server needs no key, so it is not counted: the badge is
			// how many providers hold a key of their own.
			n := 0
			for _, p := range a.snap.Providers {
				if p.Kind != "local" && p.Ready() {
					n++
				}
			}
			if n > 0 {
				tb.Badge = fmt.Sprintf("%d", n)
			}
		case TabStatus:
			if n := a.snap.badChecks(); n > 0 {
				tb.Badge = fmt.Sprintf("%d!", n)
			}
		}
		out = append(out, tb)
	}
	return out
}

func (a *App) activeTab() int {
	for i, t := range TabList {
		if t == a.tab {
			return i
		}
	}
	return 0
}

// View composes the whole screen: the boot intro, the first-run setup, or
// the tabbed workspace.
func (a *App) View() tea.View {
	if a.intro {
		return tea.NewView(a.introView())
	}
	if a.setup != nil {
		return tea.NewView(a.setupView())
	}
	l := a.layout()
	p := a.page()
	bar := a.theme.BrandBar(Version, a.barRight(p), l.W, a.opts.UTF8)
	tabs := shell.Tabs(a.theme, l, a.tabs(), a.activeTab(), a.iconStyle())
	var body []string
	if p != nil {
		body = splitLines(p.Body())
	}
	lines := shell.Frame(a.theme, l, bar, tabs, body)
	hints := shell.Hints(a.theme, l, a.hints(p))
	return tea.NewView(lines + "\n" + hints)
}

// barRight is the right side of the brand bar: the page title, plus any
// error or notice the app owes the user.
func (a *App) barRight(p Page) string {
	switch {
	case a.err != "":
		return a.err
	case a.notice != "":
		return a.notice
	case p != nil:
		return p.Title()
	}
	return ""
}

func (a *App) hints(p Page) []shell.Hint {
	base := []shell.Hint{
		shell.H(fmt.Sprintf("1-%d", len(TabList)), "tabs"),
		shell.H("tab", "next tab"),
	}
	if p != nil {
		base = append(base, p.Hints()...)
	}
	return append(base, shell.Hint{Key: "q", Do: "quit"})
}

// Update routes a message to the intro, the setup wizard, the tab strip or
// the current page.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// The intro tick comes before the setup check: on a first run both are
	// active, and the intro must still finish on its own.
	if _, ok := msg.(introTickMsg); ok {
		if !a.intro {
			return a, nil
		}
		a.introPhase += 0.35
		a.introTicks++
		if a.introTicks >= introTicks {
			a.intro = false
			return a, nil
		}
		return a, introTick()
	}
	if k, ok := msg.(tea.KeyPressMsg); ok {
		if a.intro {
			// Any key skips the boot intro, and is not passed on to the page.
			a.intro = false
			return a, nil
		}
		if a.setup != nil {
			return a, a.setup.key(k)
		}
	}
	if a.setup != nil {
		if v, ok := msg.(tea.WindowSizeMsg); ok {
			a.SetSize(v.Width, v.Height)
		}
		return a, nil
	}
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		a.SetSize(v.Width, v.Height)
		return a, nil
	case tabMsg:
		return a, a.setTabCmd(v.tab)
	case startMsg:
		return a.start()
	case catalogMsg:
		// New provider and model data is on disk: rebuild the pages that
		// read it, so the model lists fill in without a restart.
		a.refresh()
		a.rebuild(TabPlan, TabProviders, TabHome)
		return a, nil
	case modelsMsg:
		if p, ok := a.pages[TabProviders].(*providersPage); ok {
			p.applyModels(v)
		}
		if p, ok := a.pages[TabPlan].(*planPage); ok {
			p.applyModels(v)
		}
		// Keep reading: the provider's list lands first, then one answer per
		// probe, so the window fills in while the checks run. Either page can
		// own the stream: Providers when its detail is open, Plan when the
		// add-target dialog is fetching a provider.
		if p, ok := a.pages[TabProviders].(*providersPage); ok {
			if ch := p.takeRefresh(); ch != nil {
				return a, waitModels(p.refreshCtx(), ch, v.provider)
			}
		}
		if p, ok := a.pages[TabPlan].(*planPage); ok {
			if ch := p.takeRefresh(); ch != nil {
				return a, waitModels(p.addCtx(), ch, v.provider)
			}
		}
		return a, nil
	case modelsDoneMsg:
		if p, ok := a.pages[TabProviders].(*providersPage); ok {
			p.endRefresh(v.provider)
		}
		if p, ok := a.pages[TabPlan].(*planPage); ok {
			p.endRefresh(v.provider)
		}
		return a, nil
	case tea.KeyPressMsg:
		if a.err != "" && v.Code == tea.KeyEscape {
			a.err = ""
			return a, nil
		}
		if !a.typing() {
			// q is the one key that always leaves: every screen keeps it free.
			if isRune(v, 'q') {
				return a, tea.Quit
			}
			if cmd, ok := a.globalKey(v); ok {
				return a, cmd
			}
			if v.Code == tea.KeyTab {
				i := a.activeTab()
				return a, a.setTabCmd(TabList[(i+1)%len(TabList)])
			}
		}
	}
	p := a.page()
	if p == nil {
		return a, nil
	}
	nm, cmd := p.Update(msg)
	a.pages[a.tab] = nm.(Page)
	return a, cmd
}

// SetSize tells every page the body area it has. The app calls it once at
// startup, so a page built later inherits the size instead of the default.
func (a *App) SetSize(w, h int) {
	a.w, a.h = w, h
	l := a.layout()
	for key, p := range a.pages {
		nm, _ := p.Update(shell.Sized{W: l.ContentWidth(), H: l.BodyH})
		a.pages[key] = nm.(Page)
	}
}

// globalKey handles the keys that belong to the workspace rather than a page.
// A page can claim a key first (typing in a field, for instance), so tab
// numbers never steal a keystroke meant for text the user is entering.
func (a *App) globalKey(k tea.KeyPressMsg) (tea.Cmd, bool) {
	if k.Mod&tea.ModCtrl != 0 && k.Code == 'c' {
		return tea.Quit, true
	}
	if k.Text != "" {
		if n := int(k.Text[0] - '0'); n >= 1 && n <= len(TabList) {
			a.setTab(TabList[n-1])
			return nil, true
		}
	}
	return nil, false
}

// typing reports whether the current page is capturing text, so the tab
// strip leaves the keyboard alone.
func (a *App) typing() bool {
	if tp, ok := a.page().(typer); ok {
		return tp.Typing()
	}
	return false
}

// typer is a page that sometimes owns the keyboard as a text field.
type typer interface{ Typing() bool }

// start saves the plan and asks main to launch.
func (a *App) start() (tea.Model, tea.Cmd) {
	if len(a.planTargets) == 0 {
		a.err = "the plan is empty; add a target first"
		return a, nil
	}
	if err := a.be.SavePlan(a.planTargets); err != nil {
		a.err = err.Error()
		return a, nil
	}
	a.planDirty = false
	a.action = Start
	return a, tea.Quit
}

// rebuild replaces pages that read a snapshot which just changed.
func (a *App) rebuild(tabs ...Tab) {
	for _, t := range tabs {
		if a.pages[t] != nil {
			a.pages[t].Refresh()
		}
	}
}

// Messages pages send to the app.
type tabMsg struct{ tab Tab }
type startMsg struct{}
type modelsMsg struct {
	provider string
	models   []Model
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// waitModels turns a refresh channel into one message.
// waitModels reads one answer from a refresh and asks to be scheduled again
// for the next, so a list fills in as each probe lands rather than only once
// the last one is done.
func waitModels(ctx context.Context, ch <-chan []Model, provider string) tea.Cmd {
	return func() tea.Msg {
		var models []Model
		select {
		case v, ok := <-ch:
			if !ok {
				return modelsDoneMsg{provider: provider}
			}
			models = v
		case <-ctx.Done():
			// The sweep was cancelled: say it is over, so the page stops
			// asking for more answers from a stream nobody is producing.
			return modelsDoneMsg{provider: provider}
		}
		return modelsMsg{provider: provider, models: models}
	}
}

// modelsDoneMsg says a refresh has no more answers to give.
type modelsDoneMsg struct{ provider string }
