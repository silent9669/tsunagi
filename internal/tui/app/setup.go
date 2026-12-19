package app

import (
	"fmt"

	"charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/silent9669/tsunagi/internal/tui"
	"github.com/silent9669/tsunagi/internal/tui/shell"
)

var (
	setupThemes     = []string{"colour", "amber", "matrix", "newsprint", "mono"}
	setupIconColors = []string{"accent", "green", "amber", "pink", "white"}
	setupIconSets   = []string{"solid", "line", "badge"}
	setupSpacing    = []string{"comfortable", "compact"}
)

// iconStyleFor maps the configured icon colour name onto a theme role. Icons
// are always bold, so a colour such as white still reads as a heavier icon.
func iconStyleFor(th tui.Theme, name string) lipgloss.Style {
	var st lipgloss.Style
	switch name {
	case "green":
		st = th.OK
	case "amber":
		st = th.Warn
	case "pink":
		st = th.Err
	case "white":
		st = th.Text
	default:
		st = th.Accent
	}
	return st.Bold(true)
}

// iconStyle is the colour the sidebar and action icons draw in. The badge
// style also reverses them, drawing each glyph as a filled block.
func (a *App) iconStyle() lipgloss.Style {
	st := iconStyleFor(a.theme, a.ui.IconColor)
	if a.settings().Icons == "badge" {
		st = st.Reverse(true)
	}
	return st
}

// setupWizard is the first-run and re-run setup: three choices, theme, icon
// colour and intro animation. It renders as its own full screen, without the
// sidebar, so a first launch lands on something that looks like an
// introduction rather than a half-filled dashboard.
type setupWizard struct {
	app      *App
	firstRun bool
	step     int // 0 theme, 1 icon color, 2 icons, 3 spacing, 4 animation, 5 boot intro
	cursor   int
	theme    string
	icon     string
	icons    string
	spacing  string
	anim     bool
	intro    bool // whether the boot intro plays
	err      string
}

func newSetupWizard(a *App, firstRun bool) *setupWizard {
	ui := a.settings()
	w := &setupWizard{app: a, firstRun: firstRun, theme: ui.Theme, icon: ui.IconColor,
		icons: ui.Icons, spacing: ui.Spacing, anim: ui.Anim, intro: ui.Intro}
	w.cursor = w.cursorForStep()
	return w
}

func indexOf(list []string, v string) int {
	for i, s := range list {
		if s == v {
			return i
		}
	}
	return 0
}

func (w *setupWizard) options() []string {
	switch w.step {
	case 0:
		return setupThemes
	case 1:
		return setupIconColors
	case 2:
		return setupIconSets
	case 3:
		return setupSpacing
	case 4, 5:
		return []string{"on", "off"}
	}
	return nil
}

func (w *setupWizard) value() string {
	switch w.step {
	case 0:
		return w.theme
	case 1:
		return w.icon
	case 2:
		return w.icons
	case 3:
		return w.spacing
	}
	on := w.anim
	if w.step == 5 {
		on = w.intro
	}
	if on {
		return "on"
	}
	return "off"
}

func (w *setupWizard) setValue(v string) {
	switch w.step {
	case 0:
		w.theme = v
	case 1:
		w.icon = v
	case 2:
		w.icons = v
	case 3:
		w.spacing = v
	case 4:
		w.anim = v == "on"
	case 5:
		w.intro = v == "on"
	}
}

func (w *setupWizard) cursorForStep() int {
	switch w.step {
	case 0:
		return indexOf(setupThemes, w.theme)
	case 1:
		return indexOf(setupIconColors, w.icon)
	case 2:
		return indexOf(setupIconSets, w.icons)
	case 3:
		return indexOf(setupSpacing, w.spacing)
	}
	on := w.anim
	if w.step == 5 {
		on = w.intro
	}
	if on {
		return 0
	}
	return 1
}

