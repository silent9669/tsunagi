package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/silent9669/tsunagi/internal/catalog"
	"github.com/silent9669/tsunagi/internal/config"
	"github.com/silent9669/tsunagi/internal/keychain"
	"github.com/silent9669/tsunagi/internal/keyprefix"
	"github.com/silent9669/tsunagi/internal/opencode"
	"github.com/silent9669/tsunagi/internal/provider"
)

// e2eBuild is true only for the -tags e2e binary. A release binary must ignore
// TSUNAGI_E2E_DIR even when the shell still exports it, or every check and
// fetch silently turns itself off.
var e2eBuild = false

// backend holds the key, plan and probe logic; workspace is the app.Backend
// built on it.
type backend struct{}

// SaveKey stores a provider key: keychain first, then the key index. When
// the key carries a known provider prefix it must match the chosen provider;
// the pasted secret itself is never included in an error.
func (backend) SaveKey(providerName, account, key string) error {
	if account == "" {
		account = providerName
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	for _, p := range cfg.All() {
		if p.Name == providerName {
			if err := checkKeyProvider(providerName, key); err != nil {
				return err
			}
			if err := keychain.Set(account, key); err != nil {
				return err
			}
			config.SetKeyed(account, true, pinHost(cfg, p))
			return nil
		}
	}
	return fmt.Errorf("unknown provider %q", providerName)
}

// checkKeyProvider rejects a key whose known prefix belongs to another
// provider. Unknown prefixes pass: many providers use bare sk- keys.
func checkKeyProvider(providerName, key string) error {
	names, err := keyprefix.Check(key)
	if err != nil {
		return err // a Claude key belongs only to the user's Claude login
	}
	if !keyprefix.Known(providerName) {
		return nil
	}
	if len(names) > 0 && !slices.Contains(names, providerName) {
		return fmt.Errorf("this key looks like %s, not %s", strings.Join(names, " or "), providerName)
	}
	return nil
}

// SyncCatalog refreshes the provider catalogue in the background when it is
// missing or older than a day. A nil channel means the cache is already
// fresh. The picker stays on built-in data until the completion message
// arrives; startup is never blocked on the network.
func (backend) SyncCatalog(ctx context.Context) <-chan error {
	if e2eBuild && os.Getenv("TSUNAGI_E2E_DIR") != "" {
		return nil // e2e supplies its own catalogue fixture
	}
	if !catalog.Stale(24 * time.Hour) {
		return nil
	}
	ch := make(chan error, 1)
	go func() {
		defer close(ch)
		client := &http.Client{Timeout: 20 * time.Second}
		_, err := catalog.Sync(client, catalog.URL)
		select {
		case ch <- err:
		case <-ctx.Done():
		}
	}()
	return ch
}

// liveChatModels fetches a provider's own model list and keeps the models
// Claude Code can hold a tool conversation with.
func liveChatModels(ctx context.Context, cfg config.Config, p provider.Provider) []string {
	key := ""
	if !p.Local {
		k, err := fetchKey(cfg, p)
		if err != nil {
			return nil
		}
		key = k
	}
	models, err := liveModels(ctx, p, key)
	if err != nil {
		return nil
	}
	var chat []string
	for _, model := range models {
		if codingCapableModel(p.Name, model) {
			chat = append(chat, model)
		}
	}
	return chat
}

// DetectProvider fetches one provider's live model list now, for the model
// screen the user just opened. Unlike the startup sweep it takes the time a
// real /models call needs. Nil means the provider cannot be fetched (no key,
// a sign-in provider, or the e2e build).
func (backend) DetectProvider(ctx context.Context, name string) <-chan map[string][]string {
	if e2eBuild && os.Getenv("TSUNAGI_E2E_DIR") != "" {
		return nil
	}
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	p, ok := findFreeProvider(cfg, name)
	if !ok || p.Name == "chatgpt" || !p.Ready() || !hasFreeKey(cfg, name) {
		return nil
	}
	ch := make(chan map[string][]string, 1)
	go func() {
		defer close(ch)
		probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		models := liveChatModels(probeCtx, cfg, p)
		if len(models) == 0 {
			return
		}
		select {
		case ch <- map[string][]string{name: models}:
		case <-ctx.Done():
		}
	}()
	return ch
}

// DetectModels discovers models for usable providers the catalogue cannot
// describe — local servers first among them — without blocking the picker.
// Keyed providers are probed even when the catalogue knows them, so new
// models appear before the next catalogue publication; keyless catalogues
// are not probed again.
func (backend) DetectModels(ctx context.Context) <-chan map[string][]string {
	if e2eBuild && os.Getenv("TSUNAGI_E2E_DIR") != "" {
		return nil // e2e must not probe the developer's real local servers
	}
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	catModels := map[string][]string{}
	for _, e := range catalog.Load() {
		catModels[e.ID] = e.Models
	}
	seen := map[string]bool{}
	keyedAccounts := config.Keyed()
	var candidates []provider.Provider
	for _, p := range cfg.All() {
		if seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		if p.Name == "chatgpt" || !p.Ready() {
			continue
		}
		keyedAccount := readyKeyed(p, keyedAccounts) > 0
		if !(p.Local || keylessProvider(p) || keyedAccount) {
			continue
		}
		if len(catModels[p.Name]) > 0 && !p.Local && !keyedAccount {
			continue
		}
		candidates = append(candidates, p)
	}
	if len(candidates) == 0 {
		return nil
	}
	ch := make(chan map[string][]string, 1)
	go func() {
		defer close(ch)
		out := map[string][]string{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan struct{}, 3)
		for _, p := range candidates {
			p := p
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				probeCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
				defer cancel()
				chat := liveChatModels(probeCtx, cfg, p)
				if len(chat) == 0 {
					return
				}
				mu.Lock()
				out[p.Name] = chat
				mu.Unlock()
			}()
		}
		wg.Wait()
		if len(out) == 0 {
			return
		}
		select {
		case ch <- out:
		case <-ctx.Done():
		}
	}()
	return ch
}

