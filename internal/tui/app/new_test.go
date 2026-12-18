package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

// fakeBackend is a scripted Backend for driving the workspace in tests.
type fakeBackend struct {
	snap      Snapshot
	models    map[string][]Model
	saved     []string
	keys      []savedKey
	refresh   map[string][]Model
	fixed     []string
	saveErr   error
	keyErr    error
	removeErr error
	refN      int
	removed   []string
	targets   [][]string
	testName  string
}

type savedKey struct{ provider, account, key string }

func (f *fakeBackend) Snapshot() Snapshot { return f.snap }

func (f *fakeBackend) SavePlan(targets []string) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.saved = append([]string{}, targets...)
	f.targets = append(f.targets, append([]string{}, targets...))
	return nil
}

func (f *fakeBackend) SaveKey(provider, account, key string) error {
	if f.keyErr != nil {
		return f.keyErr
	}
	f.keys = append(f.keys, savedKey{provider, account, key})
	return nil
}

func (f *fakeBackend) Models(provider string) []Model {
	if f.models == nil {
		return nil
	}
	return f.models[provider]
}

func (f *fakeBackend) Refresh(ctx context.Context, provider string) <-chan []Model {
	if f.refresh == nil {
		return nil
	}
	ch := make(chan []Model, 1)
	ch <- f.refresh[provider]
	close(ch)
	return ch
}

func (f *fakeBackend) NextAccount(provider string) string { return provider + ".2" }

func (f *fakeBackend) RemoveKeys(provider string) error {
	if f.removeErr != nil {
		return f.removeErr
	}
	f.removed = append(f.removed, provider)
	return nil
}

func (f *fakeBackend) Fix(check string) error {
	f.fixed = append(f.fixed, check)
	return nil
}

func newTestApp(t *testing.T, be Backend) *App {
	t.Helper()
	opts := tui.DefaultOptions()
	opts.W, opts.H = 120, 34
	opts.Anim = false
	m, err := New(opts, be)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// key sends one key press through the app.
func key(t *testing.T, a *App, k tea.KeyPressMsg) *App {
	t.Helper()
	nm, _ := a.Update(k)
	return nm.(*App)
}

func press(s string) tea.KeyPressMsg { return tea.KeyPressMsg{Text: s} }

// enter is the key a terminal sends for return: the code, not text, so a
// handler that checks the code is the one under test.
func enter() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyEnter} }

// saved returns a fake with one ready provider and a saved plan.
func saved() *fakeBackend {
	return &fakeBackend{
		snap: Snapshot{
			Version:     "test",
			ClaudePath:  "/usr/local/bin/claude",
			ConfigPath:  "/tmp/config.json",
			LaunchModel: "mistral/auto",
			Plan:        []string{"mistral/mistral-large-latest", "tokenharbor/deepseek-v4"},
			Providers: []Provider{
				{Name: "mistral", Title: "Mistral", Kind: "paid", Dialect: "openai-chat",
					Accounts: []Account{{Label: "default", Kind: "key", State: "ready"}}},
				{Name: "tokenharbor", Title: "Token Harbor", Kind: "free", Dialect: "anthropic",
					Accounts: []Account{{Label: "default", Kind: "key", State: "ready"}}},
				{Name: "groq", Title: "Groq", Kind: "paid", Dialect: "openai-chat"},
			},
			Checks: []Check{
				{Name: "claude", OK: true},
				{Name: "config", OK: true},
			},
		},
		models: map[string][]Model{
			"mistral":     {{ID: "mistral-large-latest", Verify: Verified}},
			"tokenharbor": {{ID: "deepseek-v4", Verify: Verified}},
		},
	}
}

// TestAlwaysLandsOnHome is the rule: a bare `tsunagi` opens on Home, saved
// plan or not, so nothing sits behind a tab nobody has found yet.
func TestAlwaysLandsOnHome(t *testing.T) {
	for _, plan := range [][]string{nil, {"mistral/mistral-large-latest"}} {
		be := saved()
		be.snap.Plan = plan
		if plan == nil {
			be.snap.LaunchModel = ""
		}
		m := newTestApp(t, be)
		if m.tab != TabHome {
			t.Errorf("plan=%v: first tab = %v, want home", plan, m.tab)
		}
		if got := m.Action(); got != None {
			t.Errorf("action = %v, want none", got)
		}
	}
}