func (w *setupWizard) key(k tea.KeyPressMsg) tea.Cmd {
	if k.Mod&tea.ModCtrl != 0 && k.Code == 'c' {
		return tea.Quit
	}
	opts := w.options()
	switch {
	case k.Code == tea.KeyEscape:
		if w.firstRun {
			// On a first launch escape accepts the current choices instead of
			// trapping the user in a wizard they cannot leave.
			w.app.finishSetup(w)
			return nil
		}
		w.app.setup = nil
		return nil
	case isSubmit(k):
		w.setValue(opts[w.cursor])
		if w.step < 5 {
			w.step++
			w.cursor = w.cursorForStep()
			w.err = ""
			return nil
		}
		w.app.finishSetup(w)
		return nil
	case isRune(k, 'j') || k.Code == tea.KeyDown:
		if w.cursor < len(opts)-1 {
			w.cursor++
		}
	case isRune(k, 'k') || k.Code == tea.KeyUp:
		if w.cursor > 0 {
			w.cursor--
		}
	case isRune(k, 'h') || k.Code == tea.KeyLeft:
		if w.step > 0 {
			w.step--
			w.cursor = w.cursorForStep()
			w.err = ""
		} else if !w.firstRun {
			w.app.setup = nil
		}
	}
	return nil
}

// finishSetup saves the chosen appearance, applies it, and returns to the
// workspace with pages rebuilt in the new theme.
func (a *App) finishSetup(w *setupWizard) {
	ui := a.settings()
	ui.Theme = w.theme
	ui.IconColor = w.icon
	ui.Icons = w.icons
	ui.Spacing = w.spacing
	ui.Anim = w.anim
	ui.Intro = w.intro
	ui.Onboarded = true
	if err := a.be.SaveUI(ui); err != nil {
		w.err = err.Error()
		return
	}
	if th, err := tui.NewTheme(ui.Theme, a.opts.Profile()); err == nil {
		a.theme = th
	}
	a.theme.Spaced = ui.Spacing == "comfortable"
	a.opts.Theme = ui.Theme
	a.opts.Anim = ui.Anim
	a.ui = ui
	a.snap.UI = ui
	a.setup = nil
	a.intro = false
	if w.firstRun {
		a.tab = TabHome
	}
	a.pages = map[Tab]Page{}
	a.buildPage(a.tab)
	if a.w > 0 && a.h > 0 {
		a.SetSize(a.w, a.h)
	}
	a.onShow()
}

// setupView draws the wizard: a centred box over the empty workspace frame.
func (a *App) setupView() string {
	w := a.setup
	l := shell.Mount(a.w, a.h, 0)
	steps := []string{"Theme", "Icon color", "Icons", "Spacing", "Animation", "Boot intro"}
	opts := w.options()

	// The whole wizard is drawn in the theme being considered, not only its
	// preview box: on the theme step that is the one under the cursor, and
	// on the later steps the one already chosen. Moving the cursor
	// therefore redraws every line of the wizard in the new colours.
	themeName := w.theme
	if w.step == 0 && w.cursor >= 0 && w.cursor < len(opts) {
		themeName = opts[w.cursor]
	}
	cand := a.theme
	if th, err := tui.NewTheme(themeName, a.opts.Profile()); err == nil {
		cand = th
	}
	bar := cand.BrandBar(Version, "Setup", l.W, a.opts.UTF8)
	lines := []string{
		cand.Dim.Render(fmt.Sprintf("Step %d of 6 · %s", w.step+1, steps[w.step])),
		"",
	}
	for i, o := range opts {
		lead := "  "
		style := cand.Text
		if i == w.cursor {
			lead, style = cand.Accent.Render("❯ "), cand.Selected
		}
		label := o
		if o == w.value() {
			label += "   (current)"
		}
		lines = append(lines, lead+style.Render(label))
	}
	lines = append(lines, "")
	lines = append(lines, w.preview(a, cand, steps[w.step])...)
	if w.err != "" {
		lines = append(lines, "", cand.Err.Render(w.err))
	}
	hint := "↑↓ move · enter continue · esc skip"
	if !w.firstRun {
		hint = "↑↓ move · enter choose · esc cancel"
	}

	b := shell.Box{Title: a.setupTitle(), Body: lines, Footer: hint}
	box := shell.Center(shell.Dialog(cand, shell.DialogWidth(b, max(l.BodyW-4, 20)), a.opts.UTF8, b), l.BodyW)
	top := max((l.BodyH-len(box))/2, 0)
	body := make([]string, 0, len(box)+top)
	for i := 0; i < top; i++ {
		body = append(body, "")
	}
	body = append(body, box...)

	rows := shell.Frame(cand, l, bar, nil, body)
	hints := shell.Hints(cand, l, []shell.Hint{
		shell.H("↑↓", "move"), shell.H("enter", "choose"), shell.H("esc", "skip"),
	})
	return rows + "\n" + hints
}

