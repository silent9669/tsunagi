# Subscription within subscription

Running Claude Code on your own Claude login while third-party subscription
plans (Z.ai GLM Coding, Kimi Code, MiniMax M Plan, OpenCode Go, Alibaba Coding
Plan — see `internal/plans` and `docs/plans.md`) serve extra models in the
same session, switched with `/model`, without Claude credentials being touched.

## Verified, not assumed

**(a) Bare Claude launch is a strict passthrough — works.**

- `route()` returns an empty-provider decision for `""` and `claude-*` models:
  internal/router/forward.go:35-37.
- `ServeHTTP` sends those to `forwardClaude`: internal/router/router.go:163-184,
  which is `rt.proxy(rt.Claude, rt.transport, nil)` at router.go:214-217 —
  `auth` is nil, so `httputil.ReverseProxy` forwards the request to
  api.anthropic.com with the original headers, including Claude's own
  Authorization/x-api-key. `DisableCompression = true` (router.go:116) keeps
  the body byte-identical. The only write is `setModel` when a tier/alias
  resolves to a different Claude model name (router.go:169-178).
- Launch env (launch.go:121-123) sets `ANTHROPIC_BASE_URL` to the loopback
  router plus model-tier env vars only (launch.go:232-253). No auth env is
  read, set, or stripped; `withoutEnv` removes only `ANTHROPIC_BASE_URL`.

**(b) `/model <plan>/<model>` resolves — works.**

- `route()` splits on the first `/` and requires the prefix in
  `rt.Providers`: internal/router/forward.go:28-33.
- Every provider registers by name: `rt.Providers[p.Name]` at
  internal/router/router.go:114, and keyed plan providers carry their plan ID
  as the name (`plans.Find(p.Name)` at backend.go:76; IDs in
  internal/plans/plans.go:19-80 e.g. `zai`, `kimi-code-plan-global`). The
  dashboard picker and `models --summary` emit `<name>/<model>` in that same
  form, so a saved launch model resolves identically. `setModel` then rewrites
  the request model to the part after `/` (forward.go:259-268).

**(c) Upstream failure fails over per strategy — works.**

- `classify()` (internal/router/forward.go:113-128): 429 uses Retry-After or
  5 min, 402 blocks an hour, 401/403 block 30 min — the shapes these plan
  endpoints actually return.
- `retryable()` (forward.go:230-232) also retries 408 and 5xx.
- `withAccounts` iterates `candidates()` in the configured order —
  sequential by default, `round_robin` rotates, `usage` ranks by headroom
  (forward.go:91-108, pool.order at 67-89); a blocked account is skipped
  until its timer lapses.

**(d) Claude credentials are never read, copied, or migrated — clean.**

- `internal/claudecfg` reads settings.json files only and is declared
  read-only (internal/claudecfg/claudecfg.go:1).
- `internal/claudeguard` writes exactly one field, `model`, of the user
  settings file, to restore the saved Claude default when `/model` picks a
  routed name (internal/claudeguard/guard.go:4-7).
- No code reads `~/.claude/.credentials.json` or makes backup copies of
  Claude auth material. Launch is env-only; nothing persists provider keys
  into Claude config.

## Boundary worth knowing

Failover (c) is account-level: it rotates among the keys/labels of the same
provider (`name@label`). A plan provider with a single key has nothing to
fall back to — the request surfaces its upstream error. Cross-provider
fallback exists only inside named combos (`free/auto`), not for plan names.
