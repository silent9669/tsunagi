package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/silent9669/tsunagi/internal/provider"
	"github.com/silent9669/tsunagi/internal/tui/app"
)

// verifyTTL is how long a verified model stays trusted. A provider can change
// tiers, so the answer is re-checked eventually; Refresh re-checks at once.
const verifyTTL = 7 * 24 * time.Hour

// verifyProbeMax caps how many models one key's paste probes. A model list
// can hold hundreds of entries, and each probe is a real request on the
// user's own bill, so only the shortlist is tried.
const verifyProbeMax = 12

// verified is one account's cached answer about one model.
type verified struct {
	State app.Verify `json:"state"`
	At    time.Time  `json:"at"`
	Note  string     `json:"note,omitempty"`
}

// verifyStore is the on-disk cache: account -> model -> answer. Account, not
// provider, because two keys on one provider can have different tiers.
type verifyStore struct {
	Accounts map[string]map[string]verified `json:"accounts"`
}

func verifyPath() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "tsunagi", "verified.json")
}

// verifyMu serializes read-modify-write on the cache file, which several
// probes may reach at once.
var verifyMu sync.Mutex

func loadVerify() verifyStore {
	st := verifyStore{Accounts: map[string]map[string]verified{}}
	b, err := os.ReadFile(verifyPath())
	if err != nil {
		return st
	}
	if json.Unmarshal(b, &st) != nil || st.Accounts == nil {
		return verifyStore{Accounts: map[string]map[string]verified{}}
	}
	return st
}

func saveVerify(st verifyStore) error {
	path := verifyPath()
	if path == "" {
		return nil
	}
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// rememberModel records one model's answer for one account.
func rememberModels(account string, answers map[string]verified) error {
	if len(answers) == 0 {
		return nil
	}
	verifyMu.Lock()
	defer verifyMu.Unlock()
	st := loadVerify()
	if st.Accounts[account] == nil {
		st.Accounts[account] = map[string]verified{}
	}
	for model, v := range answers {
		st.Accounts[account][model] = v
	}
	return saveVerify(st)
}

// modelState is a model's cached answer for an account, if it is still fresh.
func modelState(account, model string) (app.Verify, string, bool) {
	verifyMu.Lock()
	defer verifyMu.Unlock()
	v, ok := loadVerify().Accounts[account][model]
	if !ok {
		return app.Unverified, "", false
	}
	if time.Since(v.At) > verifyTTL {
		return app.Unverified, "", false // stale: treat as unknown until re-checked
	}
	return v.State, v.Note, true
}

// forgetProvider drops one provider's cached answers, so Refresh sees the
// provider's current truth rather than the last one.
func forgetProvider(accounts []string) error {
	verifyMu.Lock()
	defer verifyMu.Unlock()
	st := loadVerify()
	for _, a := range accounts {
		delete(st.Accounts, a)
	}
	return saveVerify(st)
}

// probeModels checks a shortlist of models against one account's key by
// sending the smallest request that still proves what a coding session needs.
// The provider's own /models answer is the entitlement gate; the probe is the
// tier and capability check. Answers are cached whatever the outcome.
func probeModels(ctx context.Context, p provider.Provider, account, key string, candidates []string) map[string]app.Verify {
	var mu sync.Mutex
	answers := map[string]verified{}
	out := map[string]app.Verify{}
	probePeer := func(model string) {
		state, note := probeOne(ctx, p, key, model)
		mu.Lock()
		out[model] = state
		answers[model] = verified{State: state, At: time.Now(), Note: note}
		mu.Unlock()
	}
	// Four at a time: fast enough for a shortlist, polite enough for a free
	// tier that meters concurrency.
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, m := range candidates {
		m := m
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			probePeer(m)
		}()
	}
	wg.Wait()
	_ = rememberModels(account, answers)
	return out
}

// cachedStates reads one account's answers in a single pass, treating a
// stale answer as unknown. The models list calls this once instead of once
// per model.
func cachedStates(account string) map[string]verified {
	out := map[string]verified{}
	verifyMu.Lock()
	st := loadVerify()
	verifyMu.Unlock()
	now := time.Now()
	for model, v := range st.Accounts[account] {
		if now.Sub(v.At) > verifyTTL {
			continue
		}
		out[model] = v
	}
	return out
}

// probeEach probes the shortlist and emits each answer as it lands, so the
// caller can redraw between probes instead of after all of them.
func probeEach(ctx context.Context, p provider.Provider, account, key string, candidates []string) <-chan app.Verify {
	out := make(chan app.Verify)
	go func() {
		defer close(out)
		var wg sync.WaitGroup
		sem := make(chan struct{}, 4)
		for _, m := range candidates {
			m := m
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				state, note := probeOne(ctx, p, key, m)
				_ = rememberModels(account, map[string]verified{
					m: {State: state, At: time.Now(), Note: note},
				})
				select {
				case out <- state:
				case <-ctx.Done():
				}
			}()
		}
		wg.Wait()
	}()
	return out
}
