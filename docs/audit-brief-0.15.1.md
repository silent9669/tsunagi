# tsunagi — audit and refactor brief (v0.15.1)

You are picking up `tsunagi` (Go, `/Users/phucdang/Documents/02_Projects/tools/tsunagi`): a
local router that runs Claude Code against other providers' models, plus a Bubble Tea v2
tabbed TUI. The UI was rebuilt several times quickly. It works well enough to demo, but it
has accumulated a long list of real defects. **Your job is to audit, then refactor — not to
patch symptom by symptom.** Read the code before changing it, reproduce each defect below,
and fix them in a coherent form. Each item below was observed live on the maintainer's
machine unless it says "suspected".

Build/run: `go build -o .build/tsunagi-dev .` then run `./.build/tsunagi-dev` in tmux.
Tests: `go test -race ./...`, `e2e/run.sh`, `e2e/ui.sh` (writes `docs/ui/captures/*.txt`).
The e2e binary (`-tags e2e`) uses a file keychain under `$TSUNAGI_E2E_DIR` and **never**
probes the network (`workspace{noProbe: true}` in `appcmd.go`).

---

## A. Model verification is the worst defect — the list never finishes verifying

**Symptom.** A provider page (Token Harbor, 101 models) shows about 25 "not on tier", 4
"verified" and **77 "unverified" no matter how many times `r` is pressed.** The maintainer
reads this as "it still can not fetch".

**Measured root cause (reproduced at v0.15.1):**

1. `Refresh` in `workspace.go` calls four models concurrently, each with a **60 s** timeout
   (`probeTimeout` in `probe.go`). A slow model (observed: 2.5–8 s, and much slower when the
   provider throttles) occupies a worker slot while cheap instantaneous 4xx answers sit
   behind it.
2. `shortlist` (`workspace.go:~395`) takes the **first N in list order**, not the cheapest or
   the most useful. So the same first 24 models are probed every time; models 25..101 are
   **never probed, ever**. Pressing `r` re-probes the same 24.
3. On 429 the probe returns `Unverified` with a note *and caches it for 7 days*. There is no
   retry/backoff, no "rate limited" state the UI can show, and no distinction between "we
   asked and it failed" and "we never asked" — both render as `unverified`.
4. `Refresh` calls `forgetProvider()` first, so a press of `r` **discards every previous
   answer** and the good results flicker away while the slow ones hang.
5. Probe concurrency was measured: 8 in flight = 24 probes in ~5 s; **12 in flight makes the
   provider answer 429 with a 24-minute Retry-After**; 4 in flight starves on slow models.
   `probeWorkers = 8` in `verify.go` is right, but the timeout and scheduling are not.
   Also check whether the real `/models` list order is itself alphabetical (it appears to be),
   which makes "first N" a systematically bad sample.

**What "fixed" means (your call on design, but state it):**
- Every model in a provider's list reaches a definitive state (`verified` / `not on tier` /
  `no tools` / `transient`), or the UI says explicitly how many are still pending and why.
- A sweep makes forward progress each run (round-robin from where it stopped, or a priority
  order), and re-running does not throw away finished answers.
- Cheap failures (instant 4xx) free the slot immediately and do not jump the queue.
- Rate limiting is a first-class state with a retry-after, not a 7-day cached failure.
- Distinguish, in the data model, "never checked" from "checked and failed transiently".
- Bound total spend and say so in the UI (e.g. "verified 24 of 101 — press r for more").

---

## B. Layout / readability

1. **Columns cut at ~100 cells while the terminal is 120–160 wide** (`ContentWidth()` and the
   `min(v.W, 100)` clamps in every page). Model notes get truncated ("…") with half the
   screen empty. Decide one width policy and apply it everywhere.
2. **Sidebar data rows are verbose and unaligned**: `1 deepseek-v4-1-flash-1017 mistral
   unverified primary` is one padded string built with `fmt.Sprintf` in `home.go` (a
   `NodeNote`), so it cannot align with anything and wraps badly on narrow screens. It should
   be a real table row with cells.
3. **Provider page header** mixes a dim note line (`paid · anthropic · https://…`), a `KEYS`
   heading, account rows and an `ACTIONS`-free action list with no visual separation.
4. **Selection on the model list is invisible when it is off-screen**: the `↓ N more` footer
   hides the fact that the cursor is 40 rows down. Check `Table.reveal()` for jumps after
   `SetRows`.
5. **`Settings` group** overflows the sidebar: `⚙ Settings` lines up under a badge column that
   does not exist for it, and the badge column shifts when a badge appears/disappears.
6. **The `│` column separator sits at a fixed place** and does not align with the rule under
   the brand bar on every width (check 40/60/80/100/120/160 × 12/24/34/50).
7. **Footer hints wrap to two lines** at some widths (observed: `b · j/k move · enter choose …
   esc back`) because `Hints()` measures with `lipgloss.Width` but the app reserves rows for a
   single line. Clamp to one line and drop pairs.
8. **Icons** still read faint: they are coloured by `iconStyleFor`, but the *inactive* label
   is `th.Dim`, and several glyphs (`⌂ ≡ ◈ ▤ ◉ ✓ ⚙`) are not in every font. Verify in the
   maintainer's terminal (REX, `TERM_PROGRAM=rex`, xterm-256color) and consider a
   drawing-strategy that does not depend on the font (e.g. coloured single-cell blocks).

## C. Dialogs