func TestSavedPlanIsCarriedIntoTheWorkspace(t *testing.T) {
	m := newTestApp(t, saved())
	if got := m.planTargets; len(got) != 2 {
		t.Fatalf("plan = %v, want two targets", got)
	}
	m.setTab(TabPlan)
	if _, ok := m.page().(*planPage); !ok {
		t.Fatal("the plan tab did not build its page")
	}
}

func TestDigitKeysSwitchTabs(t *testing.T) {
	m := newTestApp(t, saved())
	for i, want := range TabList {
		m = key(t, m, press(string(rune('1'+i))))
		if m.tab != want {
			t.Fatalf("key %d landed on %v, want %v", i+1, m.tab, want)
		}
	}
}

func TestTabKeyCyclesTabs(t *testing.T) {
	m := newTestApp(t, saved())
	start := m.tab
	for range TabList {
		m = key(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	}
	if m.tab != start {
		t.Errorf("a full cycle ended on %v, want %v", m.tab, start)
	}
}

// TestReorderMovesTheRowYouAreCarrying is the flow the user asked for: pick a
// row up, carry it with j/k, drop it, and the order changes underneath.
func TestReorderMovesTheRowYouAreCarrying(t *testing.T) {
	m := newTestApp(t, saved())
	m.setTab(TabPlan)
	p := m.page().(*planPage)
	// cursor starts on the primary; move down to the fallback and grab it
	m = key(t, m, press("j"))
	if _, ok := p.table.Selected(); !ok {
		t.Fatal("nothing selected")
	}
	m = key(t, m, press(" "))
	if !p.table.Carried() {
		t.Fatal("space did not pick the row up")
	}
	m = key(t, m, press("k"))
	m = key(t, m, press(" "))
	if got := m.planTargets[0]; got != "tokenharbor/deepseek-v4" {
		t.Fatalf("plan = %v, want the fallback first", m.planTargets)
	}
	if !m.planDirty {
		t.Error("the plan was reordered but not marked as edited")
	}
}

func TestStartSavesThePlanAndAsksToLaunch(t *testing.T) {
	be := saved()
	m := newTestApp(t, be)
	m.setTab(TabPlan)
	p := m.page().(*planPage)
	p.table.Select("start")
	_, cmd := p.Update(enter())
	if cmd == nil {
		t.Fatal("enter on start produced no message")
	}
	next, _ := m.Update(cmd())
	m = next.(*App)
	if m.Action() != Start {
		t.Fatalf("action = %v, want start", m.Action())
	}
	if len(be.saved) != 2 || be.saved[0] != "mistral/mistral-large-latest" {
		t.Fatalf("saved plan = %v", be.saved)
	}
	if got := m.Targets(); len(got) != 2 {
		t.Fatalf("targets = %v", got)
	}
}

func TestStartRefusesAnEmptyPlan(t *testing.T) {
	be := saved()
	be.snap.Plan = nil
	be.snap.LaunchModel = ""
	m := newTestApp(t, be)
	m.setTab(TabPlan)
	nm, _ := m.Update(startMsg{})
	m = nm.(*App)
	if m.Action() != None {
		t.Fatal("an empty plan started a session")
	}
	if !strings.Contains(m.err, "empty") {
		t.Errorf("err = %q, want a message about the empty plan", m.err)
	}
}

func TestRemoveCannotDropThePrimary(t *testing.T) {
	m := newTestApp(t, saved())
	m.setTab(TabPlan)
	p := m.page().(*planPage)
	p.table.Select("mistral/mistral-large-latest")
	m = key(t, m, press("d"))
	if len(m.planTargets) != 2 {
		t.Fatalf("the primary was removed: %v", m.planTargets)
	}
	if p.err == "" {
		t.Error("removing the primary gave no explanation")
	}
	p.table.Select("tokenharbor/deepseek-v4")
	m = key(t, m, press("d"))
	if len(m.planTargets) != 1 {
		t.Fatalf("the fallback was kept: %v", m.planTargets)
	}
}

func TestProviderPaneAddsAKeyAndRefreshes(t *testing.T) {
	be := saved()
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	m = key(t, m, press("l")) // into the detail pane
	if m.page().(*providersPage).focus != 1 {
		t.Fatal("l did not move focus into the detail pane")
	}
	m = key(t, m, press("a"))
	if m.page().(*providersPage).form == nil {
		t.Fatal("a did not open the key form")
	}
	for _, r := range "sk-test-123" {
		m = key(t, m, tea.KeyPressMsg{Code: r, Text: string(r)}) // as textinput sees typing
	}
	m = key(t, m, enter())
	if len(be.keys) != 1 || be.keys[0].key != "sk-test-123" {
		t.Fatalf("keys = %+v", be.keys)
	}
	if be.keys[0].account != "mistral.2" {
		t.Errorf("account = %q, want the second account", be.keys[0].account)
	}
	if m.page().(*providersPage).form != nil {
		t.Error("the form stayed open after a successful save")
	}
}

func TestProviderPaneReportsABadKey(t *testing.T) {
	be := saved()
	be.keyErr = errors.New("this key looks like openai, not mistral")
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	m = key(t, m, press("l"))
	m = key(t, m, press("a"))
	m = key(t, m, press("x"))
	m = key(t, m, enter())
	p := m.page().(*providersPage)
	if p.form == nil || p.form.err == "" {
		t.Fatal("a rejected key closed the form instead of explaining itself")
	}
	if !strings.Contains(p.form.err, "openai") {
		t.Errorf("err = %q", p.form.err)
	}
}

func TestStatusPageFixesASelectedCheck(t *testing.T) {
	be := saved()
	be.snap.Checks = []Check{{Name: "config", OK: false, Detail: "bad json", Fix: "repair"}}
	m := newTestApp(t, be)
	m.setTab(TabStatus)
	nm, _ := m.Update(enter())
	m = nm.(*App)
	if len(be.fixed) != 1 || be.fixed[0] != "config" {
		t.Fatalf("fixed = %v", be.fixed)
	}
}

func TestEveryTabFitsEveryTerminal(t *testing.T) {
	widths := []int{24, 30, 40, 50, 60, 80, 100, 140, 200}
	heights := []int{6, 8, 10, 12, 16, 20, 24, 30, 40, 60}
	for _, tab := range TabList {
		for _, w := range widths {
			for _, h := range heights {
				opts := tui.DefaultOptions()
				opts.W, opts.H, opts.Anim = w, h, false
				m, err := New(opts, saved())
				if err != nil {
					t.Fatal(err)
				}
				nm, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
				m = nm.(*App)
				m.setTab(tab)
				out := m.View().Content
				lines := strings.Split(out, "\n")
				if len(lines) > h {
					t.Errorf("%s %dx%d: %d rows", tab.Label(), w, h, len(lines))
				}
				for i, ln := range lines {
					if n := tui.WidthOf(ln); n > w {
						t.Errorf("%s %dx%d: row %d is %d cells: %q", tab.Label(), w, h, i, n, ln)
					}
				}
			}
		}
	}
}

// TestEnterArrivesAsCodeOrText guards the bug that made every start key do
// nothing in a real terminal: some senders deliver return as "\r" text, and a
// letter check running first swallowed it.
func TestEnterArrivesAsCodeOrText(t *testing.T) {
	for name, k := range map[string]tea.KeyPressMsg{
		"code": {Code: tea.KeyEnter},
		"cr":   {Text: "\r"},
		"lf":   {Text: "\n"},
	} {
		if !isSubmit(k) {
			t.Errorf("%s: isSubmit said no", name)
		}
		be := saved()
		m := newTestApp(t, be)
		m.setTab(TabPlan)
		p := m.page().(*planPage)
		p.table.Select("start")
		nm, cmd := m.Update(k)
		if cmd == nil {
			t.Fatalf("%s: enter on start produced no command", name)
		}
		nm, _ = nm.(*App).Update(cmd())
		if nm.(*App).Action() != Start {
			t.Errorf("%s: enter on start did not ask for a launch", name)
		}
	}
	// a named key that carries text must not answer for a letter
	if isRune(tea.KeyPressMsg{Code: tea.KeyEnter, Text: "\r"}, 'l') {
		t.Error(`isRune answered for "l" on a return key`)
	}
}

// TestRolesFollowPositionNotMemory is the bug the capture showed: after a
// move, the top row still said "fallback 1" because its role had been stored.
func TestRolesFollowPositionNotMemory(t *testing.T) {
	be := saved()
	m := newTestApp(t, be)
	m.setTab(TabPlan)
	p := m.page().(*planPage)
	row := func(id string) string {
		for _, n := range p.table.Nodes {
			if n.ID == id {
				return n.Cells[4].Text
			}
		}
		return ""
	}
	if got := row("mistral/mistral-large-latest"); got != "primary" {
		t.Fatalf("head role = %q, want primary", got)
	}
	p.table.Select("mistral/mistral-large-latest")
	if !p.table.Shift(1) {
		t.Fatal("shift refused")
	}
	p.roles()
	if got := row("tokenharbor/deepseek-v4"); got != "primary" {
		t.Errorf("new head role = %q, want primary", got)
	}
	if got := row("mistral/mistral-large-latest"); got != "fallback 1" {
		t.Errorf("moved row role = %q, want fallback 1", got)
	}
}

// TestDroppingDoesNotEatTheNextKey guards the sequence a real drop uses:
// space, space, then k. The second space ends grab mode, and the k right
// after it must move the cursor, not get swallowed by a held row.
func TestDroppingDoesNotEatTheNextKey(t *testing.T) {
	be := saved()
	m := newTestApp(t, be)
	m.setTab(TabPlan)
	p := m.page().(*planPage)
	m = key(t, m, press("j"))
	m = key(t, m, press(" ")) // grab
	m = key(t, m, press("k")) // carry up
	m = key(t, m, press(" ")) // drop
	if p.table.Carried() {
		t.Fatal("the row is still carried after the drop space")
	}
	if got := m.planTargets[0]; got != "tokenharbor/deepseek-v4" {
		t.Fatalf("plan = %v, want the carried row first", m.planTargets)
	}
	m = key(t, m, press("k")) // a fresh key must move
	n, ok := p.table.Selected()
	if !ok || n.ID != "tokenharbor/deepseek-v4" {
		t.Fatalf("after drop, k selected %q (ok=%v), want the top row", n.ID, ok)
	}
}

// TestEnterStartsEvenMidCarry covers the gesture that left a session running
// tsunagi instead of Claude Code: grab a row, press enter, expect a launch.
func TestEnterStartsEvenMidCarry(t *testing.T) {
	be := saved()
	m := newTestApp(t, be)
	m.setTab(TabPlan)
	p := m.page().(*planPage)
	m = key(t, m, press("j"))
	m = key(t, m, press(" "))
	if !p.table.Carried() {
		t.Fatal("nothing was carried")
	}
	nm, cmd := m.Update(enter())
	if cmd == nil {
		t.Fatal("enter mid-carry produced no command")
	}
	nm, _ = nm.(*App).Update(cmd())
	if nm.(*App).Action() != Start {
		t.Error("enter mid-carry did not start the session")
	}
}

// TestQQuitsFromEveryPage keeps a session from being un-quittable: the user
// needs one key that always leaves, whatever the page is doing.
func TestQQuitsFromEveryPage(t *testing.T) {
	for _, tab := range TabList {
		be := saved()
		m := newTestApp(t, be)
		m.setTab(tab)
		nm, cmd := m.Update(press("q"))
		if cmd == nil {
			t.Errorf("%s: q produced no command", tab.Label())
			continue
		}
		if _, quit := cmd().(tea.QuitMsg); !quit {
			t.Errorf("%s: q did not ask the program to quit", tab.Label())
		}
		_ = nm
	}
}

// TestProviderEnterOpensAndLetterLFocuses is the flow the e2e kept failing:
// enter opens the highlighted provider, then l must move the focus into its
// detail pane, and a must open the key form for it.
func TestProviderEnterOpensAndLetterLFocuses(t *testing.T) {
	be := saved()
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	p := m.page().(*providersPage)
	target := p.list.Nodes[len(p.list.Nodes)-1].ID
	for _, n := range p.list.Nodes {
		if n.ID == "tokenharbor" {
			target = "tokenharbor"
		}
	}
	p.list.Select(target)
	nm, _ := m.Update(enter())
	m = nm.(*App)
	p = m.page().(*providersPage)
	if p.provider != target || p.focus != 1 {
		t.Fatalf("enter: provider=%q focus=%d, want %q and focus 1", p.provider, p.focus, target)
	}
	nm, _ = m.Update(press("l"))
	m = nm.(*App)
	p = m.page().(*providersPage)
	nm, _ = m.Update(press("a"))
	m = nm.(*App)
	p = m.page().(*providersPage)
	if p.form == nil {
		t.Fatalf("a did not open a key form (provider=%q focus=%d)", p.provider, p.focus)
	}
}

// TestCatalogueRefreshRebuildsPages covers the upgrade path: an install with
// no catalogue at all gets its model lists from a background refresh, and the
// pages show them without a restart.
type catBackend struct{ *fakeBackend }

func (c catBackend) SyncCatalog(context.Context) <-chan error {
	ch := make(chan error, 1)
	ch <- nil
	close(ch)
	return ch
}

func TestCatalogueRefreshRebuildsPages(t *testing.T) {
	opts := tui.DefaultOptions()
	opts.W, opts.H, opts.Anim = 120, 34, false
	m, err := New(opts, catBackend{saved()})
	if err != nil {
		t.Fatal(err)
	}
	cmd := m.Init()
	if cmd == nil {
		t.Fatal("Init produced no command, so nothing would ever refresh")
	}
	msg := cmd()
	if _, ok := msg.(catalogMsg); !ok {
		t.Fatalf("Init's message = %T, want catalogMsg", msg)
	}
	nm, _ := m.Update(msg)
	if nm.(*App).pages[TabHome] == nil {
		t.Error("the home page was not rebuilt after a catalogue refresh")
	}
}

// TestRefreshKeyWorksFromTheList is why refresh felt dead: r did nothing
// unless the focus had been moved into the detail pane first.
func TestRefreshKeyWorksFromTheList(t *testing.T) {
	be := saved()
	be.refresh = map[string][]Model{"mistral": {{ID: "m1", Verify: Verified}}}
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	p := m.page().(*providersPage)
	if p.focus != 0 {
		t.Fatalf("focus = %d, want the list", p.focus)
	}
	nm, cmd := m.Update(press("r"))
	p = nm.(*App).page().(*providersPage)
	if cmd == nil {
		t.Fatal("r produced no command from the provider list")
	}
	if !p.refreshing || p.refCh == nil {
		t.Fatal("the page did not record a running refresh")
	}
	msg := cmd()
	if _, ok := msg.(modelsMsg); !ok {
		t.Fatalf("first refresh message = %T, want modelsMsg", msg)
	}
}

// TestRefreshChannelIsDrained covers the streaming refresh: the app must keep
// reading the channel, or the list would freeze at its first answer.
func TestRefreshChannelIsDrained(t *testing.T) {
	be := saved()
	be.models = nil
	be.refresh = map[string][]Model{"mistral": {{ID: "m1", Verify: Verified}}}
	opts := tui.DefaultOptions()
	opts.W, opts.H, opts.Anim = 120, 34, false
	m, err := New(opts, be)
	if err != nil {
		t.Fatal(err)
	}
	m.setTab(TabProviders)
	nm, cmd := m.Update(press("r"))
	m = nm.(*App)
	if cmd == nil {
		t.Fatal("r produced no command")
	}
	msg := cmd()
	nm, next := m.Update(msg)
	m = nm.(*App)
	if _, ok := msg.(modelsMsg); !ok {
		t.Fatalf("first answer = %T", msg)
	}
	// the page still holds the channel, so the next answer is requested
	p := m.page().(*providersPage)
	if p.refCh == nil && next == nil {
		t.Error("the page dropped the refresh channel after one answer")
	}
}

// TestRemovingProviderConfirmsAndDeletesEveryKey is the rule: removing a
// provider removes all of its keys, and it asks first because that is not
// recoverable.
func TestRemovingProviderConfirmsAndDeletesEveryKey(t *testing.T) {
	be := saved()
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	p := m.page().(*providersPage)
	p.focus = 1
	p.list.Select("mistral")
	p.provider = "mistral"
	p.buildDetail()

	// d alone only asks
	m = key(t, m, press("d"))
	p = m.page().(*providersPage)
	if p.remove == nil {
		t.Fatal("d removed without asking")
	}
	if len(be.removed) != 0 {
		t.Fatal("the key was deleted before confirmation")
	}
	if !strings.Contains(p.Body(), "Remove Mistral?") {
		t.Fatalf("the question is missing:\n%s", p.Body())
	}

	// n keeps it
	m = key(t, m, press("n"))
	p = m.page().(*providersPage)
	if p.remove != nil || len(be.removed) != 0 {
		t.Fatal("n removed the key or kept the prompt")
	}

	// y removes every account of that provider
	m = key(t, m, press("d"))
	m = key(t, m, press("y"))
	p = m.page().(*providersPage)
	if len(be.removed) != 1 || be.removed[0] != "mistral" {
		t.Fatalf("removed = %v, want mistral once", be.removed)
	}
	if p.remove != nil {
		t.Error("the prompt stayed open after removing")
	}
}

// TestRemoveKeepsTypingAwayFromTabs keeps y/n from also jumping tabs.
func TestRemoveKeepsTypingAwayFromTabs(t *testing.T) {
	be := saved()
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	p := m.page().(*providersPage)
	p.focus = 1
	p.list.Select("mistral")
	p.provider = "mistral"
	m = key(t, m, press("d"))
	before := m.tab
	m = key(t, m, press("2"))
	if m.tab != before {
		t.Error("a digit switched tabs while the removal prompt was open")
	}
}