func (a *App) setupTitle() string {
	if a.setup != nil && a.setup.firstRun {
		return "Welcome to tsunagi"
	}
	return "Setup"
}

// preview draws the choice being highlighted as the interface would use it: a
// frame with the theme's real roles (accent, verified, warning, error, dim)
// and the icon colour applied to a tab row, so theme and icon colour each show
// a visible difference before it is saved.
func (w *setupWizard) preview(a *App, cand tui.Theme, step string) []string {
	icon := w.icon
	if w.step == 1 {
		icon = setupIconColors[w.cursor]
	}
	iset := w.icons
	if w.step == 2 {
		iset = setupIconSets[w.cursor]
	}
	ic := iconStyleFor(cand, icon)
	utf := a.opts.UTF8
	dot := "  "
	check := "verified"
	warn := "slow"
	fail := "no key"
	if utf {
		dot = "  "
	}
	tabGlyph := func(t Tab) string {
		if iset == "line" {
			return t.Icon()
		}
		return t.SolidIcon()
	}
	tabIcon := func(t Tab) string {
		g := tabGlyph(t)
		if iset == "badge" {
			return ic.Reverse(true).Render(" " + g + " ")
		}
		return ic.Render(g)
	}
	rows := []string{
		cand.Accent.Render("◆ tsunagi") + "   " + cand.Dim.Render("Home") + " " +
			cand.Dim.Render("›") + " " + cand.Text.Render("Providers"),
		"",
	}
	if utf {
		rows = append(rows,
			tabIcon(TabHome)+" "+cand.Dim.Render("Home")+"   "+
				tabIcon(TabPlan)+" "+cand.Text.Render("Plan")+"   "+
				tabIcon(TabProviders)+" "+cand.Dim.Render("Providers")+"   "+
				tabIcon(TabSettings)+" "+cand.Dim.Render("Settings"))
	} else {
		rows = append(rows, cand.Dim.Render("Home   Plan   Providers   Settings"))
	}
	// The icon colour shown large: a wide block and the icons on it, so
	// changing the colour is plain even though a glyph is one cell wide.
	sample := ic.Render("██████████") + " " + tabIcon(TabHome) + " " + tabIcon(TabPlan) + " " + tabIcon(TabProviders) + " " + tabIcon(TabUsage) + " " + tabIcon(TabStatus) + " " + tabIcon(TabSettings) + " " + ic.Render("██████████")
	if !utf {
		sample = ic.Render("##########") + " " + cand.Dim.Render("ascii terminal") + " " + ic.Render("##########")
	}
	rows = append(rows, sample)
	rows = append(rows,
		"",
		cand.Selected.Render("❯ mistral-large-latest")+"  "+cand.OK.Render(check)+dot+cand.Dim.Render("ready"),
		"  deepseek-v4-flash   "+cand.Warn.Render(warn)+dot+cand.Dim.Render("2.4s"),
		"  gpt-6-luna          "+cand.Err.Render(fail),
	)
	switch w.step {
	case 2:
		rows = append(rows, "", cand.Text.Render(step+": "+w.value()))
	case 3:
		rows = append(rows, "", cand.Text.Render(step+": "+w.value()))
	case 4, 5:
		state := "on"
		if w.cursor == 1 {
			state = "off"
		}
		rows = append(rows, "", cand.Text.Render(step+": "+state))
	}
	return rows
}
