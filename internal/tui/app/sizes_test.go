package app

import (
	"strings"
	"testing"

	"charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// every screen must stay inside any terminal: no row wider than W, no more
// than H rows, and the cursor row must still be on screen.
func TestEveryScreenFitsEverySize(t *testing.T) {
	widths := []int{20, 24, 30, 40, 50, 60, 80, 100, 140}
	heights := []int{5, 6, 8, 10, 12, 16, 20, 24, 30, 40, 50}
	// keys are typed into the always-focused search boxes; \r picks the top row
	screens := map[string][]string{
		"home":      {},
		"picker":    {},
		"search":    {"/", "k", "i", "m", "i"},
		"chain":     {"\r", "\r"},
		"adding":    {"\r", "\r", "a", "g"},
		"fallbacks": {"\r", "\r", "a", "\x1b", "a"},
	}
	for name, keys := range screens {
		for _, W := range widths {
			for _, H := range heights {
				opts := testOpts
				opts.W, opts.H = W, H
				be := pickBackend()
				if name == "home" {
					be.snap.LaunchModel = "zai/glm-5.3"
				}
				if name == "fallbacks" {
					be.pickRows = append(be.pickRows, PickRow{
						Name: "openrouter/x/y", Label: "openrouter/x/y", State: StateReady, Used: 0,
					})
				}
				m, err := New(opts, be, false)
				if err != nil {
					t.Fatal(err)
				}
				send(m, tea.WindowSizeMsg{Width: W, Height: H})
				for _, k := range keys {
					if k == "\r" {
						enter(m)
					} else if k == "\x1b" {
						esc(m)
					} else {
						typeIn(m, k)
					}
				}
				out := m.View().Content
				lines := strings.Split(out, "\n")
				if len(lines) > H {
					t.Fatalf("%s %dx%d: %d rows", name, W, H, len(lines))
				}
				for i, l := range lines {
					if w := lipgloss.Width(l); w > W {
						t.Fatalf("%s %dx%d: row %d is %d wide: %q", name, W, H, i, w, stripANSI(l))
					}
				}
			}
		}
	}
}

func TestListKeepsTheCursorVisible(t *testing.T) {
	be := pickBackend()
	for i := 0; i < 60; i++ {
		be.pickStubs = append(be.pickStubs, ProviderStub{Name: "prov" + itoa(i), Kind: "paid"})
	}
	opts := testOpts
	opts.W, opts.H = 60, 14
	m, _ := New(opts, be, false)
	send(m, tea.WindowSizeMsg{Width: 60, Height: 14})
	for i := 0; i < 40; i++ {
		key(m, tea.KeyDown, "")
	}
	v := viewText(m)
	if !strings.Contains(v, "❯") {
		t.Fatalf("the cursor row scrolled out of view:\n%s", v)
	}
	searchIn(m, "prov59")
	if !strings.Contains(viewText(m), "prov59") {
		t.Fatalf("search did not reach the last provider:\n%s", viewText(m))
	}
}

func TestMouseClickOpensARow(t *testing.T) {
	be := pickBackend()
	m := newTestApp(t, be, false)
	f := m.frame(m.scr)
	ps := m.scr.(*pickScreen)
	_ = viewText(m) // render once so mtop is set
	send(m, tea.MouseClickMsg{X: f.indent + 3, Y: f.headerRows + ps.mtop + 1, Button: tea.MouseLeft})
	ps = m.scr.(*pickScreen)
	if ps.mode != pickModels {
		t.Fatalf("a click on a provider did not open its models, mode %v", ps.mode)
	}
	send(m, tea.MouseClickMsg{X: f.indent + 3, Y: f.headerRows + ps.mtop + 1, Button: tea.MouseLeft})
	if _, ok := m.scr.(*chainScreen); !ok {
		t.Fatalf("a click on a model did not open the chain, got %T", m.scr)
	}
}
