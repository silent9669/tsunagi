# TUI v1

Agreed design after grilling. Scope: **the interface only**. The router, translators, keychain and launch path are unchanged work.

## What tsunagi is

Pick a provider, then one of its models, launch Claude Code on it, never touch Claude Code's own config. Fallback order is set in the interface, because an account running out of quota mid-session is the actual problem.

`ANTHROPIC_BASE_URL` and the model env stay scoped to the child process (`launch.go` already does this). Nothing is written to `~/.claude` by the picker.

## Screens

No menu, no wizard, no stepper, no settings screen.

### 1. Home — the default screen once a model is saved

The saved launch model is remembered and shown as the chain it will run. Enter starts Claude Code straight away; `Change model` opens the provider picker with the cursor on the saved provider. A first run, or a cleared model, opens the provider picker instead.

```
  tsunagi                                                     claude ✓ · 7 ready

      (sea)

    SAVED SETUP
  ❯   Mistral · zai-glm-5-4                    primary
      Token Harbor · deepseek-v4.1-flash:free  fallback

      → Start Claude Code
      Change model
```

### 2. Providers

Normal-mode list of names only, grouped by what the user can do next. Ready providers first, then saved chains, free offers, plans, paid APIs and local servers.

```
  tsunagi                                                                  Providers

    READY
  ❯ Mistral
    Kilo Gateway

    FREE
    OpenRouter
```

- Keyed providers sort before keyless firehoses.
- Saved chains stay below ready providers so they do not hijack provider search; chains containing Claude targets are not offered here.
- Enter or `l` opens a usable provider's models. A provider that needs a key opens the masked key form. ChatGPT points at its sign-in instead.
- Access state is carried by the group, so a row is only the name: no badges, no price prose, no endpoints.

### 3. Models — scoped to the chosen provider

The breadcrumb carries the provider; rows are model names only, without the repeated provider prefix or a context note.

```
  tsunagi                                                       Providers › Mistral

  MODELS · 38
  ❯ mistral-large-latest
    devstral-2512
    + Add another key
```

The list is fetched from the provider itself when the screen opens (`MODELS · fetching…` until it answers), so it holds what the stored key can serve now; the catalogue fills gaps and stays visible when the provider cannot be reached. An empty answer leaves a `Fetch this provider's models` row to retry. `+ Add another key` stores a second key for the same provider under the next account name (`provider.2`, `provider.3`); the router tries every account of a target before it moves to the next target. `h` or escape returns to providers. The picker never offers the user's Claude subscription as a target.

### 4. Chain — opens on a model pick

```
  1  zai/glm-5.3                    primary
  2  kimi-code/k3.1-pro             fallback
  + Add fallback
  → Start session
```

Up to three targets. Saving writes them as a single named entry; the router's existing failover does the rest. This replaces authoring `combos` by hand. `a` opens the fallback browser: the provider list first, then that provider's models, name only; a provider without a key opens its key form on the way. The chain is kept while the browser is open, escape walks back out, and existing targets are not offered again. `J`/`K` reorder targets (`[` and `]` remain aliases), `d` or `x` removes a fallback, and enter on a target or the start row saves. The primary cannot be removed because it is the chain itself.

### Keys

Normal mode is the default. `j`/`k` or arrows move, `l` or enter opens, `h` or escape goes back, `gg`/`G` jump top and bottom, `ctrl+d`/`ctrl+u` move half pages and `ctrl+f`/`ctrl+b` whole pages. `/` or `i` enters search; escape returns to normal mode with the query preserved, and escape again clears it. Mouse clicks, wheel, PgUp/PgDown, Home and End still work. There is no footer key legend; actions that are not ordinary list rows are visible rows themselves.

### 5. Card — between picker and Claude Code

Sea art, then `starting on zai/glm-5.3 → kimi-code/k3.1-pro`. Enter or 600ms, then the terminal belongs to Claude Code (Q13a).

## Decisions

| # | Decision |
|---|---|
| Q1 | Provider first, then model: choose at launch, not `/model` in session |
| Q3 | Built for one expert user |
| Q6 | `tsunagi` opens the picker, always |
| Q7 | JSON is the only structural config; keys via short hidden `tsunagi login <provider>` |
| Q8 | One model at a time, fallback order authored in the TUI |
| Q9 | Kill list, `watch` and `usage` kept |
| Q10 | Art on the card, dense colour-coded screens after |
| Q11 | Per-pick chain, up to three targets |
| Q12 | Keep tiers in JSON; drop `scenarios`, Claude subscription targets and `claude_fallback` from the surface |
| Q13 | Card is a ~600ms confirmation |
| Q14 | Enter commits and saves |
| Q15 | `doctor` runs invisibly at launch, surfaces only when broken |
| Q16 | Choose a built-in/catalogue provider, then its key if needed; custom gateways stay on `tsunagi add` |
| Q17 | Rewrite the `models.go` view, keep its plumbing |

