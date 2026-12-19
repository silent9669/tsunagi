# tsunagi 0.15.1 — audit

The answer to `audit-brief-0.15.1.md`. Every row below was checked against the
code at `5ced652`, and where a claim could be run it was run: section A against
a fake provider through the real `Refresh`, the layout against rendered screens,
the key handling through the real `Update`. "Not reproduced" means exactly that:
the check described did not show the defect. It is not a claim that the brief is
wrong about what the maintainer saw.

Method notes, so the numbers can be trusted:

- Section A probes ran in the `-tags e2e` build (file keychain) with a private
  `HOME`, so the real login keychain and config were never touched.
- The live cache on the maintainer's machine was read (not written) for one fact:
  Token Harbor holds exactly 24 cached answers, 20 blocked and 4 verified.
- Nothing here was measured against a real provider. Latency, throttling and the
  icon rendering in the maintainer's terminal (REX) are outside what this audit
  could observe.

## A. Model verification

| Brief claim | Verdict | Evidence |
| --- | --- | --- |
| 2. First N in list order; the rest never probed | **Confirmed** | 101 models, instant answers: 24 probes to 24 distinct, 77 left "unverified". The catalogue list is sorted (Token Harbor: `sorted == true`), so the first 24 are `claude-*`. |
| 3. A 429 is cached as a failed check, 7 days | **Confirmed** | All-429 run: `model-000` cached `Unverified`, `ok=true`. Identical to "never asked". No `Retry-After` is read. |
| 4. `r` discards previous answers | **Confirmed (code)** | `workspace.go:363` calls `forgetProvider` before the first probe. |
| 6. No spend bound shown; no pending count | **Confirmed (code)** | The page shows per-row state only. |
| 1. A slow model holds a worker; cheap answers queue behind it | **Not reproduced** | 1 slow model in 10 (1.5 s): still 24 probes. Observed peak concurrency was 2–3, not 8, in every run. The cause of that low peak was not found. |
| 5. 8 workers is right; 12 triggers a 429 | **Not verified** | Needs a real provider. |
| 7. `/models` order is alphabetical | **Confirmed** | The catalogue entry is sorted. |

Two defects in the same pipeline that the brief does not list:

- **A refresh cannot be stopped.** Every caller passes `context.Background()`
  (`providers.go:717`, `plan.go:542`, `plan.go:649`), and `waitModels`/`nextModels`
  take a context and discard it (`app.go:518`). Leaving the page, or pressing `r`
  again, starts another sweep beside the first; none of them is ever cancelled.
- **`SaveKey` probes with a different function than `Refresh`.** `probeModels`
  (`verify.go:129`, 4 workers, no streaming, stores every answer at the end) runs
  when a key is pasted, while `probeEach` (8 workers, streaming) runs on refresh.
  Two schedulers, two worker counts, for the same job.

Also: `probeOne` returns one `Verify` plus a free-text note. There is no field for
"asked and failed for a reason that expires", which is why a rate limit has
nowhere to go except `Unverified`.

## B. Layout

| # | Claim | Verdict | Evidence |
| --- | --- | --- | --- |
| 1 | Columns cut at ~100; clamps in every page | **Confirmed** | `ContentWidth()` caps at 100 (`shell.go:90`); `min(…, 100)` appears in 7 places across 6 pages. At 160 wide, 38 columns are idle. |
| 2 | Home plan rows are one padded string | **Confirmed** | `home.go:58` builds `fmt.Sprintf("%d  %s  %s  %s  %s", …)` into a `NodeNote`. Columns cannot align; the row is clipped as one string. |
| 3 | Provider header has no separation | **Confirmed (render)** | `apiLine`, `KEYS`, account rows and the action rows are drawn with no rule or spacing between groups. |
| 4 | Off-screen selection; `reveal()` jumps | **Not reproduced** | The table reveals the selected row correctly (`↑ 20 more … ❯ model-30 … ↓ 10 more`). The footer does say how many rows are below. |
| 5 | Settings group overflows the sidebar | **Not reproduced** | The sidebar is one list of tabs; "Settings" is a tab, not a group, and the badge column does not move. |
| 6 | `│` separator misaligned with the rule | **Not reproduced** | The separator is at column 20 and the body starts at 21 at 40/60/80/100/120/160. |
| 7 | Footer hints wrap to two lines | **Not reproduced** | Hints stay on one row at 40–160. The real defect is the opposite: below 100 columns `q quit` is silently dropped (`Hints` stops at the first pair that does not fit). |
| 8 | Icons faint in REX | **Not verified** | Cannot observe the maintainer's terminal. The inactive label is `th.Dim`, and the icons are one cell wide, so the claim is plausible. |

One layout defect the brief does not list, found while fixing B1:

