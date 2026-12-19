package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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

	if got, _, _ := probeOne(ctx, p, "good", "good-model"); got != app.Verified {
		t.Errorf("good-model = %v, want verified", got)
	}
	if got, note, _ := probeOne(ctx, p, "good", "text-only"); got != app.NoTools {
		t.Errorf("text-only = %v (%s), want no tools", got, note)
	}
	if got, note, _ := probeOne(ctx, p, "good", "paid-only"); got != app.Blocked {
		t.Errorf("paid-only = %v (%s), want blocked", got, note)
	}
	if !strings.Contains(mustProbeNote(t, p, "good", "paid-only"), "tier") {
		t.Error("a tier block should keep the provider's own words")
	}
	if got, note, _ := probeOne(ctx, p, "bad", "good-model"); got != app.Blocked || !strings.Contains(note, "invalid key") {
		t.Errorf("a bad key = %v (%s), want blocked with the provider's words", got, note)
	}
}

func mustProbeNote(t *testing.T, p provider.Provider, key, model string) string {
	t.Helper()
	_, note, _ := probeOne(context.Background(), p, key, model)
	return note
}

// TestProbeIsCachedAndReused keeps the spend to one request per model: the
// answer is written as it lands, and removing the key is what forgets it.
func TestProbeIsCachedAndReused(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	fp := &fakeProvider{allowed: map[string]bool{"m1": true, "m2": true}}
	srv := httptest.NewServer(fp.handler())
	defer srv.Close()
	p := fakeProv(srv.URL)
	ctx := context.Background()

	for range probeEach(ctx, p, "fake", "good", []string{"m1", "m2"}) {
	}
	if got := fp.hits.Load(); got != 2 {
		t.Fatalf("probed %d models, want 2", got)
	}
	if st, _, ok := modelState("fake", "m1"); !ok || st != app.Verified {
		t.Fatalf("cached state = %v ok=%v, want verified", st, ok)
	}
	if st, _, ok := modelState("fake", "m2"); !ok || st != app.Verified {
		t.Fatalf("m2 not cached: %v %v", st, ok)
	}
	// a settled answer is not asked again while it stands
	if got := pending([]app.Model{{ID: "m1"}, {ID: "m2"}, {ID: "m3"}}, cachedStates("fake"), time.Now()); len(got) != 1 || got[0] != "m3" {
		t.Fatalf("pending = %v, want just the model with no answer", got)
	}
	if err := forgetAccounts("fake"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := modelState("fake", "m1"); ok {
		t.Fatal("forgetAccounts left the cached answer in place")
	}
}

// TestPendingCarriesOnWhereTheLastSweepStopped is the rule that fixes a list
// which never finishes verifying: a sweep asks the models with no answer,
// never-asked ones first, at most verifyProbeMax of them, so the next sweep
// starts on the models the one before did not reach.
func TestPendingCarriesOnWhereTheLastSweepStopped(t *testing.T) {
	var models []app.Model
	for i := 0; i < 101; i++ {
		models = append(models, app.Model{ID: fmt.Sprintf("m%03d", i)})
	}
	now := time.Now()
	answers := map[string]verified{}
	var asked []string
	seen := map[string]bool{}
	for sweep := 0; sweep < 5; sweep++ {
		for _, id := range pending(models, answers, now) {
			if seen[id] {
				t.Fatalf("sweep %d asked %s a second time", sweep+1, id)
			}
			seen[id] = true
			asked = append(asked, id)
			answers[id] = verified{State: app.Verified, At: now}
		}
	}
	if len(asked) != 101 {
		t.Fatalf("five sweeps asked %d models, want all 101", len(asked))
	}
	if asked[0] != "m000" || asked[len(asked)-1] != "m100" {
		t.Fatalf("the sweeps did not run in list order: first %s, last %s", asked[0], asked[len(asked)-1])
	}
}

// TestPendingLeavesARateLimitedModelAlone is the other half: a transient
// answer holds its model back until the retry time, and after that the
// model is asked again.
func TestPendingLeavesARateLimitedModelAlone(t *testing.T) {
	now := time.Now()
	models := []app.Model{{ID: "ok"}, {ID: "limited"}, {ID: "down"}}
	answers := map[string]verified{
		"ok":      {State: app.Verified, At: now},
		"limited": {State: app.Transient, At: now, Retry: now.Add(time.Hour)},
		"down":    {State: app.Transient, At: now, Retry: now.Add(-time.Second)},
	}
	got := pending(models, answers, now)
	if len(got) != 1 || got[0] != "down" {
		t.Fatalf("pending = %v, want only the model whose retry time has passed", got)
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

// TestProbeClassifiesSignInRequired: a provider that answers "you need to
// sign in" is not a tier block. It gets its own state, so the page can point
// at the sign-in page and r can check again after the user has signed in.
func TestProbeClassifiesSignInRequired(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{
				"message": "You need to sign in to use this model",
			}})
		}))
		got, note, retry := probeOne(context.Background(), fakeProv(srv.URL), "", "m")
		srv.Close()
		if got != app.SignIn {
			t.Errorf("status %d: state = %v, want sign in", status, got)
		}
		if !strings.Contains(strings.ToLower(note), "sign in") {
			t.Errorf("status %d: note = %q, want the provider's words", status, note)
		}
		if !retry.IsZero() {
			t.Errorf("status %d: sign-in answer carried a retry time %s", status, retry)
		}
	}
}

