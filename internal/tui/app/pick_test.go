package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

func pickBackend() *fakeBackend {
	return &fakeBackend{
		snap: snapBase(),
		pickRows: []PickRow{
			{Name: "zai/glm-5.3", Label: "zai/glm-5.3", Prov: "zai", State: StateReady, Used: 3},
			{Name: "kimi-code/k3.1-pro", Label: "kimi-code/k3.1-pro", Prov: "kimi-code", State: StateNoKey, Used: 2},
		},
		pickStubs: []ProviderStub{
			{Name: "zai", Label: "Z.ai", Kind: "paid", Ready: true},
			{Name: "kimi-code", Label: "Kimi Code", Kind: "plan"},
			{Name: "openrouter", Label: "OpenRouter", Kind: "free"},
		},
	}
}

// pickSetup drives a fresh App onto the picker screen.
func pickSetup(t *testing.T, be *fakeBackend) (*App, *pickScreen) {
	t.Helper()
	m := newTestApp(t, be, false)
	p := newPickScreen(m)
	m.setScreen(p)
	return m, p
}

func TestPickStartsWithProvidersNotAnthropic(t *testing.T) {
	_, p := pickSetup(t, pickBackend())
	if p.mode != pickProviders {
		t.Fatalf("initial mode = %v, want providers", p.mode)
	}
	v := viewText(p)
	for _, want := range []string{"READY", "Z.ai", "Kimi Code", "OpenRouter", "no key"} {
		if !strings.Contains(v, want) {
			t.Fatalf("provider picker missing %q:\n%s", want, v)
		}
	}
	for _, unwanted := range []string{"Claude (your subscription)", "zai/glm-5.3", "kimi-code/k3.1-pro"} {
		if strings.Contains(v, unwanted) {
			t.Fatalf("provider-first picker shows %q:\n%s", unwanted, v)
		}
	}
}

func TestPickSearchFiltersProviders(t *testing.T) {
	_, p := pickSetup(t, pickBackend())
	p.in.SetValue("kimi")
	p.rebuild()
	v := viewText(p)
	if !strings.Contains(v, "Kimi Code") || strings.Contains(v, "Z.ai") {
		t.Fatalf("search did not filter providers:\n%s", v)
	}
}

func TestPickReadyProviderThenModel(t *testing.T) {
	m, _ := pickSetup(t, pickBackend())
	send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	p := m.scr.(*pickScreen)
	if p.mode != pickModels || p.provider != "zai" {
		t.Fatalf("provider choice mode/provider = %v/%q", p.mode, p.provider)
	}
	first, _ := p.list.Selected()
	if first.Value != "m:zai/glm-5.3" {
		t.Fatalf("first zai model = %q", first.Value)
	}
	if strings.Contains(viewText(p), "zai/glm-5.3") {
		t.Fatalf("provider-scoped list repeats the provider prefix:\n%s", viewText(p))
	}
	if got := strings.Join(p.crumbs(), " › "); got != "Providers › Z.ai" {
		t.Fatalf("crumbs = %q", got)
	}
	send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if _, ok := m.scr.(*chainScreen); !ok {
		t.Fatalf("model enter did not open the chain screen, got %T", m.scr)
	}
}

func TestPickMostRecentlyUsedFirstWithinProvider(t *testing.T) {
	be := pickBackend()
	be.pickRows = append(be.pickRows, PickRow{Name: "zai/glm-5.4", Label: "zai/glm-5.4", Prov: "zai", State: StateReady, Used: 4})
	_, p := pickSetup(t, be)
	p.showProvider("zai")
	first, _ := p.list.Selected()
	if first.Value != "m:zai/glm-5.4" {
		t.Fatalf("expected most-recently-used first, got %q", first.Value)
	}
}

