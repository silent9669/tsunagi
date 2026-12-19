// Package app is tsunagi's tabbed workspace: a plan of ordered targets, the
// providers and keys behind them, what the session used, what it routed, and
// whether it can start. It talks to the rest of tsunagi only through Backend,
// so tests drive it with a fake.
package app

import (
	"context"
	"time"
)

// Tab is one page of the workspace.
type Tab int

const (
	TabHome Tab = iota
	TabPlan
	TabProviders
	TabUsage
	TabStatus
	TabSettings
)

// TabList is the sidebar order. It is fixed, so a tab keeps its key.
var TabList = []Tab{TabHome, TabPlan, TabProviders, TabUsage, TabStatus, TabSettings}

func (t Tab) Label() string {
	switch t {
	case TabHome:
		return "Home"
	case TabPlan:
		return "Plan"
	case TabProviders:
		return "Providers"
	case TabUsage:
		return "Usage"
	case TabStatus:
		return "Status"
	case TabSettings:
		return "Settings"
	}
	return "?"
}

// SolidIcon is the heavy sidebar glyph for the tab: filled shapes that fill
// more of the cell than the thin line set, so they read larger.
func (t Tab) SolidIcon() string {
	switch t {
	case TabHome:
		return "⌂"
	case TabPlan:
		return "☰"
	case TabProviders:
		return "⬢"
	case TabUsage:
		return "▦"
	case TabStatus:
		return "✓"
	case TabSettings:
		return "⚙"
	}
	return ""
}

// Icon is the thin line glyph for the tab. Plain single-cell shapes, so they
// draw in any UTF-8 terminal and line up with the label column.
func (t Tab) Icon() string {
	switch t {
	case TabHome:
		return "⌂"
	case TabPlan:
		return "≡"
	case TabProviders:
		return "◈"
	case TabUsage:
		return "▤"
	case TabStatus:
		return "✓"
	case TabSettings:
		return "⚙"
	}
	return ""
}

// Target is one entry of a plan, as the screens show it.
type Target struct {
	Name     string // what gets saved and sent as the model
	Provider string // provider part, "" for a plain model or Claude
	Model    string // model part
	Role     string // primary, fallback 1, fallback 2
	Verified Verify
	Note     string // dim note, such as the failure that made it a risk
}

// Verify is what tsunagi knows about one model and one key.
type Verify int

// The values are stored in verified.json, so a new state is appended and
// the others keep their number.
const (
	Unverified Verify = iota // never checked
	Verified                 // the key serves it, with tool calling
	NoTools                  // the key serves it, but no tool calling
	Blocked                  // the key does not serve it
	Checking                 // a probe is in flight
	Transient                // asked, and it failed for a reason that expires
	SignIn                   // asked, and the provider wants a signed-in account
)

// Label is the short column text and the tone to draw it in.
func (v Verify) Label() (string, string) {
	switch v {
	case Verified:
		return "verified", "ok"
	case NoTools:
		return "no tools", "warn"
	case Blocked:
		return "not on tier", "err"
	case Checking:
		return "checking", "dim"
	case Transient:
		return "no answer", "warn"
	case SignIn:
		return "sign in", "warn"
	}
	return "unverified", "dim"
}

// Final reports whether an answer settles a model until its cache entry
// ages out. A transient answer does not: it is asked again as soon as its
// retry time has passed.
func (v Verify) Final() bool {
	return v == Verified || v == NoTools || v == Blocked
}

// Provider is one provider as the browser and config screens see it.
type Provider struct {
	Name    string
	Title   string // display name, "" means Name
	Kind    string // free, plan, paid, local
	Dialect string
	BaseURL string
	// LoginURL is where the user signs in to this provider, when the
	// registry names a page.
	LoginURL string
	Accounts []Account
	Auth     string // sign-in flow instead of a key, e.g. chatgpt
	// Keyless marks a provider whose free models answer with no key. It is
	// used that way only after the user chooses it.
	Keyless    bool
	Verified   int // models verified for the first account
	Unverified int // never asked
	Blocked    int // not on tier, or no tool calling
	Transient  int // asked, and no settling answer came back
}

// Ready reports whether the provider can serve a request today. A local
// server is ready only while it is actually answering, which the backend
// checks; the app never dials anything itself.
func (p Provider) Ready() bool {
	for _, a := range p.Accounts {
		if a.State == "ready" {
			return true
		}
	}
	return false
}

