package router

import (
	"encoding/json"
	"io"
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

// TestStatusReportsUsagePerProvider: the session pane shows each provider's
// running total beside its health, so the status document carries it. It
// counts requests, the tokens the replies reported, failures and the
// accounts passed over, per provider and account, in the order they were
// first used.
func TestStatusReportsUsagePerProvider(t *testing.T) {
	rt, _, get := statusServer(t)
	at := time.Now()
	rt.recordRequest(events.Event{Time: at, Provider: "groq", Account: "groq", Status: 200, Millis: 120, In: 100, Out: 20})
	rt.recordRequest(events.Event{Time: at, Provider: "groq", Account: "groq", Status: 200, Millis: 90, In: 50, Out: 5})
	rt.recordRequest(events.Event{Time: at, Provider: "groq", Account: "groq.work", Status: 429, Millis: 30, Skipped: 1})
	rt.recordRequest(events.Event{Time: at, Provider: "mistral", Account: "mistral", Status: 200, Millis: 400, In: 7, Out: 3})
	// A request refused before it reached a provider belongs to none.
	rt.recordRequest(events.Event{Time: at, Provider: "", Status: 400})

	resp := get("/tsunagi/status")
	var doc struct {
		Usage []struct {
			Provider string `json:"provider"`
			Account  string `json:"account"`
			Requests int    `json:"requests"`
			In       int    `json:"in"`
			Out      int    `json:"out"`
			Failures int    `json:"failures"`
			Skipped  int    `json:"skipped"`
			LastMS   int64  `json:"last_ms"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(doc.Usage) != 3 {
		t.Fatalf("usage = %+v, want three provider and account pairs", doc.Usage)
	}
	want := []struct {
		provider, account                    string
		requests, in, out, failures, skipped int
		lastMS                               int64
	}{
		{"groq", "groq", 2, 150, 25, 0, 0, 90},
		{"groq", "groq.work", 1, 0, 0, 1, 1, 0},
		{"mistral", "mistral", 1, 7, 3, 0, 0, 400},
	}
	for i, w := range want {
		got := doc.Usage[i]
		if got.Provider != w.provider || got.Account != w.account || got.Requests != w.requests ||
			got.In != w.in || got.Out != w.out || got.Failures != w.failures || got.Skipped != w.skipped || got.LastMS != w.lastMS {
			t.Errorf("usage[%d] = %+v, want %+v", i, got, w)
		}
	}
}

// TestUsageIsSafeToReadWhileRequestsArrive: the status reader polls the
// document while requests are being recorded. Run with -race.
func TestUsageIsSafeToReadWhileRequestsArrive(t *testing.T) {
	rt, _, get := statusServer(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			resp := get("/tsunagi/status")
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}()
	for i := 0; i < 200; i++ {
		rt.recordRequest(events.Event{Provider: "groq", Account: "groq", Status: 200, In: i})
	}
	<-done
}