func TestChainFallbacksGroupAndLeadWithOtherProviders(t *testing.T) {
	be := pickBackend()
	be.pickRows = []PickRow{
		{Name: "zai/glm-5.3", Label: "zai/glm-5.3", Prov: "zai", Used: 9},
		{Name: "zai/glm-5.4", Label: "zai/glm-5.4", Prov: "zai", Used: 8},
		{Name: "kimi-code/k3.1-pro", Label: "kimi-code/k3.1-pro", Prov: "kimi-code", Used: 1},
	}
	be.pickStubs = []ProviderStub{
		{Name: "zai", Label: "Z.ai"},
		{Name: "kimi-code", Label: "Kimi Code"},
	}
	m := newTestApp(t, be, false)
	m.pickRows = be.pickRows
	m.pickStubs = be.pickStubs
	c := newChainScreen(m, "zai/glm-5.3").startAdding().(*chainScreen)

	var heads []string
	firstItem := ""
	for _, r := range c.list.Rows {
		switch r.Kind {
		case tui.RowHead:
			heads = append(heads, r.Label)
		case tui.RowItem:
			if firstItem == "" {
				firstItem = r.Label
			}
		}
	}
	if got := strings.Join(heads, ","); got != "KIMI CODE,Z.AI" {
		t.Fatalf("group order = %q, want the other provider first", got)
	}
	if firstItem != "k3.1-pro" {
		t.Fatalf("first fallback row = %q, want the provider prefix dropped", firstItem)
	}
}

func TestChainAddTargetAndSave(t *testing.T) {
	be := pickBackend()
	m := newTestApp(t, be, false)
	c := newChainScreen(m, "zai/glm-5.3")
	m.setScreen(c)

	if !strings.Contains(viewText(c), "primary") {
		t.Fatalf("chain missing primary role:\n%s", viewText(c))
	}

	// a adds a target from the picker rows.
	send(m, tea.KeyPressMsg{Code: 'a', Text: "a"})
	cs := m.scr.(*chainScreen)
	if !cs.adding {
		t.Fatal("a did not enter the add stage")
	}
	cs.addTarget("kimi-code/k3.1-pro")
	m.scr = cs

	send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := strings.Join(be.chain, ","); got != "zai/glm-5.3,kimi-code/k3.1-pro" {
		t.Fatalf("saved chain = %q", got)
	}
	if m.Action() != Start {
		t.Fatalf("action = %v, want Start", m.Action())
	}
	if got := strings.Join(m.targets, ","); got != "zai/glm-5.3,kimi-code/k3.1-pro" {
		t.Fatalf("app targets = %q", got)
	}
}

func TestChainRemoveTarget(t *testing.T) {
	m := newTestApp(t, pickBackend(), false)
	c := newChainScreen(m, "zai/glm-5.3")
	c.targets = []string{"zai/glm-5.3", "kimi-code/k3.1-pro"}
	c.rebuild()
	c.list.Select("t:kimi-code/k3.1-pro")
	m.setScreen(c)

	c.removeSelected()
	if len(c.targets) != 1 || c.targets[0] != "zai/glm-5.3" {
		t.Fatalf("remove left %v", c.targets)
	}
}

func TestChainCapsAtThree(t *testing.T) {
	m := newTestApp(t, pickBackend(), false)
	c := newChainScreen(m, "a/1")
	c.targets = []string{"a/1", "b/2", "c/3"}
	c.addTarget("d/4")
	if len(c.targets) != 3 {
		t.Fatalf("chain grew past %d: %v", 3, c.targets)
	}
}

func TestChainSaveErrorStays(t *testing.T) {
	be := pickBackend()
	be.chainErr = errors.New("config is read-only")
	m := newTestApp(t, be, false)
	c := newChainScreen(m, "zai/glm-5.3")
	m.setScreen(c)

	send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.Action() == Start {
		t.Fatal("a failed save must not launch")
	}
}

func TestPickProvidersAreGrouped(t *testing.T) {
	be := pickBackend()
	be.pickStubs = []ProviderStub{
		{Name: "groq", Label: "Groq", Kind: "free", Ready: true, Detail: "private · fast"},
		{Name: "openrouter", Label: "OpenRouter", Kind: "free", Detail: "trains · 50/day"},
		{Name: "zai", Label: "Z.ai", Kind: "plan", Detail: "$18/mo"},
		{Name: "ollama", Label: "Ollama", Kind: "local", Ready: true, Detail: "http://localhost:11434/v1"},
	}
	_, p := pickSetup(t, be)
	v := viewText(p)
	for _, want := range []string{"READY", "FREE", "PLANS", "LOCAL", "OpenRouter", "$18/mo"} {
		if !strings.Contains(v, want) {
			t.Fatalf("provider browser missing %q:\n%s", want, v)
		}
	}
}