// Account is one key or sign-in for a provider.
type Account struct {
	Label  string // "default", "2", "3"
	Kind   string // key, signin, keyless, local
	State  string // ready, out, none
	Detail string
}

// Model is one row of a provider's model list.
type Model struct {
	ID     string
	Verify Verify
	Note   string
	// Retry is when a transient answer is asked again; zero otherwise.
	Retry time.Time
}

// Usage is one provider's traffic, newest window first.
type Usage struct {
	Provider string
	Account  string
	Requests int
	In       int
	Out      int
	Failures int
}

// Route is one routed request as the watch tab lists it.
type Route struct {
	When     string
	Provider string
	Model    string
	Status   int
	Millis   int64
	Skipped  int
	Via      string
}

// Health is one target's circuit state.
type Health struct {
	Target string
	Fails  int
	Open   bool
	Millis int64
	Until  string
}

// Check is one launch check.
type Check struct {
	Name   string
	OK     bool
	Detail string
	Fix    string // the command that repairs it, "" when nothing can
}

// UISettings is the appearance the workspace can change: theme, icon colour,
// intro animation, and whether the first-run setup has been completed.
type UISettings struct {
	Theme     string
	Look      string
	IconColor string
	Icons     string // solid, line or badge
	Spacing   string // comfortable or compact
	Anim      bool
	// Intro is whether the boot intro plays. It is its own switch: turning
	// animation off to skip the intro also stills everything else.
	Intro     bool
	Onboarded bool
}

// Snapshot is the world as the workspace sees it, rebuilt on every change.
type Snapshot struct {
	ClaudePath  string
	ConfigPath  string
	LaunchModel string
	Plan        []string // the saved target list, head first
	Providers   []Provider
	Usage       []Usage
	Routes      []Route
	Health      []Health
	Checks      []Check
	UI          UISettings
}

// Backend is everything the workspace needs from tsunagi. Package main
// implements it; the app never touches keychain, network, files or exec.
type Backend interface {
	Snapshot() Snapshot
	// SavePlan stores an ordered target list and points new sessions at it.
	SavePlan(targets []string) error
	// SaveKey stores a provider's key; account "" means the default one.
	SaveKey(provider, account, key string) error
	// Models lists what a provider serves today, with its verification state.
	Models(provider string) []Model
	// Refresh re-checks one provider's models against its key. Nil means the
	// backend cannot probe and the cached state stands.
	Refresh(ctx context.Context, provider string) <-chan []Model
	// NextAccount names the account a further key for a provider is stored as.
	NextAccount(provider string) string
	// RemoveKeys forgets a provider entirely: every account's key and what
	// those keys were checked against.
	RemoveKeys(provider string) error
	// UseWithoutKey records that the user chose to use a provider with no
	// key, or clears that choice.
	UseWithoutKey(provider string, on bool) error
	// OpenURL opens a link, such as a provider's sign-in page, in the
	// user's browser.
	OpenURL(url string) error
	// Fix runs one check's repair. Nil or an empty Fix means nothing to run.
	Fix(check string) error
	// SaveUI stores the appearance settings and marks setup complete.
	SaveUI(settings UISettings) error
}

// PlanBackend is optional: a backend that can swap one plan target for
// another, or drop one, without rewriting the whole plan.
type PlanBackend interface {
	// ReplacePlanTarget swaps one target for the given list, keeping the
	// others and their order, and saves it.
	ReplacePlanTarget(from string, to []string) error
}

// UpdateBackend is optional: a backend that can check the latest release.
type UpdateBackend interface {
	// CheckUpdate answers once with a one-line result. Nil means the backend
	// cannot check.
	CheckUpdate(ctx context.Context) <-chan string
}

// CatalogBackend is optional: a backend that can refresh the provider
// catalogue. Without it the workspace shows whatever the catalogue holds now.
type CatalogBackend interface {
	// SyncCatalog refreshes the catalogue in the background and answers when
	// it is done. Nil means no refresh is needed.
	SyncCatalog(ctx context.Context) <-chan error
}

// checkRowOrder and tab badges are decided in one place, so the sidebar and
// the pages cannot disagree about what needs attention.
func (s Snapshot) badChecks() int {
	n := 0
	for _, c := range s.Checks {
		if !c.OK {
			n++
		}
	}
	return n
}