- **A table row could draw past its own width.** Each column was cut to a
  fixed `Width-24` on its own, so nothing made the row as a whole fit. A
  five-column plan row was 52 cells wide on a 40-column body and 72 on 60;
  the frame then cut the line, which dropped the state and role columns. A
  row's note was also drawn whole or not at all, so at 120 cells a note was
  left out with 41 spare columns to its right.

The vertical layout was checked and is correct: the real `View()` is exactly
`h` rows at 40×12, 60×20, 120×34 and 160×40.

## C. Dialogs

| # | Claim | Verdict | Evidence |
| --- | --- | --- | --- |
| 1 | Inner content not measured; long rows overflow | **Confirmed** | At 60 wide the model id is cut to `mistral…` while the box has spare room: the table inside is clipped to `w-4` before the status column is laid out. |
| 2 | `DialogWithFooter` splices a row into `Dialog`'s output | **Confirmed (code)** | `dialog.go:60` does `out[:len(out)-1]`, assuming the last line is the bottom border. |
| 3 | Remove prompt and key form differ from the add dialog | **Confirmed (code)** | Three render paths: `DialogWithFooter` ×2 and the add dialog's own. Key handling is split across `answerRemove`, `updateForm` and `addDialog.key`. |

## D. Interaction

| # | Claim | Verdict | Evidence |
| --- | --- | --- | --- |
| 1 | Esc from the edit dialog goes to the provider list | **Confirmed** | After Esc: dialog still open, `step == 0`. |
| 2 | All models already in the plan leaves the user stuck | **Confirmed** | The row is still offered; choosing it only sets `err`. No message until then. |
| 3 | `+ Add target` row and `a` may differ | **Not a defect** | Both call `newAddDialog`. |
| 4 | Search is laggy (`RankMatch` over ~315 providers) | **Not reproduced** | 16 keystrokes over 318 providers: 8 ms total. |
| 5 | `q` quits while a dialog is open | **Not reproduced** | `q` does not quit with the remove prompt, the key form, search or setup open. |
| 6 | Watch tab is empty: `traffic()` returns nil health | **Confirmed (code)** | `workspace.go:746` returns `nil` for health. The router's circuit state lives in the router process; the workspace has no handle to it. |

## E. Providers and keys

| # | Claim | Verdict | Evidence |
| --- | --- | --- | --- |
| 1 | `READY` hides local servers | **Confirmed** | `buildList` (`providers.go:119`) excludes `local` from `READY` by design. A running local server needs no key and is usable, so hiding it from "ready" is misleading. |
| 2 | Keyless providers can never be ready | **Confirmed (code)** | `workspace.go:134–139`: a keyless provider gets `State: "none"` with "no key stored; needs one to count as ready". |
| 3 | `d` removes every key; no per-account removal | **Confirmed (code)** | `RemoveKeys(name)` takes no account. |
| 4 | `NextAccount` and `storedKeyCount` disagree | **Not reproduced** | Three keys show as `default`, `2`, `3` and "Remove 3 keys". |

## F. Setup and theme

| # | Claim | Verdict | Evidence |
| --- | --- | --- | --- |
| 1 | Icon colour change nearly invisible in preview | **Confirmed (code)** | The preview icons are one cell each (`setup.go:291–293`). |
| 2 | Theme change does not reach built pages until setup finishes | **Confirmed (code)** | The wizard's own chrome is drawn from `a.theme` (`setup.go:209, 216, 224, 227`), the theme from before the wizard opened. Only the small preview uses the candidate. |
| 3 | Intro plays on every launch | **Confirmed (code)** | `a.intro = o.Anim` (`app.go:73`); the only control is animation on/off. |

## G. Router

| # | Claim | Verdict | Evidence |
| --- | --- | --- | --- |
| 1 | `claude_req` untouched | **Held** | No router code is changed by this work. The existing byte-for-byte tests stay in force. |
| 2 | 404/403 fail through; 400 does not | **Held, covered by tests** | `unsellable` (`forward.go:251`); `failthrough_test.go` covers 404 and 403. Not widened. |
| 3 | Mod still matches the status document | **Confirmed (code)** | `register.js` reads `model`, `recent` and `health`; `statusDoc` serves exactly those. |
| 4 | Sanitise at the render boundary | **Agreed, not done here** | `cleanModelText` runs at the workspace layer only. See the plan. |

## H. Engineering hygiene