func TestPickProviderWithoutKeyOpensKeyFormAndSaves(t *testing.T) {
	be := pickBackend()
	be.pickStubs = []ProviderStub{{Name: "openrouter", Label: "OpenRouter", Kind: "free", Detail: "50/day"}}
	m, _ := pickSetup(t, be)
	send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if _, ok := m.scr.(*keyScreen); !ok {
		t.Fatalf("provider enter did not open key form, got %T", m.scr)
	}
	if strings.Contains(viewText(m.scr), "or-") {
		t.Fatal("key form leaked a key before one was typed")
	}
	typeIn(m, "or-test-key")
	if strings.Contains(viewText(m.scr), "or-test-key") {
		t.Fatal("key form echoed the secret")
	}
	send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if be.saved["openrouter"] != "or-test-key" {
		t.Fatalf("saved keys = %+v", be.saved)
	}
	p, ok := m.scr.(*pickScreen)
	if !ok {
		t.Fatalf("save did not return to picker, got %T", m.scr)
	}
	if p.mode != pickModels || p.provider != "openrouter" || p.in.Value() != "" {
		t.Fatalf("post-save mode/provider/query = %v/%q/%q", p.mode, p.provider, p.in.Value())
	}
}

// discoverBackend adds per-provider live detection to the scripted backend.
type discoverBackend struct {
	*fakeBackend
	live    map[string][]string // provider -> models; absent means unfetchable
	fetched []string
}

func (d *discoverBackend) SyncCatalog(context.Context) <-chan error { return nil }

func (d *discoverBackend) DetectModels(context.Context) <-chan map[string][]string { return nil }

func (d *discoverBackend) DetectProvider(_ context.Context, name string) <-chan map[string][]string {
	models, ok := d.live[name]
	if !ok {
		return nil
	}
	d.fetched = append(d.fetched, name)
	ch := make(chan map[string][]string, 1)
	ch <- map[string][]string{name: models}
	close(ch)
	return ch
}

func TestPickProviderFetchesItsLiveModelsOnOpen(t *testing.T) {
	be := &discoverBackend{
		fakeBackend: pickBackend(),
		live:        map[string][]string{"zai": {"glm-live-9"}},
	}
	m, _ := pickSetup(t, be.fakeBackend)
	m.be = be
	send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	p := m.scr.(*pickScreen)
	if got := strings.Join(be.fetched, ","); got != "zai" {
		t.Fatalf("fetched = %q", got)
	}
	if p.loading["zai"] {
		t.Fatal("loading flag stayed on after the fetch returned")
	}
	if v := viewText(p); !strings.Contains(v, "glm-live-9") {
		t.Fatalf("live model missing from the model screen:\n%s", v)
	}
}

func TestPickEmptyProviderOffersAFetchRow(t *testing.T) {
	be := &discoverBackend{
		fakeBackend: pickBackend(),
		live:        map[string][]string{"zai": nil}, // reachable, no models
	}
	be.pickRows = nil
	m, _ := pickSetup(t, be.fakeBackend)
	m.be = be
	m.pickRows = nil
	send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	ps := m.scr.(*pickScreen)
	first, ok := ps.list.Selected()
	if !ok || first.Value != "r:zai" {
		t.Fatalf("empty provider has no fetch row: %+v", ps.list.Rows)
	}
}

func TestPickReadyProviderJumpsToItsModels(t *testing.T) {
	be := pickBackend()
	be.pickStubs = []ProviderStub{{Name: "groq", Label: "Groq", Kind: "free", Ready: true}}
	m, _ := pickSetup(t, be)
	send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	p, ok := m.scr.(*pickScreen)
	if !ok {
		t.Fatalf("ready provider left picker, got %T", m.scr)
	}
	if p.mode != pickModels || p.provider != "groq" || p.in.Value() != "" {
		t.Fatalf("mode/provider/query = %v/%q/%q", p.mode, p.provider, p.in.Value())
	}
}