// runImport reads opencode's config and auth, plans, then saves providers and
// keys. It returns the added providers, the planned keys, the display rows and
// each provider's key outcome.
func runImport(cfg config.Config) ([]provider.Provider, map[string]string, []importRow, map[string]string, error) {
	ocs, found, err := opencode.ReadConfig(opencode.ConfigPaths())
	if err != nil {
		return nil, nil, nil, nil, err
	}
	auth, err := opencode.ReadAuth(opencode.AuthPath())
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if !found && len(auth) == 0 {
		return nil, nil, nil, nil, errors.New("no opencode config or logins found")
	}
	known := map[string]bool{}
	for _, p := range cfg.All() {
		known[p.Name] = true
	}
	adds, keys, rows := planImport(known, ocs, auth)
	if len(adds) > 0 {
		def, user, err := config.User(config.Path())
		if err != nil {
			return nil, nil, nil, nil, err
		}
		if err := config.Save(config.Path(), def, append(user, adds...)); err != nil {
			return nil, nil, nil, nil, err
		}
	}
	result := map[string]string{}
	for name, key := range keys {
		switch {
		case keychain.Has(name):
			result[name] = "kept (already stored)"
		default:
			if err := keychain.Set(name, key); err != nil {
				result[name] = "failed: " + err.Error()
				continue
			}
			config.SetKeyed(name, true, pinHostByName(cfg, name))
			result[name] = "imported"
		}
	}
	return adds, keys, rows, result, nil
}

// codingCapableModel filters models a coding session cannot use well. The
// catalogue's tool-call data wins when present; without it a name heuristic
// removes the obvious non-chat entries a /models endpoint returns.
func codingCapableModel(providerName, model string) bool {
	if c, ok := catalog.Caps(providerName, model); ok {
		return c.Tools
	}
	m := strings.ToLower(model)
	for _, bad := range []string{
		"embed", "ocr", "moderation", "rerank", "transcribe", "tts",
		"speech", "whisper", "voxtral", "fim", "classify",
	} {
		if strings.Contains(m, bad) {
			return false
		}
	}
	return true
}

// claudeModel is the backend sentinel for Claude Code's own subscription
// default. A chain may start on it, but no provider row offers it.
const claudeModel = "claude"
