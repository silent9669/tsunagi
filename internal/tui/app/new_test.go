package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
	"github.com/silent9669/tsunagi/internal/tui/shell"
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
	saveUIErr error
	refN      int
	removed   []string
	keyless   map[string]bool // providers chosen to be used with no key
	opened    []string        // links opened in the browser
	uiSaved   []UISettings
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
	// A real backend also takes the provider's targets out of the saved plan
	// and clears its accounts; mirror that so the UI tests see the same world.
	var kept []string
	for _, t := range f.snap.Plan {
		if strings.HasPrefix(t, provider+"/") {
			continue
		}
		kept = append(kept, t)
	}
	f.snap.Plan = kept
	for i := range f.snap.Providers {
		if f.snap.Providers[i].Name == provider {
			f.snap.Providers[i].Accounts = nil
		}
	}
	return nil
}

func (f *fakeBackend) UseWithoutKey(provider string, on bool) error {
	if f.keyless == nil {
		f.keyless = map[string]bool{}
	}
	f.keyless[provider] = on
	for i := range f.snap.Providers {
		if f.snap.Providers[i].Name == provider && f.snap.Providers[i].Keyless {
			f.snap.Providers[i].Accounts = []Account{{Label: "default", Kind: "keyless", State: "ready"}}
		}
	}
	return nil
}

func (f *fakeBackend) OpenURL(url string) error {
	f.opened = append(f.opened, url)
	return nil
}

func (f *fakeBackend) Fix(check string) error {
	f.fixed = append(f.fixed, check)
	return nil
}

func (f *fakeBackend) ReplacePlanTarget(from string, to []string) error {
	var kept []string
	for _, t := range f.snap.Plan {
		if t == from {
			kept = append(kept, to...)
			continue
		}
		kept = append(kept, t)
	}
	f.snap.Plan = kept
	return nil
}