func TestPickEscapeLeavesSearchThenClearsQueryThenQuits(t *testing.T) {
	m, p := pickSetup(t, pickBackend())
	searchIn(m, "zai")
	if p.in.Value() != "zai" {
		t.Fatalf("query = %q", p.in.Value())
	}
	esc(m)
	if p.vim.searching || p.in.Value() != "zai" {
		t.Fatalf("first escape search/query = %v/%q", p.vim.searching, p.in.Value())
	}
	esc(m)
	if p.in.Value() != "" {
		t.Fatalf("second escape did not clear search, query = %q", p.in.Value())
	}
	if m.Action() == Quit {
		t.Fatal("clearing the query quit the app")
	}
	esc(m)
	if m.Action() != Quit {
		t.Fatalf("third escape action = %v, want Quit", m.Action())
	}
}

func TestChainCannotRemovePrimary(t *testing.T) {
	m := newTestApp(t, pickBackend(), false)
	c := newChainScreen(m, "zai/glm-5.3")
	c.rebuild()
	c.list.Select("t:zai/glm-5.3")
	c.removeSelected()
	if len(c.targets) != 1 || c.targets[0] != "zai/glm-5.3" {
		t.Fatalf("primary was removed: %v", c.targets)
	}
}

func TestChainEscapeReturnsToPicker(t *testing.T) {
	m := newTestApp(t, pickBackend(), false)
	m.setScreen(newChainScreen(m, "zai/glm-5.3"))
	esc(m)
	if _, ok := m.scr.(*pickScreen); !ok {
		t.Fatalf("escape did not return to picker, got %T", m.scr)
	}
}

func TestChainSaveErrorIsVisible(t *testing.T) {
	be := pickBackend()
	be.chainErr = errors.New("config is read-only")
	m := newTestApp(t, be, false)
	m.setScreen(newChainScreen(m, "zai/glm-5.3"))
	send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	c := m.scr.(*chainScreen)
	if c.err == nil || !strings.Contains(viewText(c), "config is read-only") {
		t.Fatalf("save error not visible: err=%v\n%s", c.err, viewText(c))
	}
}

func TestChainReordersTargets(t *testing.T) {
	m := newTestApp(t, pickBackend(), false)
	c := newChainScreen(m, "a/1")
	c.targets = []string{"a/1", "b/2", "c/3"}
	c.rebuild()
	c.list.Select("t:c/3")
	m.setScreen(c)
	send(m, tea.KeyPressMsg{Code: '[', Text: "["})
	got := strings.Join(c.targets, ",")
	if got != "a/1,c/3,b/2" {
		t.Fatalf("targets after move = %s", got)
	}
}

func TestChainDoesNotOfferGenericClaudeAsFallback(t *testing.T) {
	be := pickBackend()
	be.pickRows = append(be.pickRows, PickRow{Name: ClaudeModel, Label: "Claude (your subscription)", State: StateReady})
	m := newTestApp(t, be, false)
	m.pickRows = be.pickRows
	c := newChainScreen(m, "zai/glm-5.3")
	m.setScreen(c)
	c = c.startAdding().(*chainScreen)
	for _, row := range c.list.Rows {
		if row.Value == "f:"+ClaudeModel {
			t.Fatalf("generic Claude offered as fallback:\n%s", viewText(c))
		}
	}
}

func TestCardEnterSkipsTheHold(t *testing.T) {
	m := newTestApp(t, pickBackend(), false)
	card := newCardScreen(m)
	m.scr = card
	_, cmd := card.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter did not finish the card")
	}
	if _, ok := cmd().(cardDoneMsg); !ok {
		t.Fatalf("enter command = %T, want cardDoneMsg", cmd())
	}
}

func TestMergeDetectedRowsAddsLiveModelsOnce(t *testing.T) {
	rows := []PickRow{{Name: "groq/a", Label: "groq/a", Prov: "groq", State: StateReady, Used: 10}}
	got := mergeDetectedRows(rows, map[string][]string{"groq": {"a", "b"}, "localtest": {"tiny"}}, map[string]State{"localtest": StateFree})
	var names []string
	for _, r := range got {
		names = append(names, r.Name)
		if r.Name == "localtest/tiny" && r.State != StateFree {
			t.Fatalf("live row state = %v", r.State)
		}
	}
	joined := strings.Join(names, ",")
	for _, want := range []string{"groq/a", "groq/b", "localtest/tiny"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("merged rows lack %s: %s", want, joined)
		}
	}
	count := 0
	for _, r := range got {
		if r.Name == "groq/a" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("catalogue row duplicated: %s", joined)
	}
}

