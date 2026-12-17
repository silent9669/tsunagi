package app

import (
	"strings"
	"testing"
	"time"

	"charm.land/bubbletea/v2"

	"github.com/silent9669/tsunagi/internal/tui"
)

// fakeBackend is a scripted Backend for driving the app in tests.
type fakeBackend struct {
	snap      Snapshot
	saveErr   error
	saved     map[string]string
	savedAs   map[string]string
	status    []StatusRow
	pickRows  []PickRow
	pickStubs []ProviderStub
	chain     []string
	chainErr  error
	states    map[string]State
}

func (f *fakeBackend) Snapshot() Snapshot { return f.snap }

func (f *fakeBackend) Status() []StatusRow { return f.status }

func (f *fakeBackend) SaveKey(provider, account, key string) error {
	if key == "bad-key!!" {
		return errBadKey
	}
	if f.saved == nil {
		f.saved = map[string]string{}
		f.savedAs = map[string]string{}
	}
	f.saved[provider] = key
	f.savedAs[provider] = account
	return f.saveErr
}

func (f *fakeBackend) PickModels() []PickRow { return f.pickRows }

func (f *fakeBackend) PickProviders() []ProviderStub { return f.pickStubs }

func (f *fakeBackend) SaveChain(targets []string) error {
	f.chain = append([]string{}, targets...)
	return f.chainErr
}

func (f *fakeBackend) NextAccount(provider string) string { return provider + ".2" }

func (f *fakeBackend) PollStates() map[string]State { return f.states }

var errBadKey = errString("key has unexpected characters")

type errString string

func (e errString) Error() string { return string(e) }

// --- helpers ---------------------------------------------------------------

var testOpts = tui.Options{
	Look: "braille", Theme: "mono", Color: false, TrueColor: false,
	Anim: false, UTF8: true, W: 100, H: 30,
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func viewText(m tea.Model) string { return stripANSI(m.View().Content) }

// send delivers a message and pumps the resulting cmds until they settle.
func send(m *App, msg tea.Msg) {
	for i := 0; i < 40; i++ {
		_, cmd := m.Update(msg)
		if cmd == nil {
			return
		}
		ch := make(chan tea.Msg, 1)
		go func() { ch <- cmd() }()
		var next tea.Msg
		select {
		case next = <-ch:
		case <-time.After(500 * time.Millisecond):
			return
		}
		if next == nil {
			return
		}
		switch next.(type) {
		case tickMsg:
			return
		}
		msg = next
	}
}

func key(m *App, code rune, text string) { send(m, tea.KeyPressMsg{Code: code, Text: text}) }

func typeIn(m *App, s string) {
	for _, r := range s {
		key(m, r, string(r))
	}
}

// searchIn opens the picker's vim-style search and types the query.
func searchIn(m *App, s string) {
	typeIn(m, "/")
	typeIn(m, s)
}

func enter(m *App) { send(m, tea.KeyPressMsg{Code: tea.KeyEnter}) }

func esc(m *App) { send(m, tea.KeyPressMsg{Code: tea.KeyEscape}) }

func snapBase() Snapshot {
	return Snapshot{
		ClaudePath: "/usr/local/bin/claude",
		ConfigPath: "/tmp/config.json",
		Providers: []ProviderRow{
			{Name: "anthropic", Group: "plan", Ready: true},
			{Name: "zai", Group: "paid", Ready: true},
		},
	}
}

func newTestApp(t *testing.T, be Backend, firstRun bool) *App {
	t.Helper()
	m, err := New(testOpts, be, firstRun)
	if err != nil {
		t.Fatal(err)
	}
	send(m, tea.WindowSizeMsg{Width: testOpts.W, Height: testOpts.H})
	return m
}

// --- tests -----------------------------------------------------------------

func TestAppOpensThePicker(t *testing.T) {
	m := newTestApp(t, pickBackend(), false)
	if _, ok := m.scr.(*pickScreen); !ok {
		t.Fatalf("bare tsunagi must open the provider picker, got %T", m.scr)
	}
}

func TestLaunchChipsShowClaudeAndReady(t *testing.T) {
	a := &App{opts: testOpts, snap: snapBase()}
	if got := a.launchChips(); !strings.Contains(got, "claude ✓") || !strings.Contains(got, "2 ready") {
		t.Fatalf("chips = %q", got)
	}
	a.snap.ClaudePath = ""
	if got := a.launchChips(); !strings.Contains(got, "claude ✗") {
		t.Fatalf("missing claude must show a cross, got %q", got)
	}
}