func (f *fakeBackend) SaveUI(s UISettings) error {
	if f.saveUIErr != nil {
		return f.saveUIErr
	}
	f.uiSaved = append(f.uiSaved, s)
	f.snap.UI = s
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
			UI: UISettings{Theme: "colour", IconColor: "accent", Anim: false, Intro: true, Onboarded: true},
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
	// Home is the only place a session starts, and its cursor is on Start.
	if m.tab != TabHome {
		t.Fatalf("tab = %v, want home", m.tab)
	}
	_, cmd := m.Update(enter())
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

// TestPlanCanBeEmptied is the rule: any target can go, primary included, and
// Start simply has nothing to run until one comes back.
func TestPlanCanBeEmptied(t *testing.T) {
	be := saved()
	m := newTestApp(t, be)
	m.setTab(TabPlan)
	p := m.page().(*planPage)
	p.table.Select("mistral/mistral-large-latest")
	m = key(t, m, press("d"))
	if len(m.planTargets) != 1 || m.planTargets[0] != "tokenharbor/deepseek-v4" {
		t.Fatalf("after removing the primary: %v", m.planTargets)
	}
	p.table.Select("tokenharbor/deepseek-v4")
	m = key(t, m, press("d"))
	if len(m.planTargets) != 0 {
		t.Fatalf("plan = %v, want empty", m.planTargets)
	}
	// Home has no Start row to press; it offers the plan instead.
	m.setTab(TabHome)
	home := m.page().(*homePage)
	if _, ok := home.table.Selected(); ok {
		if n, _ := home.table.Selected(); n.ID == "start" {
			t.Fatal("Home still offers Start on an empty plan")
		}
	}
	if got := m.page().Body(); !strings.Contains(got, "Open Plan") {
		t.Errorf("empty Home does not point at the plan:\n%s", got)
	}
}

func TestProviderAddsAKeyAndRefreshes(t *testing.T) {
	be := saved()
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	m = key(t, m, enter()) // opens the provider's page
	if !m.page().(*providersPage).inDetail {
		t.Fatal("enter did not open the provider page")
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

func TestProviderReportsABadKey(t *testing.T) {
	be := saved()
	be.keyErr = errors.New("this key looks like openai, not mistral")
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	m = key(t, m, enter())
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

// TestPlanNeverStarts: start belongs to the dashboard, so enter in Plan must
// not launch a session, mid-carry or not.
func TestPlanNeverStarts(t *testing.T) {
	be := saved()
	m := newTestApp(t, be)
	m.setTab(TabPlan)
	p := m.page().(*planPage)
	m = key(t, m, press("j"))
	m = key(t, m, press(" "))
	if !p.table.Carried() {
		t.Fatal("nothing was carried")
	}
	for _, k := range []tea.KeyPressMsg{enter(), press(" ")} {
		nm, cmd := m.Update(k)
		m = nm.(*App)
		if m.Action() == Start {
			t.Fatal("the plan tab started a session")
		}
		if cmd != nil {
			if _, ok := cmd().(startMsg); ok {
				t.Fatal("the plan tab asked to start a session")
			}
		}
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

// TestProviderEnterOpensAndFetches is the flow the user asked for: enter on
// a provider opens its page and starts fetching its models without another
// key.
func TestProviderEnterOpensAndFetches(t *testing.T) {
	be := saved()
	be.models = nil
	be.refresh = map[string][]Model{"tokenharbor": {{ID: "deepseek-v4", Verify: Verified}}}
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	p := m.page().(*providersPage)
	p.list.Select("tokenharbor")
	nm, cmd := m.Update(enter())
	m = nm.(*App)
	p = m.page().(*providersPage)
	if !p.inDetail || p.provider != "tokenharbor" {
		t.Fatalf("enter: inDetail=%v provider=%q, want the tokenharbor page", p.inDetail, p.provider)
	}
	if cmd == nil || !p.refreshing {
		t.Fatal("opening the provider did not start a fetch")
	}
	if msg := cmd(); msg == nil {
		t.Fatal("the fetch command produced no message")
	}
	// escape goes back to the list, not out of the app
	nm, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = nm.(*App)
	if p := m.page().(*providersPage); p.inDetail {
		t.Error("escape did not return to the provider list")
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

// TestRefreshKeyOnProviderPage: r re-checks the provider shown.
func TestRefreshKeyOnProviderPage(t *testing.T) {
	be := saved()
	be.refresh = map[string][]Model{"mistral": {{ID: "m1", Verify: Verified}}}
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	m = key(t, m, enter())
	p := m.page().(*providersPage)
	if !p.inDetail {
		t.Fatal("enter did not open a provider")
	}
	nm, cmd := m.Update(press("r"))
	p = nm.(*App).page().(*providersPage)
	if cmd == nil {
		t.Fatal("r produced no command")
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
	m = key(t, m, enter())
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
	p.list.Select("mistral")
	nm, _ := m.Update(enter())
	m = nm.(*App)
	p = m.page().(*providersPage)

	// d alone only asks
	m = key(t, m, press("d"))
	p = m.page().(*providersPage)
	if p.remove == nil {
		t.Fatal("d removed without asking")
	}
	if len(be.removed) != 0 {
		t.Fatal("the key was deleted before confirmation")
	}
	if !strings.Contains(p.Body(), "Remove key for Mistral?") {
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
	p.list.Select("mistral")
	m = key(t, m, enter())
	m = key(t, m, press("d"))
	before := m.tab
	m = key(t, m, press("2"))
	if m.tab != before {
		t.Error("a digit switched tabs while the removal prompt was open")
	}
}

// TestHomeStartsOnTheStartRow: opening Home puts the cursor on Start, so one
// enter launches the session on the saved plan.
func TestHomeStartsOnTheStartRow(t *testing.T) {
	m := newTestApp(t, saved())
	h := m.page().(*homePage)
	n, ok := h.table.Selected()
	if !ok || n.ID != "start" {
		t.Fatalf("home cursor = %q (ok=%v), want start", n.ID, ok)
	}
	if !strings.Contains(h.Body(), "Start Claude Code") {
		t.Fatalf("home body has no start row:\n%s", h.Body())
	}
}

// TestHomeShowsPlanEdits: the dashboard reflects the plan as it is being
// edited, not the plan last saved.
func TestHomeShowsPlanEdits(t *testing.T) {
	m := newTestApp(t, saved())
	m.setTab(TabPlan)
	p := m.page().(*planPage)
	p.table.Select("mistral/mistral-large-latest")
	m = key(t, m, press("d"))
	m.setTab(TabHome)
	h := m.page().(*homePage)
	body := h.Body()
	if strings.Contains(body, "mistral-large-latest") {
		t.Errorf("home still lists the removed target:\n%s", body)
	}
	if !strings.Contains(body, "deepseek-v4") {
		t.Errorf("home lost the remaining target:\n%s", body)
	}
}

// TestAddTargetDialogAddsAModel walks the dialog the user asked for:
// provider first, then its models, and the model lands in the plan.
func TestAddTargetDialogAddsAModel(t *testing.T) {
	be := saved()
	be.models["tokenharbor"] = append(be.models["tokenharbor"], Model{ID: "deepseek-v5", Verify: Verified})
	m := newTestApp(t, be)
	m.setTab(TabPlan)
	m = key(t, m, press("a"))
	p := m.page().(*planPage)
	if p.add == nil {
		t.Fatal("a did not open the add-target dialog")
	}
	if !strings.Contains(p.Body(), "Add target") {
		t.Fatalf("dialog title missing:\n%s", p.Body())
	}
	for _, r := range "token" { // the dialog's field is always focused
		m = key(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	p = m.page().(*planPage)
	if n, ok := p.add.list.Selected(); !ok || n.ID != "p:tokenharbor" {
		t.Fatalf("filtered provider = %q (ok=%v), want tokenharbor", n.ID, ok)
	}
	nm, _ := m.Update(enter())
	m = nm.(*App)
	p = m.page().(*planPage)
	if p.add == nil || p.add.step != 1 {
		t.Fatal("enter did not move to the provider's models")
	}
	for _, r := range "v5" {
		m = key(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	nm, _ = m.Update(enter())
	m = nm.(*App)
	p = m.page().(*planPage)
	if p.add != nil {
		t.Fatal("choosing a model left the dialog open")
	}
	if got := m.planTargets[len(m.planTargets)-1]; got != "tokenharbor/deepseek-v5" {
		t.Fatalf("added %q, want tokenharbor/deepseek-v5", got)
	}
	if !m.planDirty {
		t.Error("adding a target did not mark the plan edited")
	}
}

// TestAddTargetDialogStepsBack: escape goes model list -> provider list ->
// closed, and typing reaches the field rather than switching tabs.
func TestAddTargetDialogStepsBack(t *testing.T) {
	m := newTestApp(t, saved())
	m.setTab(TabPlan)
	m = key(t, m, press("a"))
	m = key(t, m, enter()) // into tokenharbor/mistral models
	p := m.page().(*planPage)
	if p.add == nil || p.add.step != 1 {
		t.Fatal("dialog did not reach the model step")
	}
	m = key(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	p = m.page().(*planPage)
	if p.add == nil || p.add.step != 0 {
		t.Fatal("escape did not go back to providers")
	}
	before := m.tab
	m = key(t, m, press("2")) // a digit types, it does not switch tabs
	if m.tab != before {
		t.Fatal("a digit switched tabs from inside the dialog")
	}
	m = key(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.page().(*planPage).add != nil {
		t.Fatal("a second escape did not close the dialog")
	}
}

// TestAddTargetRefusesADuplicate keeps the plan free of repeated targets.
func TestAddTargetRefusesADuplicate(t *testing.T) {
	m := newTestApp(t, saved())
	m.setTab(TabPlan)
	p := m.page().(*planPage)
	p.add = newAddDialog(m, p.l)
	p.add.step = 1
	p.add.provider = "mistral"
	p.add.models = []Model{{ID: "mistral-large-latest", Verify: Verified}}
	p.add.buildModels()
	nm, _ := m.Update(enter())
	m = nm.(*App)
	p = m.page().(*planPage)
	if p.add == nil || p.add.err != "already in the plan" {
		t.Fatalf("duplicate add: dialog=%v err=%q", p.add != nil, func() string {
			if p.add != nil {
				return p.add.err
			}
			return ""
		}())
	}
	if len(m.planTargets) != 2 {
		t.Errorf("plan grew to %v", m.planTargets)
	}
}

// TestProviderSearchFilters is the missing `/`: type to narrow the provider
// list, enter opens, escape clears.
func TestProviderSearchFilters(t *testing.T) {
	m := newTestApp(t, saved())
	m.setTab(TabProviders)
	m = key(t, m, press("/"))
	p := m.page().(*providersPage)
	if !p.searching {
		t.Fatal("/ did not open the provider search")
	}
	for _, r := range "token" {
		m = key(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	p = m.page().(*providersPage)
	if n, ok := p.list.Selected(); !ok || n.ID != "tokenharbor" {
		t.Fatalf("filtered provider = %q (ok=%v), want tokenharbor", n.ID, ok)
	}
	if strings.Contains(p.Body(), "Mistral") {
		t.Errorf("the filter kept Mistral:\n%s", p.Body())
	}
	nm, _ := m.Update(enter())
	m = nm.(*App)
	p = m.page().(*providersPage)
	if !p.inDetail || p.provider != "tokenharbor" {
		t.Fatalf("enter from search: inDetail=%v provider=%q", p.inDetail, p.provider)
	}
	if p.searching {
		t.Error("opening a provider left the search field active")
	}
}

// TestProviderPageHasOneColumn: the provider page is the main column only,
// with the list replaced by the detail view.
func TestProviderPageHasOneColumn(t *testing.T) {
	m := newTestApp(t, saved())
	m.setTab(TabProviders)
	list := m.page().Body()
	if !strings.Contains(list, "READY") {
		t.Fatalf("list body missing groups:\n%s", list)
	}
	m = key(t, m, enter())
	detail := m.page().(*providersPage).Body()
	for _, want := range []string{"KEYS", "MODELS", "Refresh models"} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail body missing %q:\n%s", want, detail)
		}
	}
	if strings.Contains(detail, "READY\n") {
		t.Errorf("detail body still draws the provider list:\n%s", detail)
	}
}

// TestTabsCarryIcons: the sidebar has the solid glyph set by default on a
// UTF-8 terminal, the thin line set when chosen, the badge style draws a
// glyph in a filled block, and an ASCII terminal gets no icons.
func TestTabsCarryIcons(t *testing.T) {
	m := newTestApp(t, saved())
	out := m.View().Content
	for _, glyph := range []string{"⌂", "☰", "⬢", "▦", "✓", "⚙"} {
		if !strings.Contains(out, glyph) {
			t.Errorf("sidebar is missing the solid icon %q:\n%s", glyph, out)
		}
	}
	if strings.Contains(out, "🏠") || strings.Contains(out, "📋") {
		t.Errorf("the sidebar still draws emoji:\n%s", out)
	}
	be := saved()
	be.snap.UI.Icons = "line"
	m2 := newTestApp(t, be)
	out2 := m2.View().Content
	for _, glyph := range []string{"⌂", "≡", "◈", "▤", "✓", "⚙"} {
		if !strings.Contains(out2, glyph) {
			t.Errorf("sidebar is missing the line icon %q:\n%s", glyph, out2)
		}
	}
	be2 := saved()
	be2.snap.UI.Icons = "badge"
	m3 := newTestApp(t, be2)
	if !strings.Contains(m3.View().Content, " ☰ ") {
		t.Errorf("the badge style did not widen the icon:\n%s", m3.View().Content)
	}
	opts := tui.DefaultOptions()
	opts.W, opts.H, opts.Anim, opts.UTF8 = 120, 34, false, false
	m4, err := New(opts, saved())
	if err != nil {
		t.Fatal(err)
	}
	if got := m4.View().Content; strings.Contains(got, "⌂") || strings.Contains(got, "☰") {
		t.Error("an ASCII terminal was given a UTF-8 icon")
	}
}

// TestDialogsFitEveryTerminal keeps the boxes inside small screens: the same
// 9x11 sweep, with the add dialog and the key form open.
func TestDialogsFitEveryTerminal(t *testing.T) {
	widths := []int{24, 30, 40, 50, 60, 80, 100, 140}
	heights := []int{6, 8, 10, 12, 16, 20, 24, 30}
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
			m.setTab(TabPlan)
			m = key(t, m, press("a"))
			if got := m.View().Content; !fits(got, w, h) {
				t.Errorf("add dialog %dx%d overflows:\n%s", w, h, got)
			}
			m = key(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
			m.setTab(TabProviders)
			m = key(t, m, enter())
			m = key(t, m, press("a"))
			if got := m.View().Content; !fits(got, w, h) {
				t.Errorf("key form %dx%d overflows:\n%s", w, h, got)
			}
			m = key(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
			m = key(t, m, press("d"))
			if got := m.View().Content; !fits(got, w, h) {
				t.Errorf("remove prompt %dx%d overflows:\n%s", w, h, got)
			}
		}
	}
}

func fits(out string, w, h int) bool {
	lines := strings.Split(out, "\n")
	if len(lines) > h {
		return false
	}
	for _, l := range lines {
		if tui.WidthOf(l) > w {
			return false
		}
	}
	return true
}

// TestAddTargetRowWorks: the visible row is the same action as the key.
func TestAddTargetRowWorks(t *testing.T) {
	m := newTestApp(t, saved())
	m.setTab(TabPlan)
	p := m.page().(*planPage)
	p.table.Select("add")
	nm, _ := m.Update(enter())
	m = nm.(*App)
	if m.page().(*planPage).add == nil {
		t.Fatal("enter on + Add target did nothing")
	}
}

// TestPlanOffersNoStart: the dashboard owns starting, so the plan has no
// start row and says nothing about launching.
func TestPlanOffersNoStart(t *testing.T) {
	m := newTestApp(t, saved())
	m.setTab(TabPlan)
	p := m.page().(*planPage)
	for _, n := range p.table.Nodes {
		if n.ID == "start" {
			t.Fatal("the plan has a start row")
		}
	}
	if strings.Contains(p.Body(), "Start session") {
		t.Errorf("the plan mentions starting:\n%s", p.Body())
	}
}

// TestPasteIntoKeyForm: a clipboard paste arrives as tea.PasteMsg, not key
// presses. It must land in the key field or pasting a key does nothing.
func TestPasteIntoKeyForm(t *testing.T) {
	be := saved()
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	m = key(t, m, enter())
	m = key(t, m, press("a"))
	if m.page().(*providersPage).form == nil {
		t.Fatal("a did not open the key form")
	}
	nm, _ := m.Update(tea.PasteMsg{Content: "sk-or-v1-pasted-key"})
	m = nm.(*App)
	if got := m.page().(*providersPage).form.Value(); got != "sk-or-v1-pasted-key" {
		t.Fatalf("value after paste = %q", got)
	}
	nm, _ = m.Update(enter())
	m = nm.(*App)
	if len(be.keys) != 1 || be.keys[0].key != "sk-or-v1-pasted-key" {
		t.Fatalf("saved keys = %+v", be.keys)
	}
}

// TestPasteIntoFilters: search fields accept a paste too.
func TestPasteIntoFilters(t *testing.T) {
	m := newTestApp(t, saved())
	m.setTab(TabProviders)
	m = key(t, m, press("/"))
	nm, _ := m.Update(tea.PasteMsg{Content: "token"})
	m = nm.(*App)
	p := m.page().(*providersPage)
	if n, ok := p.list.Selected(); !ok || n.ID != "tokenharbor" {
		t.Fatalf("provider search after paste = %q (ok=%v)", n.ID, ok)
	}
	// dialog filter
	m.setTab(TabPlan)
	m = key(t, m, press("a"))
	nm, _ = m.Update(tea.PasteMsg{Content: "token"})
	m = nm.(*App)
	p2 := m.page().(*planPage)
	if n, ok := p2.add.list.Selected(); !ok || n.ID != "p:tokenharbor" {
		t.Fatalf("dialog filter after paste = %q (ok=%v)", n.ID, ok)
	}
}

// TestRemovingProviderDropsItsPlanTargets: removing a provider's keys also
// takes its targets out of the plan.
func TestRemovingProviderDropsItsPlanTargets(t *testing.T) {
	be := saved()
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	p := m.page().(*providersPage)
	p.list.Select("mistral")
	m = key(t, m, enter())
	m = key(t, m, press("d"))
	m = key(t, m, press("y"))
	if len(be.removed) != 1 {
		t.Fatalf("removed = %v", be.removed)
	}
	if len(m.planTargets) != 1 || m.planTargets[0] != "tokenharbor/deepseek-v4" {
		t.Fatalf("plan after removing mistral = %v", m.planTargets)
	}
	// Plan and Home pages show the cleaned plan too.
	m.setTab(TabPlan)
	if strings.Contains(m.page().Body(), "mistral-large-latest") {
		t.Errorf("plan still lists the removed provider:\n%s", m.page().Body())
	}
	m.setTab(TabHome)
	if strings.Contains(m.page().Body(), "mistral-large-latest") {
		t.Errorf("home still lists the removed provider:\n%s", m.page().Body())
	}
}

// TestFirstRunSetupChoosesThemeIconAnim walks the first-run wizard: each
// enter picks the highlighted value, and the last one saves and continues.
func TestFirstRunSetupChoosesThemeIconAnim(t *testing.T) {
	be := saved()
	be.snap.UI.Onboarded = false
	m := newTestApp(t, be)
	if m.setup == nil {
		t.Fatal("a first run did not open setup")
	}
	if !strings.Contains(m.View().Content, "Welcome to tsunagi") {
		t.Fatalf("setup screen missing:\n%s", m.View().Content)
	}
	// step 0: theme; current colour, move to amber
	m = key(t, m, press("j"))
	m = key(t, m, enter())
	if m.setup == nil || m.setup.step != 1 {
		t.Fatalf("after theme, setup=%v", m.setup)
	}
	// step 1: icon colour; current accent, move to green
	m = key(t, m, press("j"))
	m = key(t, m, enter())
	if m.setup == nil || m.setup.step != 2 {
		t.Fatalf("after icon colour, setup=%v", m.setup)
	}
	// step 2: icons; current solid, move to line
	if !strings.Contains(m.View().Content, "Step 3 of 6 · Icons") {
		t.Errorf("step 3 is not the icon set:\n%s", m.View().Content)
	}
	m = key(t, m, press("j"))
	m = key(t, m, enter())
	if m.setup == nil || m.setup.step != 3 {
		t.Fatalf("after icons, setup=%v", m.setup)
	}
	// step 3: spacing; current comfortable, move to compact
	if !strings.Contains(m.View().Content, "Step 4 of 6 · Spacing") {
		t.Errorf("step 4 is not spacing:\n%s", m.View().Content)
	}
	m = key(t, m, press("j"))
	m = key(t, m, enter())
	if m.setup == nil || m.setup.step != 4 {
		t.Fatalf("after spacing, setup=%v", m.setup)
	}
	// step 4: animation; current off (cursor 1), move to on
	m = key(t, m, press("k"))
	m = key(t, m, enter())
	if m.setup == nil || m.setup.step != 5 {
		t.Fatalf("after animation, setup=%v", m.setup)
	}
	if !strings.Contains(m.View().Content, "Step 6 of 6") || !strings.Contains(m.View().Content, "Boot intro") {
		t.Errorf("the last step does not name the boot intro:\n%s", m.View().Content)
	}
	// step 5: boot intro; current on (cursor 0), move to off
	m = key(t, m, press("j"))
	m = key(t, m, enter())
	if m.setup != nil {
		t.Fatal("setup did not close after the last step")
	}
	if len(be.uiSaved) != 1 {
		t.Fatalf("saved UI = %+v", be.uiSaved)
	}
	got := be.uiSaved[0]
	if got.Theme != "amber" || got.IconColor != "green" || got.Icons != "line" || got.Spacing != "compact" ||
		!got.Anim || got.Intro || !got.Onboarded {
		t.Fatalf("saved UI = %+v, want amber/green/line/compact/animation on/intro off/onboarded", got)
	}
	if m.tab != TabHome {
		t.Errorf("after setup tab = %v, want home", m.tab)
	}
	if m.theme.Name != "amber" {
		t.Errorf("theme = %q, want amber", m.theme.Name)
	}
}

// TestSetupCancelDoesNotSave: reopening setup from Settings and leaving it
// with escape keeps the old settings.
func TestSetupCancelDoesNotSave(t *testing.T) {
	be := saved()
	m := newTestApp(t, be)
	m.setTab(TabSettings)
	s := m.page().(*settingsPage)
	s.table.Select("setup")
	nm, _ := m.Update(enter())
	m = nm.(*App)
	if m.setup == nil {
		t.Fatal("Run setup again did not open setup")
	}
	m = key(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.setup != nil {
		t.Fatal("escape did not close setup")
	}
	if len(be.uiSaved) != 0 {
		t.Errorf("cancel saved settings: %+v", be.uiSaved)
	}
}

// TestSettingsShowsAppearanceAndAbout: the page reports the current choices.
func TestSettingsShowsAppearanceAndAbout(t *testing.T) {
	m := newTestApp(t, saved())
	m.setTab(TabSettings)
	body := m.page().Body()
	for _, want := range []string{"theme  colour", "icon color  accent", "Run setup again", "Check for updates", "version  " + Version} {
		if !strings.Contains(body, want) {
			t.Errorf("settings missing %q:\n%s", want, body)
		}
	}
}

type updateBackend struct {
	*fakeBackend
	reply string
}

func (u updateBackend) CheckUpdate(ctx context.Context) <-chan string {
	ch := make(chan string, 1)
	ch <- u.reply
	close(ch)
	return ch
}

// TestSettingsCheckForUpdates: selecting the update row asks the backend and
// shows its answer.
func TestSettingsCheckForUpdates(t *testing.T) {
	be := updateBackend{fakeBackend: saved(), reply: "v9.9.9 is available: brew upgrade --cask tsunagi"}
	opts := tui.DefaultOptions()
	opts.W, opts.H, opts.Anim = 120, 34, false
	m, err := New(opts, be)
	if err != nil {
		t.Fatal(err)
	}
	m.setTab(TabSettings)
	s := m.page().(*settingsPage)
	s.table.Select("update")
	nm, cmd := m.Update(enter())
	m = nm.(*App)
	if cmd == nil {
		t.Fatal("update check produced no command")
	}
	nm, _ = m.Update(cmd())
	m = nm.(*App)
	if body := m.page().Body(); !strings.Contains(body, "v9.9.9 is available") {
		t.Errorf("update result missing:\n%s", body)
	}
}

// TestIconColorNamesMapToThemeRoles checks every offered icon colour resolves.
func TestIconColorNamesMapToThemeRoles(t *testing.T) {
	m := newTestApp(t, saved())
	for _, name := range setupIconColors {
		if got := iconStyleFor(m.theme, name).Render("x"); got == "" {
			t.Errorf("%s rendered empty", name)
		}
	}
}

// TestIntroPlaysAndAnyKeySkips: the boot screen shows on an animated
// terminal and a keypress leaves it straight away.
func TestIntroPlaysAndAnyKeySkips(t *testing.T) {
	opts := tui.DefaultOptions()
	opts.W, opts.H, opts.Anim = 120, 34, true
	m, err := New(opts, saved())
	if err != nil {
		t.Fatal(err)
	}
	if !m.intro {
		t.Fatal("an animated launch did not start the intro")
	}
	if !strings.Contains(m.View().Content, "█") {
		t.Errorf("intro has no wordmark:\n%s", m.View().Content)
	}
	m = key(t, m, press("j"))
	if m.intro {
		t.Fatal("a keypress did not skip the intro")
	}
	if m.tab != TabHome {
		t.Errorf("after skipping intro tab = %v, want home", m.tab)
	}
}

// TestIntroFinishesOnItsOwn: the ticks end the intro without a keypress.
func TestIntroFinishesOnItsOwn(t *testing.T) {
	opts := tui.DefaultOptions()
	opts.W, opts.H, opts.Anim = 120, 34, true
	m, err := New(opts, saved())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < introTicks; i++ {
		nm, _ := m.Update(introTickMsg{})
		m = nm.(*App)
	}
	if m.intro {
		t.Fatal("the intro never ended")
	}
}

// TestIntroEndsOnAFirstRun: the setup wizard is pending at the same time as
// the intro on a first launch, and the intro tick must not be swallowed.
func TestIntroEndsOnAFirstRun(t *testing.T) {
	be := saved()
	be.snap.UI.Onboarded = false
	opts := tui.DefaultOptions()
	opts.W, opts.H, opts.Anim = 120, 34, true
	m, err := New(opts, be)
	if err != nil {
		t.Fatal(err)
	}
	if !m.intro || m.setup == nil {
		t.Fatal("first run with animation should have both intro and setup")
	}
	nm, cmd := m.Update(introTickMsg{})
	m = nm.(*App)
	if cmd == nil {
		t.Fatal("an intro tick should schedule the next one")
	}
	for i := 0; i < introTicks; i++ {
		nm, _ := m.Update(introTickMsg{})
		m = nm.(*App)
	}
	if m.intro {
		t.Fatal("the intro never ended while setup was pending")
	}
	if m.setup == nil {
		t.Fatal("the intro ending closed setup")
	}
}

// TestPlanRowOpensItsProviderForModelChange: enter on a plan row opens that
// target's provider and model list, and picking another model replaces the
// row instead of adding a second one.
func TestPlanRowOpensItsProviderForModelChange(t *testing.T) {
	be := saved()
	be.models["tokenharbor"] = []Model{
		{ID: "deepseek-v4", Verify: Verified},
		{ID: "deepseek-v5", Verify: Verified},
	}
	m := newTestApp(t, be)
	m.setTab(TabPlan)
	p := m.page().(*planPage)
	p.table.Select("tokenharbor/deepseek-v4")
	nm, cmd := m.Update(enter())
	m = nm.(*App)
	p = m.page().(*planPage)
	if p.add == nil {
		t.Fatal("enter on a plan row opened nothing")
	}
	if p.add.edit != "tokenharbor/deepseek-v4" || p.add.step != 1 || p.add.provider != "tokenharbor" {
		t.Fatalf("dialog: edit=%q step=%d provider=%q", p.add.edit, p.add.step, p.add.provider)
	}
	if !strings.Contains(p.Body(), "Change model") {
		t.Errorf("edit dialog has the add title:\n%s", p.Body())
	}
	_ = cmd
	p.add.list.Select("m:deepseek-v5")
	nm, _ = m.Update(enter())
	m = nm.(*App)
	p = m.page().(*planPage)
	if len(m.planTargets) != 2 {
		t.Fatalf("plan = %v, want the row replaced, not added", m.planTargets)
	}
	if m.planTargets[1] != "tokenharbor/deepseek-v5" {
		t.Fatalf("plan = %v, want the second row changed in place", m.planTargets)
	}
	if p.add != nil {
		t.Error("the dialog stayed open after the change")
	}
	if !m.planDirty {
		t.Error("the plan was not marked edited")
	}
}

// TestProviderBadgeCountsKeyedProviders: a local server has no key, so it must
// not inflate the Providers badge.
func TestProviderBadgeCountsKeyedProviders(t *testing.T) {
	be := saved()
	be.snap.Providers = append(be.snap.Providers, Provider{
		Name: "ollama", Title: "Ollama", Kind: "local",
		Accounts: []Account{{Label: "local", Kind: "local", State: "ready"}},
	})
	m := newTestApp(t, be)
	for _, tb := range m.tabs() {
		if tb.Label == "Providers" {
			if tb.Badge != "2" {
				t.Errorf("providers badge = %q, want 2 (mistral, tokenharbor)", tb.Badge)
			}
			return
		}
	}
	t.Fatal("no Providers tab")
}

// TestProviderPageSaysHowFarTheCheckHasGot is the screen half of the fix
// for a list that never finishes verifying: the MODELS heading says how many
// models are checked, how many were never asked and how many are waiting,
// instead of leaving every unchecked row reading as a failure.
func TestProviderPageSaysHowFarTheCheckHasGot(t *testing.T) {
	be := saved()
	var ms []Model
	for i := 0; i < 101; i++ {
		id := fmt.Sprintf("model-%03d", i)
		switch {
		case i < 20:
			ms = append(ms, Model{ID: id, Verify: Verified})
		case i < 24:
			ms = append(ms, Model{ID: id, Verify: Blocked})
		case i < 28:
			ms = append(ms, Model{ID: id, Verify: Transient, Retry: time.Now().Add(45 * time.Minute)})
		default:
			ms = append(ms, Model{ID: id})
		}
	}
	be.models["tokenharbor"] = ms
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	m.page().(*providersPage).list.Select("tokenharbor")
	m = key(t, m, enter())
	body := m.page().Body()
	if !strings.Contains(body, "24 of 101 checked, 73 not checked yet, 4 waiting") {
		t.Fatalf("the heading does not say how far the check has got:\n%s", body)
	}
	// a transient row says when it is asked again, so it does not read as a
	// failure; any other row keeps the provider's words
	retry := time.Now().Add(45 * time.Minute)
	if got := modelNote(Model{Verify: Transient, Note: "rate limited", Retry: retry}); got != "asked again after "+retry.Format("15:04") {
		t.Errorf("a rate-limited row = %q, want when it is asked again", got)
	}
	if got := modelNote(Model{Verify: Blocked, Note: "not on this tier"}); got != "not on this tier" {
		t.Errorf("a blocked row = %q, want the provider's words", got)
	}
	if got := modelProgress([]Model{{Verify: Verified}, {Verify: Verified}}); got != "all 2 checked" {
		t.Errorf("a finished list = %q, want all 2 checked", got)
	}
	if got := modelProgress(nil); got != "" {
		t.Errorf("an empty list = %q, want nothing", got)
	}
}

// slowBackend is a backend whose refresh answers only when the test says so,
// so a test can leave the page while a sweep is still running.
type slowBackend struct {
	*fakeBackend
	ctx       context.Context
	cancelled chan struct{}
}

func (s *slowBackend) Refresh(ctx context.Context, _ string) <-chan []Model {
	s.ctx = ctx
	ch := make(chan []Model, 1)
	go func() {
		<-ctx.Done()
		close(s.cancelled)
		close(ch)
	}()
	return ch
}

// TestLeavingTheProviderPageStopsItsSweep is the gap the audit found: every
// refresh was given context.Background, so leaving the page, or pressing r
// again, left the old sweep spending requests nobody read.
func TestLeavingTheProviderPageStopsItsSweep(t *testing.T) {
	be := &slowBackend{fakeBackend: saved(), cancelled: make(chan struct{})}
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	m = key(t, m, enter())
	if be.ctx == nil {
		t.Fatal("opening the provider did not start a sweep")
	}
	m = key(t, m, tea.KeyPressMsg{Code: tea.KeyEscape}) // back to the list
	select {
	case <-be.cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("leaving the provider page did not cancel its sweep")
	}
	// pressing r again replaces the sweep rather than running beside it
	be.cancelled = make(chan struct{})
	m = key(t, m, enter())
	first := be.ctx
	m = key(t, m, press("r"))
	if be.ctx == first {
		t.Fatal("a second refresh reused the first sweep's context")
	}
	select {
	case <-be.cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("a second refresh did not cancel the first sweep")
	}
}

// TestClosingTheAddDialogStopsItsFetch: the same rule for the target dialog.
func TestClosingTheAddDialogStopsItsFetch(t *testing.T) {
	be := saved()
	be.models = nil
	be.refresh = nil
	sl := &slowBackend{fakeBackend: be, cancelled: make(chan struct{})}
	m := newTestApp(t, sl)
	m.setTab(TabPlan)
	m = key(t, m, press("a"))
	m = key(t, m, enter()) // into a provider with no known models: it fetches
	if sl.ctx == nil {
		t.Fatal("the dialog did not start a fetch")
	}
	m = key(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	m = key(t, m, tea.KeyPressMsg{Code: tea.KeyEscape}) // closes the dialog
	select {
	case <-sl.cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("closing the dialog did not cancel its fetch")
	}
}

// TestEscapeFromAnEditClosesTheDialog is the flow defect in the brief: from
// a plan row there is no provider list to go back to, so one escape must
// close the dialog.
func TestEscapeFromAnEditClosesTheDialog(t *testing.T) {
	m := newTestApp(t, saved())
	m.setTab(TabPlan)
	m = key(t, m, enter()) // the row opens the change-model dialog
	if m.page().(*planPage).add == nil {
		t.Fatal("enter on a plan row opened nothing")
	}
	m = key(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.page().(*planPage).add != nil {
		t.Fatal("one escape did not close the change-model dialog")
	}
	// adding still steps back: model list, then provider list, then closed
	m = key(t, m, press("a"))
	m = key(t, m, enter())
	m = key(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	p := m.page().(*planPage)
	if p.add == nil || p.add.step != 0 {
		t.Fatal("escape from the add dialog's model list did not go back to the providers")
	}
}

// TestDialogIsAsWideAsWhatItShows is the dialog defect in the brief: the
// box was a fixed width, so a long model name and its note were cut while
// the terminal had room. A dialog is now measured from its content, and
// nothing in it draws past its border.
func TestDialogIsAsWideAsWhatItShows(t *testing.T) {
	const longID = "deepseek-v4-1-flash-1017-ultrafast-extended-context-version"
	const note = "this model is not available to this key"
	be := saved()
	be.models["tokenharbor"] = []Model{{ID: longID, Verify: Blocked, Note: note}, {ID: "deepseek-v4", Verify: Verified}}
	for _, wh := range [][2]int{{40, 24}, {60, 24}, {80, 24}, {120, 34}, {160, 40}} {
		w, h := wh[0], wh[1]
		opts := tui.DefaultOptions()
		opts.W, opts.H, opts.Anim = w, h, false
		m, err := New(opts, be)
		if err != nil {
			t.Fatal(err)
		}
		nm, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		m = nm.(*App)
		m.setTab(TabPlan)
		m.page().(*planPage).table.Select("tokenharbor/deepseek-v4")
		m = key(t, m, enter())
		view := m.View().Content
		if !fits(view, w, h) {
			t.Errorf("%dx%d: the dialog does not fit the screen:\n%s", w, h, plain(view))
		}
		// Where the body has room for the name and the state column, the
		// name is shown whole. (The border, the padding and the gaps take
		// 12 cells; the state column takes 11.)
		body := m.page().(*planPage).l.BodyW
		if body >= len(longID)+11+12 && !strings.Contains(plain(view), longID) {
			t.Errorf("%dx%d: the model name is cut though the body is %d cells:\n%s", w, h, body, plain(view))
		}
	}
}

// plain removes colour escapes so a test can read the cells a view draws.
func plain(s string) string {
	var b strings.Builder
	esc := false
	for _, r := range s {
		switch {
		case r == '\x1b':
			esc = true
		case esc && (r == 'm' || r == 'K'):
			esc = false
		case !esc:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// TestRemovePromptAnswersOnlyTheKeysItNames: the prompt says "y remove ·
// n keep · esc cancel", so y removes, n and escape keep, and any other key
// leaves the question open.
func TestRemovePromptAnswersOnlyTheKeysItNames(t *testing.T) {
	for _, c := range []struct {
		name string
		key  tea.KeyPressMsg
		want int // removed providers after the key
		open bool
	}{
		{"y removes", press("y"), 1, false},
		{"Y removes", press("Y"), 1, false},
		{"n keeps", press("n"), 0, false},
		{"escape keeps", tea.KeyPressMsg{Code: tea.KeyEscape}, 0, false},
		{"j leaves it open", press("j"), 0, true},
		{"enter leaves it open", enter(), 0, true},
	} {
		be := saved()
		m := newTestApp(t, be)
		m.setTab(TabProviders)
		m.page().(*providersPage).list.Select("mistral")
		m = key(t, m, enter())
		m = key(t, m, press("d"))
		m = key(t, m, c.key)
		p := m.page().(*providersPage)
		if len(be.removed) != c.want || (p.remove != nil) != c.open {
			t.Errorf("%s: removed %v, prompt open %v; want %d removed, open %v", c.name, be.removed, p.remove != nil, c.want, c.open)
		}
	}
}

// TestAddDialogSaysWhenEveryModelIsTaken: with every model of the provider
// already in the plan, the dialog says so before a row is chosen, instead
// of leaving a choice that can only answer "already in the plan". Editing
// a row is not blocked by this: the row being changed is the one to pick.
func TestAddDialogSaysWhenEveryModelIsTaken(t *testing.T) {
	be := saved()
	be.models["mistral"] = []Model{{ID: "mistral-large-latest", Verify: Verified}}
	be.models["tokenharbor"] = []Model{{ID: "deepseek-v4", Verify: Verified}, {ID: "deepseek-v5", Verify: Verified}}

	m := newTestApp(t, be)
	m.setTab(TabPlan)
	p := m.page().(*planPage)
	p.add = newAddDialog(m, p.l)
	p.add.step, p.add.provider = 1, "mistral"
	p.add.models = be.models["mistral"]
	p.add.buildModels()
	if !strings.Contains(p.addView(), "Every model of this provider is already in the plan.") {
		t.Errorf("the add dialog does not say that every model is taken:\n%s", p.addView())
	}
	// a provider with a model left to add says nothing of the kind
	p.add.provider, p.add.models = "tokenharbor", be.models["tokenharbor"]
	p.add.buildModels()
	if strings.Contains(p.addView(), "Every model of this provider") {
		t.Errorf("the dialog says every model is taken when deepseek-v5 is free:\n%s", p.addView())
	}
	// editing a row whose provider's models are all in the plan is not a
	// dead end: the list is offered without that message
	p.add = newEditDialog(m, p.l, "tokenharbor/deepseek-v4")
	if strings.Contains(p.addView(), "Every model of this provider") {
		t.Errorf("the change-model dialog reports a dead end:\n%s", p.addView())
	}
}

// groupOf is the heading a provider is listed under on the Providers page.
func groupOf(t *testing.T, m *App, name string) string {
	t.Helper()
	heading := ""
	for _, n := range m.page().(*providersPage).list.Nodes {
		if n.Kind == shell.NodeHead {
			heading = n.ID
		}
		if n.ID == name {
			return heading
		}
	}
	t.Fatalf("%s is not in the provider list", name)
	return ""
}

// TestAnAnsweringLocalServerIsReady: a local server that is up can serve a
// request, so it belongs with the ready providers. It used to be left out
// of READY whatever its state, which hid a server the plan could run on.
// One that is not answering is listed under LOCAL.
func TestAnAnsweringLocalServerIsReady(t *testing.T) {
	be := saved()
	be.snap.Providers = append(be.snap.Providers,
		Provider{Name: "ollama", Title: "Ollama", Kind: "local",
			Accounts: []Account{{Label: "local", Kind: "local", State: "ready"}}},
		Provider{Name: "lmstudio", Title: "LM Studio", Kind: "local",
			Accounts: []Account{{Label: "local", Kind: "local", State: "none"}}},
	)
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	if got := groupOf(t, m, "ollama"); got != "READY" {
		t.Errorf("an answering local server is under %s, want READY", got)
	}
	if got := groupOf(t, m, "lmstudio"); got != "LOCAL" {
		t.Errorf("a local server that is not answering is under %s, want LOCAL", got)
	}
	// The keyed providers are still in READY, and the badge still counts
	// only providers that hold a key.
	for _, name := range []string{"mistral", "tokenharbor"} {
		if got := groupOf(t, m, name); got != "READY" {
			t.Errorf("%s is under %s, want READY", name, got)
		}
	}
}

// keylessProviderRow is a provider whose free models answer with no key,
// before the user has chosen to use it that way.
func keylessProviderRow() Provider {
	return Provider{Name: "kilo", Title: "Kilo", Kind: "free", Dialect: "anthropic", Keyless: true,
		LoginURL: "https://app.kilo.ai",
		Accounts: []Account{{Label: "default", Kind: "keyless", State: "none", Detail: "not set up · no key needed"}}}
}

// TestAKeylessProviderIsUsedOnlyByChoice: the router can reach a keyless
// provider with no key, but the workspace does not offer it until the user
// chooses that on its page. Until then it is not ready and is not offered
// as a plan target; its page says what the choice means.
func TestAKeylessProviderIsUsedOnlyByChoice(t *testing.T) {
	be := saved()
	be.snap.Providers = append(be.snap.Providers, keylessProviderRow())
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	p := m.page().(*providersPage)
	if groupOf(t, m, "kilo") != "FREE" {
		t.Fatalf("before the choice, Kilo is under %s, want FREE (not ready)", groupOf(t, m, "kilo"))
	}

	// its page: the guide and the action
	p.list.Select("kilo")
	m = key(t, m, enter())
	body := m.page().Body()
	for _, want := range []string{"Not used yet", "rate limited per address", "Use with no key"} {
		if !strings.Contains(body, want) {
			t.Errorf("Kilo's page lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Add a key") && !strings.Contains(body, "Use with no key") {
		t.Errorf("Kilo's page offers a key but not the choice to use none:\n%s", body)
	}

	// not offered as a target before the choice
	m.setTab(TabPlan)
	m = key(t, m, press("a"))
	if n, ok := m.page().(*planPage).add.list.Selected(); ok && n.ID == "p:kilo" {
		t.Fatal("Kilo was offered as a target before the user chose to use it")
	}
	if nodes := m.page().(*planPage).add.list.Nodes; len(nodes) > 0 {
		for _, n := range nodes {
			if n.ID == "p:kilo" {
				t.Fatal("Kilo is in the add dialog's provider list before the choice")
			}
		}
	}
	m = key(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})

	// the user chooses it
	m.setTab(TabProviders)
	p = m.page().(*providersPage)
	p.list.Select("kilo")
	m = key(t, m, enter())
	p = m.page().(*providersPage)
	p.det.Select("usekeyless")
	m = key(t, m, enter())
	if !be.keyless["kilo"] {
		t.Fatal("choosing to use Kilo with no key did not record the choice")
	}
	if !be.snap.Providers[3].Ready() {
		t.Fatalf("Kilo is not ready after the choice: %+v", be.snap.Providers[3])
	}
	// choosing it shows a dialog with the sign-in link and how to check again
	if p = m.page().(*providersPage); p.info == nil {
		t.Fatal("choosing to use Kilo with no key showed no dialog")
	}
	dial := plain(m.page().Body())
	for _, want := range []string{"Use without a key", "https://app.kilo.ai", "Sign in there, then press r"} {
		if !strings.Contains(dial, want) {
			t.Errorf("the dialog lacks %q:\n%s", want, dial)
		}
	}
	// o opens the sign-in page from the dialog
	m = key(t, m, press("o"))
	if len(be.opened) != 1 || be.opened[0] != "https://app.kilo.ai" {
		t.Fatalf("opened = %v, want the sign-in page", be.opened)
	}
	m = key(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if p = m.page().(*providersPage); p.info != nil {
		t.Fatal("escape did not close the dialog")
	}
	if body := m.page().Body(); !strings.Contains(body, "Stop using without a key") {
		t.Errorf("after the choice the page does not offer the way back:\n%s", body)
	}

	// and it is offered as a target
	m.setTab(TabPlan)
	m = key(t, m, press("a"))
	found := false
	for _, n := range m.page().(*planPage).add.list.Nodes {
		if n.ID == "p:kilo" {
			found = true
		}
	}
	if !found {
		t.Fatal("Kilo is still not offered as a target after the choice")
	}
}

// TestTheIntroCanBeTurnedOffAlone is why the intro has its own switch:
// it stops playing while animation stays on, where before the only way to
// skip it was to turn every animation off.
func TestTheIntroCanBeTurnedOffAlone(t *testing.T) {
	be := saved()
	be.snap.UI.Anim = true
	be.snap.UI.Intro = false
	opts := tui.DefaultOptions()
	opts.W, opts.H, opts.Anim = 120, 34, true // the terminal allows animation
	m, err := New(opts, be)
	if err != nil {
		t.Fatal(err)
	}
	if m.intro {
		t.Fatal("the intro started although it is turned off")
	}
	if m.tab != TabHome || m.page() == nil {
		t.Fatal("with no intro the workspace did not open on Home")
	}
	// animation itself is untouched: the setting the session uses is still on
	if !m.settings().Anim {
		t.Error("turning the intro off also turned animation off")
	}

	// Settings shows the setting
	be2 := saved()
	be2.snap.UI.Anim, be2.snap.UI.Intro = true, false
	m2 := newTestApp(t, be2)
	m2.setTab(TabSettings)
	if body := m2.page().Body(); !strings.Contains(body, "boot intro  off") || !strings.Contains(body, "animation  on") {
		t.Errorf("Settings does not show the two switches apart:\n%s", body)
	}
}

// TestTheWholeSetupWizardFollowsTheTheme: changing the theme in the wizard
// redraws the whole screen in it, not only the little preview box. Before,
// the wizard chrome stayed in the old theme until setup finished.
func TestTheWholeSetupWizardFollowsTheTheme(t *testing.T) {
	be := saved()
	be.snap.UI.Onboarded = false
	be.snap.UI.Theme = "colour"
	opts := tui.DefaultOptions()
	opts.W, opts.H, opts.Anim = 100, 30, false
	m, err := New(opts, be)
	if err != nil {
		t.Fatal(err)
	}
	if m.setup == nil || m.setup.step != 0 {
		t.Fatal("setup did not open on the theme step")
	}
	cand, err := tui.NewTheme("amber", opts.Profile())
	if err != nil {
		t.Fatal(err)
	}
	want := cand.Accent.Render("◆ tsunagi")
	if strings.Contains(m.View().Content, want) {
		t.Fatal("the wizard already draws in amber before it is chosen")
	}
	m = key(t, m, press("j")) // highlight amber
	if got := m.View().Content; !strings.Contains(got, want) {
		t.Errorf("the wizard chrome did not follow the highlighted theme:\n%s", plain(got))
	}
	// Choosing it and moving to the next step keeps the new theme.
	m = key(t, m, enter())
	if m.setup == nil || m.setup.step != 1 {
		t.Fatal("enter did not move past the theme step")
	}
	if got := m.View().Content; !strings.Contains(got, want) {
		t.Errorf("the next step went back to the old theme:\n%s", plain(got))
	}
}

// TestRanksFollowPositionAfterReorder: after a row is moved, both its rank
// number and its role are derived from where it now sits. The rank cell
// used to keep the old number, so a moved row read "2 primary" above
// "1 fallback 1".
func TestRanksFollowPositionAfterReorder(t *testing.T) {
	m := newTestApp(t, saved())
	m.setTab(TabPlan)
	p := m.page().(*planPage)
	cell := func(id string, c int) string {
		for _, n := range p.table.Nodes {
			if n.ID == id {
				return n.Cells[c].Text
			}
		}
		return ""
	}
	// grab the fallback, carry it to the top, drop it
	m = key(t, m, press("j"))
	m = key(t, m, press(" "))
	m = key(t, m, press("k"))
	m = key(t, m, press(" "))
	top, second := "tokenharbor/deepseek-v4", "mistral/mistral-large-latest"
	if got := m.planTargets[0]; got != top {
		t.Fatalf("plan order = %v, want the carried row first", m.planTargets)
	}
	if got := cell(top, 0); got != "1" {
		t.Errorf("top row rank = %q, want 1", got)
	}
	if got := cell(top, 4); got != "primary" {
		t.Errorf("top row role = %q, want primary", got)
	}
	if got := cell(second, 0); got != "2" {
		t.Errorf("second row rank = %q, want 2", got)
	}
	if got := cell(second, 4); got != "fallback 1" {
		t.Errorf("second row role = %q, want fallback 1", got)
	}
	// the same after J/K has swapped them back
	m = key(t, m, press("J"))
	if got := cell(top, 0); got != "2" || cell(top, 4) != "fallback 1" {
		t.Errorf("after swap the moved row = rank %q role %q, want 2/fallback 1", cell(top, 0), cell(top, 4))
	}
	if got := cell(second, 0); got != "1" || cell(second, 4) != "primary" {
		t.Errorf("after swap the other row = rank %q role %q, want 1/primary", cell(second, 0), cell(second, 4))
	}
}

// TestSettingsShowsIconsAndSpacing: the two new appearance choices are on
// the Settings page, and comfortable spacing is what the pages are drawn in.
func TestSettingsShowsIconsAndSpacing(t *testing.T) {
	m := newTestApp(t, saved())
	m.setTab(TabSettings)
	body := m.page().Body()
	for _, want := range []string{"icons  solid", "spacing  comfortable"} {
		if !strings.Contains(body, want) {
			t.Errorf("settings missing %q:\n%s", want, body)
		}
	}
	if !m.theme.Spaced {
		t.Error("the default spacing is not applied to the theme")
	}
	be := saved()
	be.snap.UI.Spacing = "compact"
	be.snap.UI.Icons = "line"
	m2 := newTestApp(t, be)
	if m2.theme.Spaced {
		t.Error("compact spacing left the theme spaced")
	}
	if got := m2.View().Content; !strings.Contains(got, "◈") || strings.Contains(got, "⬢") {
		t.Errorf("the line icon set did not replace the solid one:\n%s", got)
	}
}

// TestProviderPageShowsTheSignInLink: a provider whose models answer "sign
// in" shows the provider's sign-in link, says that r checks again, and
// offers an action that opens the page.
func TestProviderPageShowsTheSignInLink(t *testing.T) {
	be := saved()
	be.snap.Providers = append(be.snap.Providers, Provider{
		Name: "kilo", Title: "Kilo Gateway", Kind: "free", Dialect: "anthropic",
		Keyless: true, LoginURL: "https://app.kilo.ai",
		Accounts: []Account{{Label: "default", Kind: "keyless", State: "ready"}},
	})
	be.models["kilo"] = []Model{
		{ID: "kilo-auto/free", Verify: Verified},
		{ID: "kilo-auto/brilliant", Verify: SignIn, Note: "You need to sign in to use this model"},
	}
	m := newTestApp(t, be)
	m.setTab(TabProviders)
	m.page().(*providersPage).list.Select("kilo")
	m = key(t, m, enter())
	body := m.page().Body()
	for _, want := range []string{
		"Sign in at https://app.kilo.ai, then press r to check again.",
		"Open sign-in page",
		"1 need sign-in",
		"sign in",
	} {
		if !strings.Contains(plain(body), want) {
			t.Errorf("Kilo's page lacks %q:\n%s", want, plain(body))
		}
	}
	// the action opens the page in the browser
	p := m.page().(*providersPage)
	if !p.det.Select("login") {
		t.Fatal("the sign-in action is not selectable")
	}
	nm, _ := m.Update(enter())
	m = nm.(*App)
	if len(be.opened) != 1 || be.opened[0] != "https://app.kilo.ai" {
		t.Fatalf("opened = %v, want the sign-in page", be.opened)
	}
}