func TestStateRefreshUsesProviderKey(t *testing.T) {
	_, p := pickSetup(t, pickBackend())
	p.Update(statesMsg{"zai": StateOutOfQuota})
	for _, row := range p.rows {
		if row.Name == "zai/glm-5.3" && row.State != StateOutOfQuota {
			t.Fatalf("state refresh did not reach model row: %+v", row)
		}
	}
}

func TestChainExpandsAComboInsteadOfNestingIt(t *testing.T) {
	be := pickBackend()
	be.pickRows = append(be.pickRows, PickRow{
		Name: "free/auto", Label: "free/auto", State: StateReady,
		Targets: []string{"groq/llama", "google/gemini"},
	})
	m := newTestApp(t, be, false)
	m.pickRows = be.pickRows
	c := newChainScreen(m, "free/auto")
	if got := strings.Join(c.targets, ","); got != "groq/llama,google/gemini" {
		t.Fatalf("expanded targets = %s", got)
	}
	// Saving the untouched expansion keeps using the original combo name.
	m.setScreen(c)
	send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := strings.Join(be.chain, ","); got != "free/auto" {
		t.Fatalf("untouched combo saved as %s", got)
	}
}

func TestChainChangedComboSavesFlattenedTargets(t *testing.T) {
	be := pickBackend()
	be.pickRows = append(be.pickRows, PickRow{
		Name: "free/auto", Label: "free/auto", State: StateReady,
		Targets: []string{"groq/llama", "google/gemini"},
	})
	m := newTestApp(t, be, false)
	m.pickRows = be.pickRows
	c := newChainScreen(m, "free/auto")
	c.targets = append(c.targets[:1], c.targets[2:]...) // remove google/gemini
	m.setScreen(c)
	send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := strings.Join(be.chain, ","); got != "groq/llama" {
		t.Fatalf("changed combo saved as %s", got)
	}
}

func TestProviderBrowserHasNoLeadingBlankWhenNothingIsReady(t *testing.T) {
	be := pickBackend()
	be.pickStubs = []ProviderStub{{Name: "openrouter", Label: "OpenRouter", Kind: "free"}}
	_, p := pickSetup(t, be)
	if len(p.list.Rows) > 0 && p.list.Rows[0].Kind == tui.RowDim {
		t.Fatalf("provider browser starts with a separator:\n%s", viewText(p))
	}
}

func TestAuthProviderDoesNotOpenKeyForm(t *testing.T) {
	be := pickBackend()
	be.pickStubs = []ProviderStub{{Name: "chatgpt", Label: "ChatGPT", Kind: "paid", Auth: "chatgpt"}}
	m, _ := pickSetup(t, be)
	send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	p, ok := m.scr.(*pickScreen)
	if !ok {
		t.Fatalf("auth provider left picker, got %T", m.scr)
	}
	if !strings.Contains(viewText(p), "tsunagi login chatgpt") {
		t.Fatalf("sign-in guidance missing:\n%s", viewText(p))
	}
	if !strings.Contains(viewText(p), "sign in") {
		t.Fatalf("sign-in badge missing:\n%s", viewText(p))
	}
}

func TestCatalogReloadKeepsDetectedLiveRows(t *testing.T) {
	be := pickBackend()
	be.pickRows = nil
	m := newTestApp(t, be, false)
	send(m, modelsDetectedMsg{"groq": {"live-model"}})
	if len(m.pickRows) != 1 {
		t.Fatalf("detected rows = %+v", m.pickRows)
	}
	send(m, catalogSyncMsg{})
	if len(m.pickRows) != 1 || m.pickRows[0].Name != "groq/live-model" {
		t.Fatalf("catalog reload dropped live rows: %+v", m.pickRows)
	}
}

