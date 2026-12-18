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
◆ tsunagi 0.13.0 · claude ✓ · Mistral ready                    Plan
  Home           CHANNEL  mistral/mistral-large-latest +1 fallback
  Plan     2     ─────────────────────────────────────────────────────────
  Providers 4    ❯  1  mistral-large-latest      mistral      verified    primary
  Usage             2  deepseek-v4.1-flash:free  tokenharbor  verified    fallback 1
  Watch             ACTIONS
  Status    1!      + Add target
                    → Start session  saves the plan and starts Claude Code
 1-6 tabs · tab next tab · j/k move · space grab · J/K swap · a add · enter start · q quit
```

| Tab | What it is |
| --- | --- |
| Home | The saved channel: what a session would start on, and one key to start it |
| Plan | The ordered targets a session runs through. The only place order changes |
| Providers | Every provider, its accounts and keys, and what each key can serve |
| Usage | Traffic per provider and account, from the router's own events |
| Watch | Target health (circuit state, failures, latency) and the recent requests |
| Status | The launch checks, each with the action that repairs it |

The sidebar marks what needs attention: `2` targets in the plan, `4` ready
providers, `1!` a failing check, and `edited` when the plan differs from what
is saved. On a narrow terminal the sidebar collapses to a tab strip.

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
- The primary cannot be removed; it is the channel. Choose another model
  instead, which replaces it.

### Keys

`1`-`6` jump to a tab, `tab` cycles, `j`/`k` move, `g`/`G` jump, `ctrl+d`
and `ctrl+u` move half pages, `ctrl+f` and `ctrl+b` whole pages, `q` quits
from any tab. On Providers, `enter` opens the highlighted provider, `l`
(or `tab`, or `→`) moves the focus between the list and the detail pane,
`a` adds a key to the provider showing, `d` removes the provider's keys (all
of them, after a `y`/`n` confirmation), and `r` re-checks its models. Typing in a
key field never triggers a tab jump.

## Model checks

Picking a model without sending a request is what produced the 400s. The
check has two parts, and both are cached:

1. **Entitlement.** `GET /models` with the stored key: what this key is
   offered at all.
2. **Capability.** One 24-token request that carries an `echo` tool, sent for
   the shortlist only: at most `verifyProbeMax` (12) models, four at a time,
   each with a 20-second timeout and no redirects.

A provider's own list is shown in the order it sent, and verification only
marks a row: it never reorders the list, so a check cannot make rows jump under
the cursor. A provider is fetched when it is opened (`enter`) or on `r`. There
is no automatic fetch on a tab switch: that path started a fetch the window
never showed, so it was removed rather than half-fixed.

A row is `verified`, `no tools`, `not on tier` (the provider's own words are
kept as the note), `unverified`, or `checking`. Answers are cached per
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
- **Claude**: requests this session sent to Anthropic.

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
