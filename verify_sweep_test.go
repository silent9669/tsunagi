package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/silent9669/tsunagi/internal/tui/app"
)

// sweepProvider is a local provider whose /models lists n models and whose
// probe answers come from a callback. A local provider needs no key, so the
// test reaches the real Refresh without the keychain.
type sweepProvider struct {
	mu       sync.Mutex
	asked    map[string]int // probes sent per model
	inFlight int
	peak     int
	n        int
	srv      *httptest.Server
}

func newSweepProvider(t *testing.T, n int, answer func(model string) (int, map[string]string, string)) *sweepProvider {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	sp := &sweepProvider{asked: map[string]int{}, n: n}
	order := make([]string, n)
	for i := range order {
		order[i] = fmt.Sprintf("model-%03d", i)
	}
	sp.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			data := make([]map[string]string, n)
			for i, m := range order {
				data[i] = map[string]string{"id": m}
			}
			json.NewEncoder(w).Encode(map[string]any{"data": data})
			return
		}
		var b struct{ Model string }
		json.NewDecoder(r.Body).Decode(&b)
		sp.mu.Lock()
		sp.inFlight++
		sp.peak = max(sp.peak, sp.inFlight)
		sp.asked[b.Model]++
		sp.mu.Unlock()
		defer func() { sp.mu.Lock(); sp.inFlight--; sp.mu.Unlock() }()
		status, header, body := answer(b.Model)
		for k, v := range header {
			w.Header().Set(k, v)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(sp.srv.Close)
	dir := filepath.Join(os.Getenv("HOME"), ".config", "tsunagi")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := `{"providers":[{"name":"fake","base_url":"` + sp.srv.URL + `","dialect":"anthropic","local":true}]}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return sp
}

func (sp *sweepProvider) probes() (total, distinct int) {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	for _, c := range sp.asked {
		total += c
		distinct++
	}
	return total, distinct
}

func (sp *sweepProvider) peakInFlight() int {
	sp.mu.Lock()
	defer sp.mu.Unlock()
	return sp.peak
}

// drain runs one sweep to the end and answers the provider's model list.
func drain(t *testing.T, ctx context.Context, name string) []app.Model {
	t.Helper()
	w := workspace{}
	ch := w.Refresh(ctx, name)
	if ch == nil {
		t.Fatal("Refresh returned nil, so this test proves nothing")
	}
	for range ch {
	}
	return w.Models(name)
}

func tally(models []app.Model) map[app.Verify]int {
	out := map[app.Verify]int{}
	for _, m := range models {
		out[m.Verify]++
	}
	return out
}

// TestSweepReachesEveryModel is the defect in the brief: a provider page
// showed the same 24 models checked and the other 77 "unverified" however
// many times r was pressed. Each sweep must carry on from where the last
// stopped, and a finished answer must never be thrown away.
func TestSweepReachesEveryModel(t *testing.T) {
	sp := newSweepProvider(t, 101, func(string) (int, map[string]string, string) {
		return http.StatusOK, nil, `{}`
	})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	for sweep := 1; sweep <= 5; sweep++ {
		got := tally(drain(t, ctx, "fake"))
		if total, distinct := sp.probes(); total != distinct {
			t.Fatalf("sweep %d: %d probes to %d distinct models, so a model was asked twice", sweep, total, distinct)
		}
		if got[app.Unverified] == 0 {
			if sweep < 4 {
				t.Fatalf("sweep %d: nothing left unverified after %d sweeps, want 4 (24 a sweep for 101 models)", sweep, sweep)
			}
			return
		}
		if got[app.Verified] != min(sweep*verifyProbeMax, 101) {
			t.Fatalf("sweep %d: verified = %d, want %d", sweep, got[app.Verified], min(sweep*verifyProbeMax, 101))
		}
	}
	t.Fatal("five sweeps still left models unverified")
}

// TestSweepKeepsAnswersItAlreadyHas: pressing r again must not clear the
// answers the last sweep paid for.
func TestSweepKeepsAnswersItAlreadyHas(t *testing.T) {
	sp := newSweepProvider(t, 101, func(string) (int, map[string]string, string) {
		return http.StatusOK, nil, `{}`
	})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	drain(t, ctx, "fake")
	if total, _ := sp.probes(); total != verifyProbeMax {
		t.Fatalf("first sweep sent %d probes, want %d", total, verifyProbeMax)
	}
	drain(t, ctx, "fake")
	total, distinct := sp.probes()
	if total != 2*verifyProbeMax || distinct != 2*verifyProbeMax {
		t.Fatalf("two sweeps: %d probes to %d distinct models, want %d to %d (no repeats, nothing forgotten)",
			total, distinct, 2*verifyProbeMax, 2*verifyProbeMax)
	}
}

// TestSweepKeepsAnswersWhenCancelled: leaving the page stops the sweep
// asking anything more, and the answers it already has stay cached.
func TestSweepKeepsAnswersWhenCancelled(t *testing.T) {
	release := make(chan struct{})
	sp := newSweepProvider(t, 101, func(string) (int, map[string]string, string) {
		<-release
		return http.StatusOK, nil, `{}`
	})
	ctx, cancel := context.WithCancel(context.Background())
	w := workspace{}
	ch := w.Refresh(ctx, "fake")
	if ch == nil {
		t.Fatal("Refresh returned nil")
	}
	// Let the first wave of probes land, then cancel mid-sweep.
	go func() {
		time.Sleep(150 * time.Millisecond)
		close(release)
	}()
	time.Sleep(300 * time.Millisecond)
	cancel()
	for range ch {
	}
	if total, distinct := sp.probes(); total != distinct {
		t.Fatalf("a cancelled sweep repeated a model: %d probes to %d distinct", total, distinct)
	}
	if sp.peakInFlight() > probeWorkers {
		t.Fatalf("%d probes in flight at once, want at most %d", sp.peakInFlight(), probeWorkers)
	}
	if total, _ := sp.probes(); total > verifyProbeMax {
		t.Fatalf("a cancelled sweep sent %d probes, want at most %d", total, verifyProbeMax)
	}
}

// TestSweepTreatsARateLimitAsLater is the rule for 429s: a rate-limited
// model is marked as asked, left alone until its retry time, and asked
// again once it has passed. It is never stored as a permanent failure.
func TestSweepTreatsARateLimitAsLater(t *testing.T) {
	var mu sync.Mutex
	down := true
	sp := newSweepProvider(t, 30, func(string) (int, map[string]string, string) {
		mu.Lock()
		d := down
		mu.Unlock()
		if d {
			return http.StatusTooManyRequests, map[string]string{"Retry-After": "45"}, `{"error":{"message":"rate limited"}}`
		}
		return http.StatusOK, nil, `{}`
	})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	got := tally(drain(t, ctx, "fake"))
	if got[app.Transient] != verifyProbeMax {
		t.Fatalf("after a rate-limited sweep: transient = %d, want %d (asked, not failed)", got[app.Transient], verifyProbeMax)
	}
	if got[app.Unverified] != 30-verifyProbeMax {
		t.Fatalf("never-asked models = %d, want %d", got[app.Unverified], 30-verifyProbeMax)
	}
	// The provider recovers, but the retry time has not passed: the sweep
	// moves on to the models it has not asked yet instead of retrying.
	mu.Lock()
	down = false
	mu.Unlock()
	got = tally(drain(t, ctx, "fake"))
	if got[app.Verified] != 6 || got[app.Transient] != 24 {
		t.Fatalf("second sweep: verified=%d transient=%d, want 6 and 24 (the held-back models were asked again too early)",
			got[app.Verified], got[app.Transient])
	}
	if total, _ := sp.probes(); total != 30 {
		t.Fatalf("two sweeps sent %d probes, want 30: a rate-limited model was asked again before its retry time", total)
	}
}

// TestSweepRetryTimeFollowsTheProvider: Retry-After is honoured as sent
// inside the bounds, and cut to the upper bound above them, so a provider
// asking for a day does not lock a model away.
func TestSweepRetryTimeFollowsTheProvider(t *testing.T) {
	for _, c := range []struct {
		retryAfter string
		want       time.Duration
	}{
		{"45", 45 * time.Second},
		{"1440", 24 * time.Minute},
		{"86400", retryMax},
		{"", retryMin},
		{"not-a-number", retryMin},
	} {
		t.Setenv("HOME", t.TempDir())
		sp := newSweepProvider(t, 30, func(string) (int, map[string]string, string) {
			return http.StatusTooManyRequests, map[string]string{"Retry-After": c.retryAfter}, `{}`
		})
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		before := time.Now()
		drain(t, ctx, "fake")
		cancel()
		v, ok := cachedStates("fake")["model-000"]
		if !ok || v.State != app.Transient {
			t.Fatalf("Retry-After %q: state=%v ok=%v, want transient", c.retryAfter, v.State, ok)
		}
		if wait := v.Retry.Sub(before); wait < c.want-5*time.Second || wait > c.want+5*time.Second {
			t.Fatalf("Retry-After %q: retry in %s, want about %s", c.retryAfter, wait, c.want)
		}
		if sp.peakInFlight() > probeWorkers {
			t.Fatalf("Retry-After %q: %d probes in flight, want at most %d", c.retryAfter, sp.peakInFlight(), probeWorkers)
		}
	}
}

// keylessChecked stands up a provider that answers with no key, in the
// user's config, and reports whether the workspace will check it.
func keylessChecked(t *testing.T, chosen bool) bool {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			fmt.Fprint(w, `{"data":[{"id":"a"},{"id":"b"},{"id":"c"}]}`)
			return
		}
		if r.Header.Get("Authorization") != "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{}`)
	}))
	t.Cleanup(srv.Close)
	dir := filepath.Join(os.Getenv("HOME"), ".config", "tsunagi")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := `{"providers":[{"name":"kilo","base_url":"` + srv.URL + `","dialect":"anthropic"}]`
	if chosen {
		cfg += `,"keyless":["kilo"]`
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return workspace{}.Refresh(context.Background(), "kilo") != nil
}

// TestAKeylessProviderIsCheckedOnlyByChoice is the backend half of the
// rule: a provider that answers with no key is not checked until the config
// records that the user chose it.
func TestAKeylessProviderIsCheckedOnlyByChoice(t *testing.T) {
	if keylessChecked(t, false) {
		t.Fatal("a keyless provider was checked before the user chose to use it")
	}
	if !keylessChecked(t, true) {
		t.Fatal("a keyless provider the user chose was not checked with no key")
	}
}
