package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/silent9669/tsunagi/internal/provider"
	"github.com/silent9669/tsunagi/internal/tui/app"
)

// verifyTTL is how long a settled answer stays trusted: verified, no tools
// and not on tier. A provider can change tiers, so the answer is re-checked
// eventually; Refresh re-checks it at once.
const verifyTTL = 7 * 24 * time.Hour

// verifyProbeMax caps how many models one sweep probes. Each probe is a real
// 24-token request on the user's own bill, which is why there is a cap at
// all. A sweep asks the models with no fresh answer, so pressing r again
// carries on from where the last one stopped instead of repeating it.
const verifyProbeMax = 24

// retryMin and retryMax bound how long a rate-limited model is left alone.
// The provider's own Retry-After is honoured between them: a long one is cut
// to an hour, because a sweep is the user's own choice, and a missing or
// very short one still holds the model back long enough to matter.
const (
	retryMin = 30 * time.Second
	retryMax = time.Hour
)

// verified is one account's cached answer about one model.
type verified struct {
	State app.Verify `json:"state"`
	At    time.Time  `json:"at"`
	Note  string     `json:"note,omitempty"`
	// Retry is when a transient answer may be asked again. Zero for a
	// settled answer, which stands until it ages out.
	Retry time.Time `json:"retry,omitempty"`
}

// fresh reports whether an answer still stands for what the screen shows: a
// settled one until it ages out, a sign-in one until it ages out, a
// transient one until its retry time passes. A sign-in answer is shown even
// though a sweep still checks it again (see pending).
func (v verified) fresh(now time.Time) bool {
	if v.State.Final() || v.State == app.SignIn {
		return now.Sub(v.At) <= verifyTTL
	}
	return v.State == app.Transient && now.Before(v.Retry)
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

// forgetAccounts drops every cached answer made by an account of a provider,
// so a removed key starts unverified and a new one is not trusted on its
// behalf. It is the one place an answer is discarded, and only removing a
// key calls it: a sweep never does.
func forgetAccounts(providerName string) error {
	verifyMu.Lock()
	defer verifyMu.Unlock()
	st := loadVerify()
	for acct := range st.Accounts {
		if baseOf(acct) == providerName {
			delete(st.Accounts, acct)
		}
	}
	return saveVerify(st)
}

// modelState is a model's cached answer for an account, if it still stands.
func modelState(account, model string) (app.Verify, string, bool) {
	v, ok := cachedStates(account)[model]
	if !ok {
		return app.Unverified, "", false
	}
	return v.State, v.Note, true
}

// cachedStates reads one account's answers that still stand, in a single
// pass. The models list calls this once instead of once per model.
func cachedStates(account string) map[string]verified {
	out := map[string]verified{}
	verifyMu.Lock()
	st := loadVerify()
	verifyMu.Unlock()
	now := time.Now()
	for model, v := range st.Accounts[account] {
		if !v.fresh(now) {
			continue
		}
		// An answer cached by a version before the sign-in state existed
		// said "not on tier" for a message that asks for a sign-in. Read
		// it as the sign-in state now, so the page shows the link and the
		// next sweep checks it again.
		if v.State == app.Blocked && needsSignIn(v.Note) {
			v.State = app.SignIn
			v.Retry = time.Time{}
		}
		out[model] = v
	}
	return out
}

// pending lists the models a sweep should ask now: those with no answer that
// still stands, never-asked ones first, then the ones a transient answer
// held back, oldest first. The list is cut to verifyProbeMax, so one sweep
// spends at most that many requests and the next starts where this stopped.
func pending(models []app.Model, answers map[string]verified, now time.Time) []string {
	var never, signin, expired []string
	for _, m := range models {
		a := answers[m.ID]
		// A sign-in answer stands for display, but a sweep always checks it
		// again first: after the user signs in, one press of r re-checks it.
		if a.fresh(now) && a.State != app.SignIn {
			continue
		}
		switch {
		case a.State == app.SignIn:
			signin = append(signin, m.ID)
		case a.At.IsZero():
			never = append(never, m.ID)
		default:
			expired = append(expired, m.ID)
		}
	}
	// Newest first among the expired, so a rate limit that cleared is asked
	// again before an answer that simply aged out.
	sort.SliceStable(expired, func(i, j int) bool {
		return answers[expired[i]].At.After(answers[expired[j]].At)
	})
	all := append(append(append([]string{}, signin...), never...), expired...)
	if len(all) > verifyProbeMax {
		all = all[:verifyProbeMax]
	}
	return all
}

// probeWorkers is how many probes run at once for one provider. The brief
// measured 12 in flight as the point a real provider answers 429.
const probeWorkers = 8

// probeEach asks each candidate and emits its answer as it lands, so the
// caller can redraw while the sweep runs. Each answer is written as it
// arrives, so a sweep that is cancelled keeps every answer it already has.
// A cancelled sweep stops asking: a worker that is waiting for a slot
// returns instead of sending another request.
func probeEach(ctx context.Context, p provider.Provider, account, key string, candidates []string) <-chan app.Verify {
	out := make(chan app.Verify)
	go func() {
		defer close(out)
		var wg sync.WaitGroup
		sem := make(chan struct{}, probeWorkers)
		for _, m := range candidates {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				wg.Wait()
				return
			}
			wg.Add(1)
			go func(m string) {
				defer wg.Done()
				defer func() { <-sem }()
				state, note, retry := probeOne(ctx, p, key, m)
				_ = rememberModels(account, map[string]verified{
					m: {State: state, At: time.Now(), Note: note, Retry: retry},
				})
				select {
				case out <- state:
				case <-ctx.Done():
				}
			}(m)
		}
		wg.Wait()
	}()
	return out
}
