package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/silent9669/tsunagi/internal/provider"
)

// tierProvider answers one model with the given status and body, and any
// other model with a normal streaming reply. It stands in for a provider
// whose key is not entitled to every model it lists.
func tierProvider(t *testing.T, status int) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), `"tier-blocked"`) {
			w.WriteHeader(status)
			io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"model not available on your plan"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, anthropicSSE)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

// TestUnsellableTargetFailsThroughWhenThereIsAFallback is the behaviour the
// verification work needs from the router: a model a key cannot use (a 404
// or 403 from the provider) moves on to the next target instead of ending
// the request, so a session survives a bad first target.
func TestUnsellableTargetFailsThroughWhenThereIsAFallback(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusForbidden} {
		e := setup(t)
		srv, _ := tierProvider(t, status)
		e.rt.Providers["zai"] = provider.Provider{Name: "zai", BaseURL: srv.URL, Dialect: provider.Anthropic}
		e.rt.Key = func(_ provider.Provider, acct string) (string, error) { return "k-" + acct, nil }
		e.rt.Combos = map[string]Combo{"zai/auto": {Targets: []string{"zai/tier-blocked", "zai/ok-model"}}}
		e.rt.Default = "zai"

		resp := e.post(t, "/v1/messages", `{"model":"zai/auto","messages":[{"role":"user","content":"hi"}]}`, nil)
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "message_start") {
			t.Fatalf("%d: status %d body %s", status, resp.StatusCode, b)
		}
		ev := <-e.events
		if !strings.Contains(strings.Join(triedOf(ev.Why), " "), "zai/tier-blocked") {
			t.Errorf("%d: the block did not reach the event: %q", status, ev.Why)
		}
	}
}

// TestUnsellableSingleTargetKeepsTheProviderReply makes sure the new
// fail-through does not change what a user sees for a plain model they chose
// themselves: the provider's own error passes through untouched.
func TestUnsellableSingleTargetKeepsTheProviderReply(t *testing.T) {
	e := setup(t)
	srv, _ := tierProvider(t, http.StatusNotFound)
	e.rt.Providers["zai"] = provider.Provider{Name: "zai", BaseURL: srv.URL, Dialect: provider.Anthropic}
	e.rt.Key = func(_ provider.Provider, acct string) (string, error) { return "k-" + acct, nil }

	resp := e.post(t, "/v1/messages", `{"model":"zai/tier-blocked","messages":[{"role":"user","content":"hi"}]}`, nil)
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want the provider's own 404", resp.StatusCode)
	}
	if !strings.Contains(string(b), "not available on your plan") {
		t.Errorf("body = %s, want the provider's message", b)
	}
}

// TestABadRequestStillReachesTheClient keeps 400 out of the fail-through set:
// a malformed request fails the same way on every target, so moving on would
// spend the fallback for nothing.
func TestABadRequestStillReachesTheClient(t *testing.T) {
	e := setup(t)
	srv, hits := tierProvider(t, http.StatusBadRequest)
	e.rt.Providers["zai"] = provider.Provider{Name: "zai", BaseURL: srv.URL, Dialect: provider.Anthropic}
	e.rt.Key = func(_ provider.Provider, acct string) (string, error) { return "k-" + acct, nil }
	e.rt.Combos = map[string]Combo{"zai/auto": {Targets: []string{"zai/tier-blocked", "zai/ok-model"}}}
	e.rt.Default = "zai"

	resp := e.post(t, "/v1/messages", `{"model":"zai/auto","messages":[{"role":"user","content":"hi"}]}`, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want the provider's 400", resp.StatusCode)
	}
	if hits.Load() != 1 {
		t.Errorf("tried %d targets, want 1: a 400 is not a reason to fall through", hits.Load())
	}
}

func triedOf(why string) []string { return strings.Split(why, " -> ") }
