package app

import (
	"errors"
	"strings"
	"testing"

	"charm.land/bubbletea/v2"
)

func pickBackend() *fakeBackend {
	return &fakeBackend{
		snap: snapBase(),
		pickRows: []PickRow{
			{Name: "zai/glm-5.3", Label: "zai/glm-5.3", Prov: "zai", State: StateReady, Used: 3},
			{Name: "kimi-code/k3.1-pro", Label: "kimi-code/k3.1-pro", Prov: "kimi-code", State: StateNoKey, Used: 2},
			{Name: "claude-sonnet-5-5", Label: "claude-sonnet-5-5", Prov: "", State: StateReady, Note: "subscription", Used: 1},
		},
		pickStubs: []ProviderStub{{Name: "openrouter", Kind: "free"}},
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

func TestPickListsModelsAndProviders(t *testing.T) {
	_, p := pickSetup(t, pickBackend())
	v := viewText(p)
	for _, want := range []string{"zai/glm-5.3", "kimi-code/k3.1-pro", "claude-sonnet-5-5", "ADD A PROVIDER", "openrouter", "ready", "no key"} {
		if !strings.Contains(v, want) {
			t.Fatalf("picker missing %q:\n%s", want, v)
		}
	}
}

func TestPickSearchFiltersToProvider(t *testing.T) {
	_, p := pickSetup(t, pickBackend())
	p.in.SetValue("kimi")
	p.rebuild()
	v := viewText(p)
	if !strings.Contains(v, "kimi-code/k3.1-pro") || strings.Contains(v, "zai/glm-5.3") {
		t.Fatalf("search did not filter:\n%s", v)
	}
}

func TestPickMostRecentlyUsedFirst(t *testing.T) {
	_, p := pickSetup(t, pickBackend())
	first, _ := p.list.Selected()
	if first.Value != "m:zai/glm-5.3" {
		t.Fatalf("expected most-recently-used first, got %q", first.Value)
	}
}

func TestPickChooseOpensChain(t *testing.T) {
	m, p := pickSetup(t, pickBackend())
	send(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if _, ok := m.scr.(*chainScreen); !ok {
		t.Fatalf("enter did not open the chain screen, got %T", m.scr)
	}
	_ = p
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
