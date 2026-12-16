# TUI v1

Agreed design after grilling. Scope: **the interface only**. The router, translators, keychain and launch path are unchanged work.

## What tsunagi is

Pick a model, launch Claude Code on it, never touch Claude Code's own config. Fallback order is set in the interface, because an account running out of quota mid-session is the actual problem.

`ANTHROPIC_BASE_URL` and the model env stay scoped to the child process (`launch.go` already does this). Nothing is written to `~/.claude`.

## Screens

Three. No menu, no wizard, no stepper, no settings screen.

### 1. Picker — the default screen

One always-focused search box. Two sections.

```
  tsunagi                                   claude ✓ · zai ✓ · kimi ✗

  › Search models…

  YOUR MODELS
  ❯ zai/glm-5.3                 zai        ● ready
    kimi-code/k3.1-pro          kimi       ● no key
    claude-sonnet-5-5           claude     ● ready     subscription
    free/auto                   combo      ● ready     3 targets

  ADD A PROVIDER
    openrouter                  free       ○ no key

  / search   ↑↓ move   tab section   ↵ start   q quit
```

- `YOUR MODELS` = configured and ready, most-recently-used first.
- `ADD A PROVIDER` = the catalogue, searchable, name only (Q16b).
- Status pill is the only colour that carries meaning: green `ready`, amber `no key`, red `out of quota`, blue `free`.

### 2. Chain — opens on a pick

```
  zai/glm-5.3                                       ● ready

  1  zai/glm-5.3                    primary
  2  kimi-code/k3.1-pro             fallback  2
  3  + add a target

  a add   d remove   ↑↓ move   ↵ save and start   esc back
```

Up to three targets. Saving writes them as a single named entry; the router's existing failover does the rest. This replaces authoring `combos` by hand.

### 3. Card — between picker and Claude Code

Sea art, then `starting on zai/glm-5.3 → kimi-code/k3.1-pro`. Enter or 600ms, then the terminal belongs to Claude Code (Q13a).

## Decisions

| # | Decision |
|---|---|
| Q1 | Model first: choose at launch, not `/model` in session |
| Q3 | Built for one expert user |
| Q6 | `tsunagi` opens the picker, always |
| Q7 | JSON is the only structural config; keys via short hidden `tsunagi login <provider>` |
| Q8 | One model at a time, fallback order authored in the TUI |
| Q9 | Kill list, `watch` and `usage` kept |
| Q10 | Art on the card, dense colour-coded screens after |
| Q11 | Per-pick chain, up to three targets |
| Q12 | Keep tiers in JSON; drop `scenarios` and `claude_fallback` from the surface |
| Q13 | Card is a ~600ms confirmation |
| Q14 | Enter commits and saves |
| Q15 | `doctor` runs invisibly at launch, surfaces only when broken |
| Q16 | Add a provider = pick a name from the catalogue, write the stub |
| Q17 | Rewrite the `models.go` view, keep its plumbing |

## Kill list

Delete: home menu, providers browser (`internal/tui/app/providers.go`, 1789 lines), plans screen, settings screen, free screen, models two-stage screen, wizard, `internal/tui/dash`, hand-off screens, `look` preview screen, `import opencode` screen.

Keep: `internal/tui` primitives (theme, list, input, components), the art package for the card, `internal/tui/app/models.go` data plumbing (`ModelChoice`, live model feed, merge).

## Steps

1. Define the three screen types and a `Backend` that offers models, writes a chain, writes a provider stub → verify: `go build`, fake backend test per screen
2. Picker screen: search over `YOUR MODELS` + catalogue, status pills, section tab → verify: swatch test at 9 widths × 11 heights (the existing `sizes_test.go` sweep)
3. Chain screen: add/remove/reorder three targets, save → verify: writes the expected config, router routes it
4. Card + launch wiring: picker → chain → card → `launch()` → verify: `launch_env_test.go` still green; env scoped to child
5. Delete the killed screens and their tests → verify: `go build ./... && go test ./...`
6. Set default theme `colour`, verify against `NO_COLOR` and `--plain` → verify: existing theme tests

## Not in this work

Web tools are currently failing in this environment (every call returns `tsunagi: combo free/auto has no usable target` — the web tools appear to route through tsunagi and the combo has no keys). No external research was available; this design comes from the code and the grilling session. Worth fixing separately if you want websearch back.

## Done (2026-11-21)

All six steps landed; `go test -race ./...`, `make e2e` and `make e2e-ui` pass.

- `internal/tui/app/pick.go`, `chain.go`, `card.go`: the three screens.
- `pick_backend.go`: `PickModels`, `PickProviders`, `SaveChain`, `PollStates`, `AddProviderStub`.
- `config.SetCombo`: writes one combo, preserving the others.
- Deleted: `home.go`, `providers.go`, `more.go`, `models.go`, `screens.go` and their tests — 3,400 lines of screens.
- `backend.go` cut from 810 to ~210 lines: `Snapshot`, `Status`, `SaveKey`, `ProbeLocals`, `runImport`.
- `tsunagi setup` is now an alias of `tsunagi login <provider>`; the wizard is gone.
- `e2e/ui.sh` rewritten for picker → chain → card → launch.

### Two behaviour changes worth knowing

**`Add a provider` does not write a stub.** A config `providers` entry is a *custom* provider and `config.Load` requires a `base_url`, so `{"zai": {}}` is invalid. Built-in and catalogue providers already exist and only need a key; an unknown name is rejected with a pointer to `tsunagi add`. The section stays useful as a searchable list of names and their state.

**The wordmark only draws on the launch card.** It used to be on the home screen; the picker is now the first screen and stays dense, so the art moved to the one moment it decorates rather than competes.
