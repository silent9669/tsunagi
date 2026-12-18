package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/silent9669/tsunagi/internal/provider"
	"github.com/silent9669/tsunagi/internal/tui/app"
)

// fakeProvider is a provider whose key is entitled to one tier of models.
type fakeProvider struct {
	allowed map[string]bool
	noTools map[string]bool
	hits    atomic.Int32 // probes run concurrently; the count must be safe
}

func (f *fakeProvider) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/models"):
			var ids []string
			for id := range f.allowed {
				ids = append(ids, id)
			}
			json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]string{{"id": ids[0]}},
			})
			return
		case r.Method == http.MethodPost:
			f.hits.Add(1)
			if r.Header.Get("Authorization") != "Bearer good" {
				w.WriteHeader(http.StatusUnauthorized)
				json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": "invalid key"}})
				return
			}
			var body struct {
				Model string `json:"model"`
				Tools []any  `json:"tools"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			if !f.allowed[body.Model] {
				w.WriteHeader(http.StatusNotFound)
				json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{
					"message": "model " + body.Model + " is not available on your plan tier",
				}})
				return
			}
			if f.noTools[body.Model] && len(body.Tools) > 0 {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{
					"message": "this model does not support tools",
				}})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"id": "msg_1", "type": "message"})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
}

func fakeProv(url string) provider.Provider {
	return provider.Provider{Name: "fake", BaseURL: url, Dialect: provider.Anthropic}
}

// TestProbeClassifiesEntitlementAndTools is the check the user asked for: a
// key's own tier decides which models exist for it, and a model that cannot
// take tools is marked as such instead of failing once the session is live.
func TestProbeClassifiesEntitlementAndTools(t *testing.T) {
	fp := &fakeProvider{
		allowed: map[string]bool{"good-model": true, "text-only": true},
		noTools: map[string]bool{"text-only": true},
	}
	srv := httptest.NewServer(fp.handler())
	defer srv.Close()
	t.Setenv("HOME", t.TempDir()) // the cache is per HOME; keep it out of the real one
	p := fakeProv(srv.URL)
	ctx := context.Background()

	if got, _ := probeOne(ctx, p, "good", "good-model"); got != app.Verified {
		t.Errorf("good-model = %v, want verified", got)
	}
	if got, note := probeOne(ctx, p, "good", "text-only"); got != app.NoTools {
		t.Errorf("text-only = %v (%s), want no tools", got, note)
	}
	if got, note := probeOne(ctx, p, "good", "paid-only"); got != app.Blocked {
		t.Errorf("paid-only = %v (%s), want blocked", got, note)
	}
	if !strings.Contains(mustProbeNote(t, p, "good", "paid-only"), "tier") {
		t.Error("a tier block should keep the provider's own words")
	}
	if got, note := probeOne(ctx, p, "bad", "good-model"); got != app.Blocked || !strings.Contains(note, "invalid key") {
		t.Errorf("a bad key = %v (%s), want blocked with the provider's words", got, note)
	}
}

func mustProbeNote(t *testing.T, p provider.Provider, key, model string) string {
	t.Helper()
	_, note := probeOne(context.Background(), p, key, model)
	return note
}

// TestProbeIsCachedAndReused keeps the spend to one request per model: a
// second read answers from the cache, and only Refresh clears it.
func TestProbeIsCachedAndReused(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	fp := &fakeProvider{allowed: map[string]bool{"m1": true, "m2": true}}
	srv := httptest.NewServer(fp.handler())
	defer srv.Close()
	p := fakeProv(srv.URL)
	ctx := context.Background()

	probeModels(ctx, p, "fake", "good", []string{"m1", "m2"})
	if got := fp.hits.Load(); got != 2 {
		t.Fatalf("probed %d models, want 2", got)
	}
	if st, _, ok := modelState("fake", "m1"); !ok || st != app.Verified {
		t.Fatalf("cached state = %v ok=%v, want verified", st, ok)
	}
	// a second pass with the same shortlist would spend again; the caller
	// avoids it by reading modelState first, which is what Models does
	if st, _, ok := modelState("fake", "m2"); !ok || st != app.Verified {
		t.Fatalf("m2 not cached: %v %v", st, ok)
	}
	if err := forgetProvider([]string{"fake"}); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := modelState("fake", "m1"); ok {
		t.Fatal("forgetProvider left the cached answer in place")
	}
}

// TestShortlistIsCapped keeps one paste from sending hundreds of probes.
func TestShortlistIsCapped(t *testing.T) {
	var live []string
	for i := 0; i < 100; i++ {
		live = append(live, "m"+string(rune('a'+i%26)))
	}
	got := shortlist(live, nil)
	if len(got) != verifyProbeMax {
		t.Errorf("shortlist = %d, want %d", len(got), verifyProbeMax)
	}
	// without a live list, already-verified models are not probed again
	known := []app.Model{{ID: "done", Verify: app.Verified}, {ID: "todo", Verify: app.Unverified}}
	got = shortlist(nil, known)
	if len(got) != 1 || got[0] != "todo" {
		t.Errorf("shortlist = %v, want just the unverified model", got)
	}
}

// TestProbeBodyCarriesToolsForEveryDialect checks each translator's endpoint
// gets a request that actually exercises tool calling.
func TestProbeBodyCarriesToolsForEveryDialect(t *testing.T) {
	for _, d := range []provider.Dialect{provider.Anthropic, provider.OpenAIChat, provider.OpenAIResponses} {
		b := probeBody(provider.Provider{Dialect: d}, "m")
		if !strings.Contains(string(b), `"echo"`) {
			t.Errorf("%s probe carries no tool: %s", d, b)
		}
		if !strings.Contains(string(b), `"m"`) {
			t.Errorf("%s probe carries no model", d)
		}
	}
	p := provider.Provider{BaseURL: "https://api.example.com/v1", Dialect: provider.OpenAIChat}
	if got := probeEndpoint(p); got != "https://api.example.com/v1/chat/completions" {
		t.Errorf("chat endpoint = %q", got)
	}
	p.Dialect = provider.Anthropic
	if got := probeEndpoint(p); got != "https://api.example.com/v1/v1/messages" {
		t.Errorf("anthropic endpoint = %q", got)
	}
}

// TestProviderTextCannotEscape guards the note path: provider error text is
// untrusted, and it reaches both the terminal and the cache file.
func TestProviderTextCannotEscape(t *testing.T) {
	got := reasonOr("\x1b[2J\x1b]0;pwned\x07 model \u009b tier denied\r\n", "fallback")
	for _, bad := range []string{"\x1b", "\x07", "\r", "\n", "\u009b", "]0;"} {
		if strings.Contains(got, bad) {
			t.Errorf("note kept %q: %q", bad, got)
		}
	}
	if !strings.Contains(got, "tier denied") {
		t.Errorf("note lost the provider's words: %q", got)
	}
	long := reasonOr(strings.Repeat("é", 200), "fallback")
	if n := len([]rune(long)); n > 91 {
		t.Errorf("long note = %d runes, want a cut at 90", n)
	}
	if got := reasonOr("\x1b\x1b", "fallback"); got != "fallback" {
		t.Errorf("an empty note = %q, want the fallback", got)
	}
}

// TestStripEscapesCoversEveryForm checks the sequence forms a terminal acts
// on, not only the CSI one a test usually reaches for.
func TestStripEscapesCoversEveryForm(t *testing.T) {
	cases := map[string]string{
		"a\x1b[31mred\x1b[0m":       "ared",
		"t\x1b]0;title\x07u":        "tu",
		"t\x1b]0;title\x1b\\u":      "tu",
		"a\x1b(Bb":                  "ab", // charset selection, two bytes
		"a\x1b7b":                   "ab", // save cursor, one byte
		"plain text":                "plain text",
		"trailing\x1b":              "trailing",
		"\x1b[38;5;196mfull\x1b[0m": "full",
	}
	for in, want := range cases {
		if got := stripEscapes(in); got != want {
			t.Errorf("stripEscapes(%q) = %q, want %q", in, got, want)
		}
	}
}