func TestMouseClickAccountsForPickerChrome(t *testing.T) {
	be := pickBackend()
	m := newTestApp(t, be, false)
	f := m.frame(m.scr)
	ps := m.scr.(*pickScreen)
	if ps.mtop != 0 {
		t.Fatalf("list top = %d", ps.mtop)
	}
	send(m, tea.MouseClickMsg{X: f.indent + 3, Y: f.headerRows + ps.mtop + 1, Button: tea.MouseLeft})
	ps = m.scr.(*pickScreen)
	if ps.mode != pickModels {
		t.Fatalf("click on first provider did not open models, mode %v", ps.mode)
	}
	send(m, tea.MouseClickMsg{X: f.indent + 3, Y: f.headerRows + ps.mtop + 1, Button: tea.MouseLeft})
	if _, ok := m.scr.(*chainScreen); !ok {
		t.Fatalf("click on first model did not open chain, got %T", m.scr)
	}
}

func TestMouseClickAboveListDoesNotChooseARow(t *testing.T) {
	be := pickBackend()
	m := newTestApp(t, be, false)
	f := m.frame(m.scr)
	send(m, tea.MouseClickMsg{X: f.indent + 3, Y: f.headerRows, Button: tea.MouseLeft})
	if _, ok := m.scr.(*pickScreen); !ok {
		t.Fatalf("click on search opened another screen, got %T", m.scr)
	}
}

func TestCardChainUsesASCIIArrowInPlainMode(t *testing.T) {
	c := &cardScreen{opts: tui.Options{UTF8: false}, targets: []string{"groq/a", "groq/b"}}
	if strings.Contains(c.View().Content, "→") {
		t.Fatalf("ASCII mode kept unicode arrow: %q", c.View().Content)
	}
	if !strings.Contains(c.View().Content, " -> ") {
		t.Fatalf("ASCII arrow missing: %q", c.View().Content)
	}
}

func TestSavedChainsDoNotOutrankReadyProviders(t *testing.T) {
	be := pickBackend()
	be.pickRows = append(be.pickRows, PickRow{
		Name: "zai/auto", Label: "zai/auto", State: StateReady,
		Targets: []string{"zai/glm-5.3", "kimi-code/k3.1-pro"}, Used: 99,
	})
	_, p := pickSetup(t, be)
	first, _ := p.list.Selected()
	if first.Value != "p:zai" {
		t.Fatalf("first row = %q, want ready provider before saved chain", first.Value)
	}
	v := viewText(p)
	if strings.Index(v, "READY") > strings.Index(v, "SAVED CHAINS") {
		t.Fatalf("saved chains appear before ready providers:\n%s", v)
	}
}

func TestEscapeReturnsFromModelsToProviders(t *testing.T) {
	m, _ := pickSetup(t, pickBackend())
	enter(m)
	if m.scr.(*pickScreen).mode != pickModels {
		t.Fatal("provider did not open models")
	}
	esc(m)
	p := m.scr.(*pickScreen)
	if p.mode != pickProviders || p.provider != "" {
		t.Fatalf("escape mode/provider = %v/%q", p.mode, p.provider)
	}
	if m.Action() == Quit {
		t.Fatal("escape from models quit instead of going back")
	}
}

func TestChainBackRestoresTheModelSearch(t *testing.T) {
	m, _ := pickSetup(t, pickBackend())
	enter(m) // zai provider
	searchIn(m, "glm")
	enter(m) // zai/glm-5.3 model
	if _, ok := m.scr.(*chainScreen); !ok {
		t.Fatalf("model did not open chain, got %T", m.scr)
	}
	esc(m)
	p, ok := m.scr.(*pickScreen)
	if !ok {
		t.Fatalf("chain escape did not return to picker, got %T", m.scr)
	}
	if p.mode != pickModels || p.provider != "zai" || p.in.Value() != "glm" {
		t.Fatalf("restored mode/provider/query = %v/%q/%q", p.mode, p.provider, p.in.Value())
	}
}

func TestReadyProvidersSortBeforeKeylessProviders(t *testing.T) {
	be := pickBackend()
	be.pickStubs = []ProviderStub{
		{Name: "kilo", Label: "Kilo", Kind: "free", Keyless: true, Ready: true},
		{Name: "mistral", Label: "Mistral", Kind: "paid", Ready: true},
	}
	_, p := pickSetup(t, be)
	first, _ := p.list.Selected()
	if first.Value != "p:mistral" {
		t.Fatalf("first ready provider = %q, want keyed provider first", first.Value)
	}
}