// TestPendingPutsSignInModelsFirst: after signing in, r must check the
// models that asked for it before the rest.
func TestPendingPutsSignInModelsFirst(t *testing.T) {
	now := time.Now()
	models := []app.Model{{ID: "never-asked"}, {ID: "wants-signin"}, {ID: "rate-limited"}}
	answers := map[string]verified{
		"wants-signin": {State: app.SignIn, At: now},
		"rate-limited": {State: app.Transient, At: now, Retry: now.Add(time.Hour)},
	}
	got := pending(models, answers, now)
	if len(got) != 2 || got[0] != "wants-signin" || got[1] != "never-asked" {
		t.Errorf("pending = %v, want the sign-in model first, then the never-asked one", got)
	}
}

// TestCachedSignInAnswerBecomesTheSignInState: an answer cached before the
// sign-in state existed said "not on tier" for a message that asks for a
// sign-in. Reading the cache turns it into the sign-in state, so the page
// shows the link and the next sweep checks it again.
func TestCachedSignInAnswerBecomesTheSignInState(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_ = rememberModels("fake", map[string]verified{
		"m1": {State: app.Blocked, At: time.Now(), Note: "You need to sign in to use this model"},
		"m2": {State: app.Blocked, At: time.Now(), Note: "model not available on your plan tier"},
		"m4": {State: app.SignIn, At: time.Now(), Note: "You need to sign in to use this model"},
	})
	got := cachedStates("fake")
	if got["m1"].State != app.SignIn {
		t.Errorf("cached sign-in note state = %v, want sign in", got["m1"].State)
	}
	if got["m2"].State != app.Blocked {
		t.Errorf("a real tier block = %v, want not on tier", got["m2"].State)
	}
	if got["m4"].State != app.SignIn {
		t.Errorf("a stored sign-in answer is missing from the cache read: %v", got["m4"].State)
	}
	models := []app.Model{{ID: "m1"}, {ID: "m2"}, {ID: "m3"}, {ID: "m4"}}
	p := pending(models, got, time.Now())
	seen := map[string]bool{}
	for _, id := range p {
		seen[id] = true
	}
	if len(p) < 2 || !seen["m1"] || !seen["m4"] || p[len(p)-1] == "m2" {
		t.Errorf("pending = %v, want the sign-in models first and the tier block not first", p)
	}
}
