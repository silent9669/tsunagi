package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/silent9669/tsunagi/internal/config"
	"github.com/silent9669/tsunagi/internal/free"
	"github.com/silent9669/tsunagi/internal/keychain"
	"github.com/silent9669/tsunagi/internal/opencode"
	"github.com/silent9669/tsunagi/internal/plans"
	"github.com/silent9669/tsunagi/internal/provider"

	"github.com/silent9669/tsunagi/internal/tui/app"
)

// backend implements app.Backend on top of the existing commands' logic.
type backend struct{}

var appVersion = version

// Snapshot reports the providers the launch checks care about: whether
// Claude is installed, whether each provider has a key, and the saved model.
func (backend) Snapshot() app.Snapshot {
	var snap app.Snapshot
	snap.ConfigPath = config.Path()
	if p, err := claudeBin(); err == nil {
		snap.ClaudePath = p
	}
	cfg, err := config.Load()
	if err != nil {
		return snap
	}
	regIDs := map[string]free.Entry{}
	for _, e := range free.Registry() {
		regIDs[e.ID] = e
	}
	seen := map[string]bool{}
	add := func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		row := app.ProviderRow{Name: name}
		for _, p := range cfg.All() {
			if p.Name == name {
				row.Ready = p.Local || hasAccount(p, "") || ready(p) > 0
				break
			}
		}
		switch {
		case name == "anthropic":
			row.Group = "plan"
			row.Ready = true
		case regIDs[name].ID != "":
			row.Group = "free"
			row.Keyless = regIDs[name].Access == free.Keyless
		default:
			if _, ok := plans.Find(name); ok {
				row.Group = "plan"
			} else {
				row.Group = "paid"
			}
		}
		snap.Providers = append(snap.Providers, row)
	}
	for _, p := range cfg.Providers {
		add(p.Name)
	}
	for _, p := range cfg.Catalog {
		add(p.Name)
	}
	for _, e := range free.Registry() {
		add(e.ID)
	}
	snap.LaunchModel = cfg.Model
	return snap
}

// Status reports setup problems in launch-check order; an empty result means
// the session can start.
func (backend) Status() []app.StatusRow {
	var out []app.StatusRow
	for _, r := range doctorChecks() {
		out = append(out, app.StatusRow{Name: r.name, OK: r.ok, Detail: r.detail})
	}
	return out
}

// SaveKey stores a provider key: keychain first, then the key index.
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
			if err := keychain.Set(account, key); err != nil {
				return err
			}
			config.SetKeyed(account, true, pinHost(cfg, p))
			return nil
		}
	}
	return fmt.Errorf("unknown provider %q", providerName)
}

// ProbeLocals reports which local providers answer; the picker uses it to
// hide a local provider that is installed but not running.
func (backend) ProbeLocals(ctx context.Context) <-chan map[string]bool {
	var locals []provider.Provider
	for _, p := range provider.Builtin() {
		if p.Local {
			locals = append(locals, p)
		}
	}
	if len(locals) == 0 {
		return nil
	}
	ch := make(chan map[string]bool, 1)
	go func() {
		defer close(ch)
		out := map[string]bool{}
		for _, p := range locals {
			out[p.Name] = probeLocal(ctx, p)
		}
		select {
		case ch <- out:
		case <-ctx.Done():
		}
	}()
	return ch
}

// probeLocal reports whether the provider's endpoint answers within 300 ms.
func probeLocal(ctx context.Context, p provider.Provider) bool {
	ctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	u := strings.TrimRight(p.BaseURL, "/") + "/v1/models"
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return false
	}
	client := &http.Client{Timeout: 300 * time.Millisecond}
	resp, err := client.Do(req)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) {
			return false
		}
		if _, derr := net.DialTimeout("tcp", req.URL.Host, 200*time.Millisecond); derr == nil {
			return true
		}
		return false
	}
	resp.Body.Close()
	return true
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
