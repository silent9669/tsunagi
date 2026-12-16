package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/silent9669/tsunagi/internal/catalog"
	"github.com/silent9669/tsunagi/internal/config"
	"github.com/silent9669/tsunagi/internal/free"
	"github.com/silent9669/tsunagi/internal/plans"

	"github.com/silent9669/tsunagi/internal/tui/app"
)

// pickModels is the launch-model list the picker shows: Claude itself, every
// configured combo, then the catalogue models of providers that have a key.
// Providers with no key are listed greyed as "no key" rather than hidden, so
// the picker answers "why can't I pick this" without a second command.
func (b backend) PickModels() []app.PickRow {
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	models := map[string][]string{}
	for _, e := range catalog.Load() {
		models[e.ID] = e.Models
	}
	var out []app.PickRow
	out = append(out, app.PickRow{
		Name: "", Label: "Claude (your subscription)", State: app.StateReady,
		Note: "default", Used: 100,
	})
	var combos []string
	for n := range cfg.Combos {
		combos = append(combos, n)
	}
	sort.Strings(combos)
	for _, n := range combos {
		out = append(out, app.PickRow{
			Name: n, Label: n, State: app.StateReady,
			Note: comboNote(cfg.Combos[n]), Used: 50,
		})
	}
	for _, row := range b.Snapshot().Providers {
		st := app.StateReady
		if !row.Ready {
			if row.Keyless {
				st = app.StateFree
			} else {
				st = app.StateNoKey
			}
		}
		for _, m := range models[row.Name] {
			note := ""
			if c, ok := catalog.Caps(row.Name, m); ok && c.Context > 0 {
				note = itoa(c.Context/1000) + "k"
			}
			out = append(out, app.PickRow{
				Name: row.Name + "/" + m, Label: row.Name + "/" + m,
				Prov: row.Name, State: st, Note: note,
			})
		}
	}
	return out
}

func comboNote(c config.Combo) string {
	switch len(c.Targets) {
	case 0:
		return "combo, empty"
	case 1:
		return "combo, 1 target"
	}
	return "combo, " + itoa(len(c.Targets)) + " targets"
}

// PickProviders is the Add a provider section: catalogue and built-in names,
// marked with the group the Providers screen used to show.
func (b backend) PickProviders() []app.ProviderStub {
	cfg, err := config.Load()
	if err != nil {
		return nil
	}
	regIDs := map[string]free.Entry{}
	for _, e := range free.Registry() {
		regIDs[e.ID] = e
	}
	var out []app.ProviderStub
	seen := map[string]bool{}
	for _, p := range cfg.All() {
		if seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		stub := app.ProviderStub{Name: p.Name, HasKey: ready(p) > 0}
		switch {
		case p.Local:
			stub.Kind = "local"
		case regIDs[p.Name].ID != "":
			stub.Kind = "free"
		default:
			if _, ok := plans.Find(p.Name); ok {
				stub.Kind = "plan"
			} else {
				stub.Kind = "paid"
			}
		}
		out = append(out, stub)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// SaveChain writes an ordered target list as a combo named after its head,
// and points the launch model at it. One target is saved as a plain model, so
// the common case keeps a readable config.
func (b backend) SaveChain(targets []string) error {
	if len(targets) == 0 {
		return config.SetKey(config.Path(), "model", nil)
	}
	head := targets[0]
	if len(targets) == 1 {
		return config.SetKey(config.Path(), "model", head)
	}
	name := head
	if i := strings.Index(head, "/"); i > 0 {
		name = head[:i] + "/auto"
	}
	if err := config.SetCombo(config.Path(), name, targets); err != nil {
		return err
	}
	return config.SetKey(config.Path(), "model", name)
}

// AddProviderStub is what choosing a name in "Add a provider" does. A
// built-in or catalogue provider needs no entry: it is already routable, and
// the picker's pill turns green once `tsunagi login` stores its key. An
// unknown name is rejected, because a custom provider needs a base URL and
// that is `tsunagi add`'s job.
func (b backend) AddProviderStub(name string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	for _, p := range cfg.All() {
		if p.Name == name {
			if p.BaseURL == "" {
				return fmt.Errorf("%s has no endpoint: add it with tsunagi add %s <url>", name, name)
			}
			return nil
		}
	}
	return fmt.Errorf("no provider %q; list the names with tsunagi providers", name)
}

// PollStates re-reads which providers have a key, so the picker's pills can
// refresh after a login without a full reload.
func (b backend) PollStates() map[string]app.State {
	out := map[string]app.State{}
	for _, row := range b.Snapshot().Providers {
		switch {
		case row.Ready:
			out[row.Name] = app.StateReady
		case row.Keyless:
			out[row.Name] = app.StateFree
		default:
			out[row.Name] = app.StateNoKey
		}
	}
	return out
}

// itoa avoids pulling strconv into a file that only needs this.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