1. Dialog width is capped at 76 (`dialogWidth`); on a 160-wide terminal that is fine, on 60 it
   is 56, but the **inner content is not measured**, so long model names + state + note
   overflow the border (see the `Change model` capture).
2. `DialogWithFooter` builds the footer by splicing a row into the output of `Dialog`; it
   assumes `Dialog` returned a bottom border and never checks. Refactor into one dialog
   renderer with `title`, `body []string`, `footer string`, and an inner-width calculation.
3. The **remove-key prompt** and the **key form** use different box shapes and different
   key handling from the add-target dialog. Unify key handling: Enter = primary action, Esc =
   cancel, y/n only where a destructive confirm exists.

## D. Interaction and flow

1. **Plan row → provider** (added in 0.15.1) opens a dialog titled `Change model`, but
   `esc` from the model list goes back to the *provider list inside the dialog* instead of
   closing the dialog. Two escapes are needed. That is wrong: from a plan-row edit there is
   no provider list to return to.
2. The same dialog **lists models already in the plan** with the dim note "already in the
   plan" — fine — but if *every* model of that provider is already in the plan the user is
   stuck with an empty choice and no message about it.
3. **`enter` on the plan's `+ Add target` row** and `a` do the same thing, but the row also
   exists when the dialog is closed only; check both paths.
4. **Search** (`/`) starts empty and rebuilds the list on every keystroke via `RankMatch`
   across ~315 providers — measure the latency; it may be the reason search feels laggy.
5. **`q` always quits**, including while a dialog is open. A dialog should swallow `q`.
6. **Watch tab is empty forever**: `workspace.traffic()` returns `nil` for health and its
   third return value is never populated (`snap.Health` is always nil). Either wire the
   router's circuit state into it (needs a live router handle from the app) or remove the tab.

## E. Providers / keys

1. The Providers badge counts keyed providers only (fixed) — but the **`READY` group still
   hides local servers** while `LOCAL` shows them separately; verify the grouping rules match
   what a user expects.
2. **Keyless providers** (`kilo`, `openrouter` free tier) are shown as "no key" and can never
   become ready, even though the router can use them with no credential (`OptionalKey`).
   Decide: give the user an explicit "use keyless" action, or keep them hidden from the add
   dialog and say why.
3. **`d` removes every key of a provider** and strips its plan targets. There is no
   per-account removal and no undo. State this in the confirm dialog (it does) but also in the
   docs.
4. `NextAccount` and `storedKeyCount` disagree about what counts as an account
   (`labelOf("")` handling) — test adding a third key to one provider.

## F. Setup / theme

1. In the setup preview the theme change is visible, but **icon colour changes are nearly
   invisible** because the preview icons are one cell wide and coloured in a `Dim` row.
   Make the preview show a larger, clearly-coloured sample.
2. `ui.icon_color` is stored and read, but **changing the theme does not re-derive the theme
   used by the already-built pages** until setup finishes (check `finishSetup` vs `setTab`).
3. The intro plays on every launch when `anim` is true. Offer a "skip intro" setting or only
   play it when the setup wizard is about to run.

## G. Router / correctness (not TUI)

1. `claude_req` path is untouched and must stay that way (never rewrite Anthropic's request).
2. A combo target answering **404/403 fails through; 400 does not** (`forward.go`). Verify
   with `e2e/run.sh` and the fail-through tests; do not widen it without a test.
3. `statusDoc` carries `recent` and `health`; `health` is only populated by `healthSnapshot()`
   from the router's own state. Check the mod (`internal/modplugin/mod/hooks/register.js`)
   still matches the document it reads (`GET /<token>/tsunagi/status`).
4. **Untrusted text**: model ids and notes are sanitised in `cleanModelText` at the workspace
   layer, but `Table`/`Dialog` render whatever they are given. Consider sanitising at the
   render boundary (`shell`) so a future caller cannot reintroduce escape injection.

## H. Engineering hygiene

1. Several dead fields/messages remain after the rewrites: `Snapshot.Version` is set but the
   app shows `Version` from `app.Version`; `Tab.Status`? check; `modelsDoneMsg` handling;
   `PlanBackend`/`UpdateBackend` optional interfaces — confirm every page type is built and
   used. Run `go vet`, `staticcheck` if available, and remove what is unused.
2. Tests are dense but UI-level; there is no test for "the model list eventually stops saying
   unverified" (section A). Add one with a fake backend that returns transients, rate limits
   and successes, asserting the convergence rules you choose.
3. `e2e/ui.sh` takes ~8 minutes and has timing sleeps everywhere; it is brittle (many
   `sleep 0.6`). Consider waiting on screen predicates (it already does in a few places).

---

## Deliverable

1. A short written audit: for each section, what is actually wrong in the code (file:line),
   and which of the items above are real vs. not reproducible.
2. A refactor plan for the parts that need it (strong candidates: the model-verification
   pipeline; a single dialog renderer; a single row/table data path instead of per-page
   `fmt.Sprintf` strings; the width policy).
3. The refactor itself, in commits that each keep `go test -race ./...` green, with
   `e2e/run.sh` and `e2e/ui.sh` green at the end. Add tests for each fixed defect.
4. Ship it: bump the version, tag, let CI publish the cask, and verify with
   `brew upgrade --cask tsunagi` + a live run.

Do not introduce new dependencies. Keep the router's request path byte-for-byte identical for
Claude targets.
