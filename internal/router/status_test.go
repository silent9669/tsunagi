package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/silent9669/tsunagi/internal/events"
)

// statusServer starts a router on a test server and returns a client bound
// to it the way Claude Code reaches it: the token in the path, the exact
// Host header, no Origin.
func statusServer(t *testing.T) (*Router, *httptest.Server, func(path string) *http.Response) {
	t.Helper()
	rt := New("127.0.0.1:0", "tok", nil, "opencode", nil)
	srv := httptest.NewServer(rt)
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	rt.Host = host
	get := func(path string) *http.Response {
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/tok"+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	return rt, srv, get
}

func TestStatusReportsRecentRequestsAndTheLaunchModel(t *testing.T) {
	rt, _, get := statusServer(t)
	rt.SetLaunch("mistral/auto")
	rt.recordRequest(events.Event{
		Time: time.Now(), Provider: "mistral", Model: "mistral/auto",
		Status: 200, Millis: 412, Via: "mistral/auto", Skipped: 1,
	})

	resp := get("/tsunagi/status")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var doc statusDoc
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc.Model != "mistral/auto" {
		t.Errorf("model = %q, want mistral/auto", doc.Model)
	}
	if len(doc.Recent) != 1 {
		t.Fatalf("recent = %d, want 1", len(doc.Recent))
	}
	if doc.Recent[0].Provider != "mistral" || doc.Recent[0].Skipped != 1 || doc.Recent[0].Millis != 412 {
		t.Errorf("first note = %+v", doc.Recent[0])
	}
	// The status document carries no Claude subscription data at all.
	b, _ := json.Marshal(doc)
	if strings.Contains(string(b), "claude_events") {
		t.Errorf("status carries Claude counters: %s", b)
	}
}

func TestStatusStaysBehindTheSessionToken(t *testing.T) {
	_, srv, _ := statusServer(t)
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/tsunagi/status", nil)
	req.Host = strings.TrimPrefix(srv.URL, "http://")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatal("status answered without the session token")
	}
}

func TestStatusKeepsOnlyTheNewestNotes(t *testing.T) {
	rt, _, get := statusServer(t)
	for i := 0; i < maxRecent+5; i++ {
		rt.recordRequest(events.Event{Time: time.Now(), Provider: "p", Model: "p/m", Status: 200})
	}
	resp := get("/tsunagi/status")
	defer resp.Body.Close()
	var doc statusDoc
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Recent) != maxRecent {
		t.Errorf("recent = %d, want %d", len(doc.Recent), maxRecent)
	}
}

func TestStatusCarriesOpenCircuits(t *testing.T) {
	rt, _, get := statusServer(t)
	for i := 0; i < circuitFails; i++ {
		rt.healthNote("zai/glm", http.StatusTooManyRequests, 120)
	}
	resp := get("/tsunagi/status")
	defer resp.Body.Close()
	var doc statusDoc
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	h, ok := doc.Health["zai/glm"]
	if !ok || !h.Open {
		t.Fatalf("health = %+v, want an open circuit for zai/glm", doc.Health)
	}
}