func TestChainsUsingClaudeAreNotOffered(t *testing.T) {
	be := pickBackend()
	be.pickRows = append(be.pickRows,
		PickRow{Name: "mixed/auto", Label: "mixed/auto", State: StateReady, Targets: []string{"groq/a", "claude/claude-sonnet-4-5"}},
		PickRow{Name: "plain/auto", Label: "plain/auto", State: StateReady, Targets: []string{"groq/a", "zai/glm-5.3"}},
	)
	_, p := pickSetup(t, be)
	v := viewText(p)
	if strings.Contains(v, "mixed/auto") {
		t.Fatalf("chain using Claude offered:\n%s", v)
	}
	if !strings.Contains(v, "plain/auto") {
		t.Fatalf("non-Claude chain missing:\n%s", v)
	}
}

func TestKeyCancelRestoresProviderSearch(t *testing.T) {
	be := pickBackend()
	be.pickStubs = []ProviderStub{{Name: "openrouter", Label: "OpenRouter", Kind: "free"}}
	m, _ := pickSetup(t, be)
	searchIn(m, "openrouter")
	enter(m)
	if _, ok := m.scr.(*keyScreen); !ok {
		t.Fatalf("provider did not open key form, got %T", m.scr)
	}
	esc(m)
	p, ok := m.scr.(*pickScreen)
	if !ok {
		t.Fatalf("cancel did not return to picker, got %T", m.scr)
	}
	if p.mode != pickProviders || p.in.Value() != "openrouter" {
		t.Fatalf("restored mode/query = %v/%q", p.mode, p.in.Value())
	}
}

func TestPickerUsesVimNormalModeUntilSearchIsOpened(t *testing.T) {
	be := pickBackend()
	be.pickStubs = []ProviderStub{
		{Name: "groq", Label: "Groq", Kind: "free", Ready: true},
		{Name: "mistral", Label: "Mistral", Kind: "paid", Ready: true},
		{Name: "zai", Label: "Z.ai", Kind: "paid", Ready: true},
	}
	m, p := pickSetup(t, be)
	if p.searchVisible() || p.mtop != 0 {
		t.Fatalf("search visible at startup: visible=%v top=%d", p.searchVisible(), p.mtop)
	}
	first, _ := p.list.Selected()
	key(m, 'j', "j")
	second, _ := p.list.Selected()
	if second.Value == first.Value {
		t.Fatalf("j did not move the cursor: %q", second.Value)
	}
	if p.in.Value() != "" {
		t.Fatalf("normal-mode j typed into search: %q", p.in.Value())
	}
	key(m, 'k', "k")
	again, _ := p.list.Selected()
	if again.Value != first.Value {
		t.Fatalf("k did not move back to %q, got %q", first.Value, again.Value)
	}
	key(m, '/', "/")
	if !p.vim.searching || !p.searchVisible() || p.mtop == 0 {
		t.Fatalf("slash did not open search: searching=%v visible=%v top=%d", p.vim.searching, p.searchVisible(), p.mtop)
	}
}