## Kill list

Delete: home menu, providers browser (`internal/tui/app/providers.go`, 1789 lines), plans screen, settings screen, free screen, models two-stage screen, wizard, `internal/tui/dash`, hand-off screens, `look` preview screen, `import opencode` screen.

Keep: `internal/tui` primitives (theme, list, input, components), the art package for the card, `internal/tui/app/models.go` data plumbing (`ModelChoice`, live model feed, merge).

## Steps

1. Define the picker, chain and card types plus a `Backend` that offers providers/models and writes a chain → verify: `go build`, fake backend test per screen
2. Picker screen: provider search, provider-scoped models, status pills → verify: swatch test at 9 widths × 11 heights (the existing `sizes_test.go` sweep)
3. Chain screen: add/remove/reorder three targets, save → verify: writes the expected config, router routes it
4. Card + launch wiring: picker → chain → card → `launch()` → verify: `launch_env_test.go` still green; env scoped to child
5. Delete the killed screens and their tests → verify: `go build ./... && go test ./...`
6. Set default theme `colour`, verify against `NO_COLOR` and `--plain` → verify: existing theme tests

## Not in this work

Web tools are currently failing in this environment (every call returns `tsunagi: combo free/auto has no usable target` — the web tools appear to route through tsunagi and the combo has no keys). No external research was available; this design comes from the code and the grilling session. Worth fixing separately if you want websearch back.

## Done (2026-11-21)

All six steps landed; `go test -race ./...`, `make e2e` and `make e2e-ui` pass.

- `internal/tui/app/pick.go`, `chain.go`, `card.go`: the three screens.
- `pick_backend.go`: `PickModels`, `PickProviders`, `SaveChain`, `PollStates`.
- `config.SetCombo`: writes one combo, preserving the others.
- Deleted: `home.go`, `providers.go`, `more.go`, `models.go`, `screens.go` and their tests — 3,400 lines of screens.
- `backend.go` cut from 810 to ~210 lines: `Snapshot`, `Status`, `SaveKey`, `runImport`.
- `tsunagi setup` is now an alias of `tsunagi login <provider>`; the wizard is gone.
- `e2e/ui.sh` rewritten for picker → chain → card → launch.

### Two behaviour changes worth knowing

**Provider rows do not write stubs.** A config `providers` entry is a *custom* provider and `config.Load` requires a `base_url`, so `{"zai": {}}` is invalid. Built-in and catalogue providers already exist and only need a key; an unknown custom gateway still belongs to `tsunagi add`.

**The wordmark only draws on the launch card.** It used to be on the home screen; the picker is now the first screen and stays dense, so the art moved to the one moment it decorates rather than competes.

### Updates after v1

- The picker was reworked provider-first: providers are the default screen, enter drills into a provider-scoped model list and escape walks back. There is no separate provider/model tab mode.
- The interface is now vim-modal rather than always typing into search: `/` or `i` opens search, normal mode owns `j/k`, `h/l`, `gg/G` and ctrl paging keys. Footer key legends were removed; chain actions are visible rows.
- The Claude subscription row is no longer offered. Saved chains containing Claude targets are hidden from the picker, although existing config semantics remain for compatibility.
- Choosing a provider that needs a key opens a small masked key form. Browser sign-in providers such as ChatGPT are not given a misleading key prompt.
- The picker auto-refreshes a stale catalogue in the background and probes usable providers for live models the catalogue does not list. Models that cannot serve Claude Code well (non-chat endpoints, and models the catalogue marks as lacking tool calling) are filtered; `tsunagi models --all` still shows everything.
- Combo rows expand into their existing targets when edited. Saving can never write a combo inside itself or nest one combo inside another.
- Explicit `claude/claude-*` combo targets remain a config/router compatibility feature and reuse the client login without storing or copying it; the picker does not surface them.
- A saved launch model now opens on the Home screen instead of the picker, with the chain and a one-enter start (Q6 superseded).
- Provider rows are names only; the group already carries access state. Model rows carry no context note, and fallbacks are chosen provider first, then model.
- The model screen fetches that provider's live list on open and offers `+ Add another key`, storing extra keys as `provider.2`, `provider.3`; the router tries every account of a target before the next fallback.
