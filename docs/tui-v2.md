# TUI v2

What replaced the five-screen picker. Scope: the interface, the model checks
around it, and the in-session pane. The router's failover, the three
translators, the keychain and the launch env keep their old behaviour unless
a section below says otherwise.

## Why v1 was replaced

v1 was `home -> providers -> models -> chain -> card`: five full-screen
transitions to set one thing up, and the chain screen could only reorder with
`J`/`K`, which also lost the cursor after the move. Picking a model sent no
request at all, so a model the key's tier could not serve surfaced as a 400
in the middle of a session, and failover did not fire on it.

v2 is one workspace. A sidebar of tabs, a body that never moves, and a hint
row that lists exactly the keys the focused region accepts.

## The tabs

```
◆ tsunagi 0.15.0 · claude ✓                                               Home
                   PLAN
❯ ⌂ Home           1  mistral-large-latest  mistral  verified  primary
  ☰ Plan     2    2  deepseek-v4.1-flash:free  tokenharbor  verified  fallback 1
  ◈ Providers 4   SESSION
  ▤ Usage        ❯ → Start Claude Code  saves the plan and starts a session
  ✓ Status
 1-5 tabs · tab next tab · j/k move · enter start · q quit
```

| Tab | What it is |
| --- | --- |
| Home | The dashboard: the plan, and the only place a session starts |
| Plan | The ordered targets a session runs through. The only place order changes |
| Providers | Every provider, its keys, config and models, in one column |
| Usage | Traffic per provider and account, from the router's own events |
| Status | The launch checks, each with the action that repairs it |

The sidebar has a bright, bold glyph per tab (its colour and style are chosen
in setup: `solid` heavy glyphs by default, `line` thin glyphs, or `badge` a
glyph in a filled block), comfortable spacing as
the default (a blank row between tabs and table rows), a rule
alongside the body, and marks what needs attention: `2` targets in the plan,
`2` keyed providers, `1!` a failing check, and `edited` when the plan differs
from what is saved. The provider badge counts providers with a key of their
own; a local server that needs no key is not one of them. On a narrow terminal the sidebar collapses to a tab strip.

The layout is two columns: the navigation sidebar and one main page. A page
never splits itself into a second pane; opening something replaces the main
page, and `esc` goes back.

**Home** opens with the cursor on `→ Start Claude Code`: one enter saves the
plan and launches. Its plan lines follow edits made in Plan before they are
saved. With no targets, Home offers `Open Plan` instead.

**Plan** edits the target list. `enter` on a target opens that target's
provider, with its models, to change the model in place: the row keeps its
position and the change is saved. `a` or `+ Add target` opens the target dialog:
choose a provider (search field focused, ready providers only), then one of
its models (filterable). A provider with no known models is fetched on the
spot. A duplicate is refused. `d` removes any target, primary included, so the
plan can be emptied; Start then has nothing to run until a target is added.
Plan never starts a session.

**Providers** is one list; `enter` opens a provider's page and starts fetching
its models immediately. The page shows its endpoint, keys, models and actions:
`a` stores a key, `d` removes every key of that provider after a `y`/`n`
confirmation, `r` re-checks the models. `/` searches the provider list or the
page's models. `esc` goes back to the list. Every dialog is a centred box with
its title and its keys.

Removing a provider's keys also takes that provider's targets out of the plan:
a removed provider does not stay behind in the plan or on Home.

**Settings** shows the current appearance and version, offers `Run setup
again` (theme, icon colour, icons, spacing, animation, boot intro) and
`Check for updates` (asks GitHub for the latest release and says whether to
upgrade).

Pasting works in every field: a clipboard paste arrives as its own message
(`tea.PasteMsg`), not as key presses, and is forwarded to the field. The key
form, the provider and model filters and the add-target filter all take it.

### Intro and setup

With animation on, `tsunagi` opens with a boot screen: the wordmark and the
moving sea for about a second; any key skips it. On a first run (no completed
setup in the config) the setup wizard follows: six steps — theme, icon
colour, icons, spacing, animation and boot intro — with a live preview drawn
in the highlighted theme and icon set. Its choices are written to `ui.theme`,
`ui.icon_color`, `ui.icons`, `ui.spacing`, `ui.anim` and `ui.intro`, and setup
is marked complete so it is not shown again; `Settings` can reopen it. The
sidebar and action icons draw in the chosen icon colour. `ui.icons` is
`solid`, `line` or `badge`; `ui.spacing` is `comfortable` or `compact`.

### Reordering

Order is the whole point of a plan, so the one gesture that changes it does
not depend on vim modes:

- **space** picks the selected row up; `j`/`k` (or the arrows) carry it,
  **space** drops it, **esc** puts it back.
- `J`/`K` swap one step, with the cursor following, for a one-place change.
- The cursor always stays on the row you moved, so a second press moves the
  same target. (v1 re-selected by row value, which pointed at a different row
  after the swap.)
- A role is derived from position, never stored: the top row is `primary`
  whatever it used to be.
- Any target can be removed, primary included; the plan may be empty.

### Keys

`1`-`6` jump to a tab, `tab` cycles, `j`/`k` move, `g`/`G` jump, `ctrl+d`
and `ctrl+u` move half pages, `ctrl+f` and `ctrl+b` whole pages, `q` quits
from any tab. Typing in a search field, a key field or a dialog never triggers
a tab jump.

## Model checks