func TestPickerVimTopBottomAndPaging(t *testing.T) {
	be := pickBackend()
	for i := 0; i < 30; i++ {
		be.pickStubs = append(be.pickStubs, ProviderStub{Name: "prov" + itoa(i), Label: "prov" + itoa(i), Kind: "paid"})
	}
	m, p := pickSetup(t, be)
	first, _ := p.list.Selected()
	key(m, 'G', "G")
	last, _ := p.list.Selected()
	if last.Value == first.Value {
		t.Fatalf("G did not move to the bottom: %q", last.Value)
	}
	key(m, 'g', "g")
	key(m, 'g', "g")
	top, _ := p.list.Selected()
	if top.Value != first.Value {
		t.Fatalf("gg did not move to the top: got %q want %q", top.Value, first.Value)
	}
	send(m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	paged, _ := p.list.Selected()
	if paged.Value == top.Value {
		t.Fatalf("ctrl+d did not page down from %q", top.Value)
	}
	send(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	back, _ := p.list.Selected()
	if back.Value != top.Value {
		t.Fatalf("ctrl+u did not page back to %q, got %q", top.Value, back.Value)
	}
}

func TestChainShiftJKReordersTargets(t *testing.T) {
	m := newTestApp(t, pickBackend(), false)
	c := newChainScreen(m, "a/1")
	c.targets = []string{"a/1", "b/2", "c/3"}
	c.rebuild()
	c.list.Select("t:c/3")
	m.setScreen(c)

	key(m, 'K', "K")
	if got := strings.Join(c.targets, ","); got != "a/1,c/3,b/2" {
		t.Fatalf("K move = %s", got)
	}
	key(m, 'J', "J")
	if got := strings.Join(c.targets, ","); got != "a/1,b/2,c/3" {
		t.Fatalf("J move = %s", got)
	}
}

func TestChainActionsAreRowsAndSlashOpensFallbackSearch(t *testing.T) {
	m := newTestApp(t, pickBackend(), false)
	c := newChainScreen(m, "zai/glm-5.3")
	m.setScreen(c)
	v := viewText(c)
	for _, want := range []string{"+ Add fallback", "Start session"} {
		if !strings.Contains(v, want) {
			t.Fatalf("chain action %q missing:\n%s", want, v)
		}
	}
	key(m, '/', "/")
	cs := m.scr.(*chainScreen)
	if !cs.adding || !cs.vim.searching {
		t.Fatalf("slash did not open fallback search: adding=%v searching=%v", cs.adding, cs.vim.searching)
	}
}

func TestRootViewHasNoKeyLegend(t *testing.T) {
	m := newTestApp(t, pickBackend(), false)
	out := stripANSI(m.View().Content)
	for _, unwanted := range []string{"move", "select", "esc back"} {
		if strings.Contains(out, unwanted) {
			t.Fatalf("key legend still rendered %q:\n%s", unwanted, out)
		}
	}
}

func TestKeySaveOpensProviderScopedModelsWithoutProviderPrefix(t *testing.T) {
	be := pickBackend()
	be.pickStubs = []ProviderStub{{Name: "openrouter", Label: "OpenRouter", Kind: "free"}}
	m, _ := pickSetup(t, be)
	enter(m)
	be.pickRows = append(be.pickRows, PickRow{Name: "openrouter/free-code", Label: "openrouter/free-code", Prov: "openrouter", State: StateReady})
	typeIn(m, "sk-or-v1-test")
	enter(m)
	p, ok := m.scr.(*pickScreen)
	if !ok {
		t.Fatalf("save did not return to picker, got %T", m.scr)
	}
	row, ok := p.list.Selected()
	if !ok || row.Label != "free-code" {
		t.Fatalf("provider-scoped row = %+v ok=%v", row, ok)
	}
}

func TestChainDoesNotOpenFallbackSearchWhenFull(t *testing.T) {
	m := newTestApp(t, pickBackend(), false)
	c := newChainScreen(m, "a/1")
	c.targets = []string{"a/1", "b/2", "c/3"}
	m.setScreen(c)
	key(m, 'a', "a")
	if c.adding {
		t.Fatal("full chain opened fallback search")
	}
}

func TestProviderDetailKeepsOneShortFact(t *testing.T) {
	cases := map[string]string{
		"trains · 20 requests/min, 50/day":       "trains",
		"$10/mo Go, $40/mo Go Plus":              "$10/mo Go",
		"from $18/mo (Lite, Pro, Max)":           "from $18/mo",
		"pay as you go; Pro $20/mo with credits": "pay as you go",
		"subscription, see the plan page":        "subscription",
		"included in Kimi membership":            "included in Kimi membership",
	}
	for in, want := range cases {
		if got := providerDetail(ProviderStub{Kind: "plan", Detail: in}); got != want {
			t.Fatalf("providerDetail(%q) = %q, want %q", in, got, want)
		}
	}
	if got := providerDetail(ProviderStub{Kind: "local", Detail: "http://127.0.0.1:11434/v1"}); got != "127.0.0.1:11434" {
		t.Fatalf("local detail = %q", got)
	}
}
