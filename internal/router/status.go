package router

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/silent9669/tsunagi/internal/events"
)

// statusPath is where the mod pane reads the routing picture, below the
// session token.
const statusPath = "/tsunagi/status"

// maxRecent is how many routed requests a status reader can see.
const maxRecent = 20

// requestNote is one routed request, reduced to what a status reader shows.
type requestNote struct {
	Time     time.Time `json:"t"`
	Provider string    `json:"provider"`
	Model    string    `json:"model"`
	Status   int       `json:"status"`
	Millis   int64     `json:"ms"`
	Skipped  int       `json:"skipped,omitempty"`
	Via      string    `json:"via,omitempty"`
}

// usageNote is one provider's running total since the router started: what
// the session pane shows beside each target's health. It holds no prompt
// text and no credential, like the rest of the status document.
type usageNote struct {
	Provider string `json:"provider"`
	Account  string `json:"account,omitempty"`
	Requests int    `json:"requests"`
	// In and Out are the token counts the replies reported.
	In       int `json:"in"`
	Out      int `json:"out"`
	Failures int `json:"failures"`
	// Skipped counts accounts passed over before a request was served.
	Skipped int   `json:"skipped"`
	LastMS  int64 `json:"last_ms,omitempty"`
}

// statusDoc is what GET /tsunagi/status answers: the routing picture a mod
// pane or the dashboard draws. It holds no credential and no prompt text.
type statusDoc struct {
	Model  string            `json:"model"`
	Recent []requestNote     `json:"recent"`
	Health map[string]health `json:"health"`
	Usage  []usageNote       `json:"usage"`
}

// health is one target's circuit state as the router sees it.
type health struct {
	Fails  int    `json:"fails"`
	Open   bool   `json:"open"`
	Millis int64  `json:"ms,omitempty"`
	Since  string `json:"since,omitempty"`
}

// SetLaunch records the model new sessions start on, so the status reader can
// name the channel without reading the config file.
func (rt *Router) SetLaunch(model string) {
	rt.statusMu.Lock()
	rt.launch = model
	rt.statusMu.Unlock()
}

// recordRequest keeps the routed request for the status reader, and adds it
// to its provider's running total. It is called from the router's own event
// path, so it costs one lock and a bounded append.
func (rt *Router) recordRequest(e events.Event) {
	note := requestNote{
		Time: e.Time, Provider: e.Provider, Model: e.Model,
		Status: e.Status, Millis: e.Millis, Skipped: e.Skipped, Via: e.Via,
	}
	rt.statusMu.Lock()
	rt.recent = append(rt.recent, note)
	if len(rt.recent) > maxRecent {
		rt.recent = rt.recent[len(rt.recent)-maxRecent:]
	}
	// A request that failed before it reached a provider (a bad model name)
	// has no provider to count it under.
	if e.Provider != "" {
		u := rt.usage[e.Provider+"/"+e.Account]
		if u == nil {
			u = &usageNote{Provider: e.Provider, Account: e.Account}
			rt.usage[e.Provider+"/"+e.Account] = u
			// The first use fixes the order the pane lists them in.
			rt.usageOrder = append(rt.usageOrder, e.Provider+"/"+e.Account)
		}
		u.Requests++
		u.In += e.In
		u.Out += e.Out
		u.Skipped += e.Skipped
		if e.Status >= 400 || e.Status == 0 {
			u.Failures++
		} else {
			u.LastMS = e.Millis
		}
	}
	rt.statusMu.Unlock()
}

// StatusHandler answers the read-only status request. Claude Code reaches it
// through the same session token as every routed request, so nothing on
// loopback can read it without being the launched session.
func (rt *Router) StatusHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rt.statusMu.Lock()
		recent := append([]requestNote{}, rt.recent...)
		launch := rt.launch
		rt.statusMu.Unlock()
		rt.statusMu.Lock()
		usage := make([]usageNote, 0, len(rt.usageOrder))
		for _, k := range rt.usageOrder {
			if u := rt.usage[k]; u != nil {
				usage = append(usage, *u)
			}
		}
		rt.statusMu.Unlock()
		doc := statusDoc{Model: launch, Recent: recent, Health: rt.healthSnapshot(), Usage: usage}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(doc)
	})
}

// healthSnapshot copies the circuit state under the combo state lock, so the
// status reader never races a request.
func (rt *Router) healthSnapshot() map[string]health {
	rt.cstate.mu.Lock()
	defer rt.cstate.mu.Unlock()
	out := make(map[string]health, len(rt.cstate.health))
	for hk, s := range rt.cstate.health {
		h := health{Fails: s.fails, Open: s.open}
		if s.sampled {
			h.Millis = int64(s.ewma)
		}
		if s.open {
			h.Since = s.since.Add(s.backoff).UTC().Format(time.RFC3339)
		}
		out[hk] = h
	}
	return out
}