Picking a model without sending a request is what produced the 400s. The
check has two parts, and both are cached:

1. **Entitlement.** `GET /models` with the stored key: what this key is
   offered at all.
2. **Capability.** One 24-token request that carries an `echo` tool, sent for
   the shortlist only: at most `verifyProbeMax` (24) models, eight at a time,
   each with a 60-second timeout and no redirects. Measured on a real
   provider, 24 probes take about five seconds; at twelve in flight the same
   provider starts answering 429, so eight is the working number. The longer
   timeout is what lets slow models answer at all: at twenty seconds they
   timed out and stayed unverified.

The provider list gives every row a state column (`ready`, `no key`,
`sign-in`) in a colour, with the count or note after it, and a blank row
separates the groups.

A provider's own list is shown in the order it sent, and verification only
marks a row: it never reorders the list, so a check cannot make rows jump under
the cursor. Opening a provider (`enter`) fetches its models automatically; `r`
re-checks them. The add-target dialog fetches a provider whose models are not
known yet.

A row is `verified`, `no tools`, `not on tier` (the provider's own words are
kept as the note), `sign in` (the provider wants a signed-in account; the
page shows its sign-in link and `r` checks those first), `no answer`,
`unverified`, or `checking`. Answers are cached per
account and model in `verified.json` under the cache directory for seven days,
so a key pasted once is not re-probed on every launch. `r` forgets them and
checks again. A key is only probed when it is stored, and `noProbe` keeps the
e2e builds from spending anything.

The router got one matching change: a combo target that answers **404 or
403** falls through to the next target instead of ending the request, because
that is what a tier the key does not have looks like. **400 stays the
client's**: a malformed request fails the same way everywhere, so spending a
fallback on it would only hide the fault. A single target still returns the
provider's own error unchanged.

## The mod: a pane inside the session

tsunagi now ships a Claude Code **mod**, and passes it to the Claude Code it
starts with `--plugin-dir`. A plain `claude` never loads it: the mod is
unpacked per session under `~/Library/Caches/tsunagi/mod-<pid>/claude-mod`,
handed to that one child, and swept when the pid is gone.

`/tsunagi` opens it. It draws three tabs:

- **Route**: the channel, and the last few requests with their status and time.
- **Health**: each target's circuit — ready, failing, open until when, latency.
- **Usage**: each provider's running total since the session began — requests,
  the tokens its replies reported, failures, and the accounts passed over.

An earlier revision of this document listed a Claude tab in place of Usage.
The mod never had one.

It reads the router's own status through the session token
(`GET /<token>/tsunagi/status`), which carries no prompt text and no
credential. It never reads Claude Code's files or settings, and outside a
tsunagi session it stays completely inert: the module's first act is to look
for `ANTHROPIC_BASE_URL` and return if it is absent.

`TSUNAGI_NO_MOD=1` leaves the mod out of a launch.

## Decisions

| # | Decision |
| --- | --- |
| Q1 | One workspace with tabs, not a sequence of screens |
| Q2 | Grab-and-carry and a plain swap for order; both through the same shift |
| Q3 | Roles derived from position, never stored |
| Q4 | Verification at key paste, cached for a week, re-checked on `r` |
| Q5 | A shortlist is probed instead of the whole catalogue: spend stays bounded |
| Q6 | 404/403 on a combo target falls through; 400 does not |
| Q7 | The panel is a Claude Code mod, not a second process or an overlay |
| Q8 | The mod is session-scoped via `--plugin-dir`, so a plain `claude` is untouched |
| Q9 | Enter always starts, even mid-carry; `q` always quits |
| Q10 | Cursor movement stops at the list edges instead of wrapping |
| Q11 | Removing a provider removes every key it holds, after one confirmation |
| Q12 | Two columns only: navigation sidebar and one main page |
| Q13 | Start lives on the dashboard, never in Plan |
| Q14 | Providers has `/` search; Enter opens a page that auto-fetches models |
| Q15 | Icons on tabs and buttons on UTF-8 terminals, plain text otherwise |
| Q16 | Removing a provider's keys also removes its targets from the plan |
| Q17 | Boot intro (animated, skippable; own switch) and first-run setup for theme, icon colour, icons, spacing, animation |
| Q18 | Settings tab: appearance, run setup again, check for updates |
| Q19 | Enter on a plan row changes that model through its provider page |
| Q20 | Probe budget 24 models × 8 in flight, 60s each, so most of a list gets a real answer |

## Files

- `internal/tui/shell`: layout, sidebar, hints, `Table` (selection by ID,
  grab mode, shift), `Sized` for resize. Tested across 9 widths × 11 heights.
- `internal/tui/app`: the six pages, the root that owns tabs and launch.
- `internal/modplugin`: embeds and unpacks the mod.
- `internal/router/status.go`: the read-only status endpoint.
- `verify.go`, `probe.go`: the cache and the capability probe.
- `e2e/ui.sh`: every flow above in real tmux panes, captured to
  `docs/ui/captures`.

## Notes for the next change

- The old `internal/tui/app` screens and their tests are gone, along with
  `pick_backend.go`. `chain_save.go` keeps the combo naming rules, and
  `backend.go` keeps key storage and capability filtering.
- `internal/tui/dash` is still used by `tsunagi watch`; the workspace's Watch
  tab reads the same events directly.
- A page that captures text implements `Typing() bool`, so the tab keys leave
  the keyboard alone while it is typing.