| Item | Verdict | Evidence |
| --- | --- | --- |
| `Snapshot.Version` | **Dead** | Set at `workspace.go:47`; never read. The app uses `app.Version`. |
| `Page.FocusNext(int)` | **Dead** | Implemented as `{}` by all seven pages; never called. |
| `shell.Sized.Focus` | **Dead** | Never set, never read. |
| `waitModels`/`nextModels` `ctx` parameter | **Dead** | Discarded (`app.go:518`). |
| `Tab.Status` | **Does not exist** | — |
| `modelsDoneMsg` handling | **Live** | Handled at `app.go:394`. |
| `PlanBackend`, `UpdateBackend`, `CatalogBackend` | **Live** | Each is built and type-asserted. |
| `probeModels` | **Duplicate** | Same job as `probeEach`; only `SaveKey` calls it. |
| `shortlist` test | **Misleading** | `TestShortlistIsCapped` asserts the cap, which is the defect. |
| No test for convergence | **Confirmed** | Nothing asserts that a list stops saying "unverified". |
| `e2e/ui.sh` takes ~8 minutes | **Partly confirmed** | The script holds about 60 fixed `sleep` calls, roughly 80 s on their own; the rest is process startup and tmux polling. It waits on a screen predicate in only three places. |
| `go vet`, `gofmt` | **Clean** | Both pass at `5ced652`. `staticcheck` is not installed. |

## Corrections

Claims made while auditing that the evidence did not support, recorded so they
are not repeated:

- "The sweep ran past its 10-minute timeout." False. That run was a probe with
  a defect of its own and was killed by hand at 335 s. It produced no numbers and
  proves nothing. The section A figures above come from the clean run.
- "The first 24 models are the same ones probed every time." True, and the cause
  is the cap, not worker starvation: the slow-among-fast probe reached the same 24.
- An earlier render appeared to show the selected row off screen with no
  indicator. That was the probe's own mistake (too few models in the fixture).
- "The body is one row too short at every size, and a 12-row terminal is drawn
  as 13." False. This audit first reported it as a confirmed defect. The probe
  that produced it counted the hints row twice. The real `View()` is exactly
  `h` rows at every size checked. A change to "fix" it was made and then
  reverted. What is true, and is listed under B, is that a table row could
  draw past its own width.

## What this audit did not establish

- Why observed probe concurrency was 2–3 rather than 8.
- Whether real providers throttle at 12 concurrent probes.
- Whether the icons are hard to read in the maintainer's terminal.
- The real-time cost of a full sweep against Token Harbor.

## Refactor plan

The parts that needed a structural change, and what became of them.

### Model verification (section A)

- One state per model beyond the four that settle it: `Transient` means
  asked and no settling answer came back, distinct from `Unverified` (never
  asked). It is appended to the enum, because the values are stored in
  `verified.json`.
- One scheduler for both a pasted key and `r`: a sweep asks the models whose
  answer does not still stand, never-asked first, at most 24 a sweep. Four
  sweeps reach 101 models; no model is asked twice while its answer stands.
- A sweep keeps answers; only removing a key forgets them.
- A rate limit stores a retry time from the provider's `Retry-After`, held
  within 30 seconds and an hour, and the model is left alone until then.
- The sweep runs on the caller's context. Leaving the page, closing the
  dialog or starting another sweep cancels it, and answers already written
  stay cached.
- The page says how far the check has got under the MODELS heading.

Tests: `verify_sweep_test.go` drives the real `Refresh` against a fake
provider (convergence, no repeats, cancellation, rate limit, retry bounds),
in the normal build. `probe_test.go` covers `pending` and the cache.

### Width policy (B1)

One number: `shell.Layout.ContentWidth()` is the whole body, and the seven
per-page `min(…, 100)` clamps are gone. Rows are fitted as a whole instead
of per column: the trailing columns give up cells first, the name last, and
a row's note is cut to the room left rather than dropped whole.

### Dialog renderer (C)

One renderer, `shell.Box` (title, body lines, footer). Dialog width is
measured from what it must show, up to the room the page has. The target
dialog lays its list out for the room, measures the box, then lays the list
out again for the box. The key form, remove prompt and setup wizard use the
same box.

### Rows and tables (B2)

Home's plan rows are table rows with cells, the same shape as the Plan
tab's, instead of a single `fmt.Sprintf` string.

### Render boundary (G4)

`shell.sanitize` strips control sequences from every string the shell draws
(table cells, notes, headings, dialog title and body, sidebar labels, hints,
brand bar). SGR styling the renderer emits is kept; everything else is
dropped, including malformed sequences and invalid UTF-8.

### Decisions taken with the maintainer

- Watch tab removed; the router's status document now carries a per-provider
  usage total (requests, tokens, failures, skipped accounts, last time) and
  the in-session `/tsunagi` pane draws it as a third tab.
- A keyless provider (Kilo) is used only after the user chooses "Use with no
  key" on its page; the choice lives in `config.json` as
  `"keyless": ["kilo"]`. Kilo's gateway docs state anonymous access for free
  models, rate limited per IP address.
- The boot intro has its own switch (`ui.intro`), separate from animation.
