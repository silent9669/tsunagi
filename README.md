# tsunagi (繋ぎ)

Run Claude Code on other providers' models, free or paid. Pick the models you
want in order, add your own keys, and start a session that fails over when a
provider limits or refuses you. Your Claude credentials are never copied or
stored, and plain `claude` sessions are left exactly as they are.

macOS (arm64 and amd64). Open source, built on your own keys.

## Why

Claude Code reads one `ANTHROPIC_BASE_URL` per process, so `/model` cannot
move between providers, and a usage limit stops the session even when other
models could carry on. tsunagi is a small router on `127.0.0.1`. Claude Code
talks to it, and it forwards each request by its `model` field:

| Model name | Goes to | Credential |
| --- | --- | --- |
| `claude-*` | `api.anthropic.com`, forwarded byte for byte | Your own Claude login, sent by the unmodified client |
| `<provider>/<model>` | That provider | Your key for it, from the macOS keychain |
| a combo or tier name | The combo's targets in order, with failover | Each target's own key |
| anything else | The default provider | Its key |

## Install

```bash
brew install silent9669/tap/tsunagi   # newer Homebrew asks you to trust a third-party tap first: brew trust silent9669/tap
# or
curl -fsSL https://raw.githubusercontent.com/silent9669/tsunagi/main/install.sh | sh
# or from source (Go 1.27+)
go build -o tsunagi . && mv tsunagi /usr/local/bin/
```

Update with `brew upgrade --cask tsunagi`. Remove with `tsunagi uninstall`, then `brew uninstall --cask tsunagi`.

## Quick start

1. Run `tsunagi`. The workspace opens on **Home**.
2. Open **Providers**, pick a provider, press `enter`, then `a` to paste a key.
   The key is stored in the macOS keychain and checked against the provider's
   models right away.
3. Open **Plan** and press `a` (or `+ Add target`) to build the chain. `enter`
   on a target changes its model in place; `space` grabs a row, `j`/`k` moves
   it, `space` drops it; `J`/`K` swaps one step; `d` removes it.
4. Back on **Home**, press `enter` on `→ Start Claude Code`. The plan is saved
   and Claude Code starts through the router.

`tsunagi login <provider>` does the same key step from the terminal, and
`tsunagi providers` lists the names.

## The workspace

A sidebar of tabs, one page at a time, and a hint row for the keys the current
page accepts.

| Tab | What it does |
| --- | --- |
| **Home** | The dashboard: the plan, and the only place a session starts |
| **Plan** | The ordered targets a session runs through. The only place order changes |
| **Providers** | Providers, keys, endpoints, and each key's models |
| **Usage** | Traffic per provider and account from the router's own record |
| **Status** | The launch checks, each with the action that repairs it |
| **Settings** | Appearance, re-run setup, check GitHub for a new release |

**Typing and searching.** `/` searches the provider list, a provider's models,
or the target dialog. Search and dialog fields accept pasted text.

**Provider page.** `enter` opens a provider: its endpoint, its keys, and its
models with what a check found for each one. `a` adds a key, `d` removes
every key of that provider (after a `y`/`n` confirmation) and takes its
targets out of the plan, `r` starts another check, and `esc` goes back.
Groups on the Providers list are **READY** (everything that can serve a
request today, including a local server that is answering), **FREE**,
**PLANS**, **PAID**, and **LOCAL** (local servers that are not answering).

**Model checks.** A model row reads `verified`, `no tools`, `not on tier`,
`no answer`, `sign in`, or `unverified`. A model that answers "you need to
sign in" says so; the provider page shows its sign-in link and an
`Open sign-in page` action, and `r` checks those models first after you have
signed in. A key check asks the provider's own `/models`
list and then one small tool-carrying request per model, 24 models per
sweep. Pressing `r` carries on with the models that have no answer yet; it
does not repeat finished ones. Rate limits are their own state and honour the
provider's `Retry-After`; answers are cached for a week. The MODELS heading
says how far the check has got (`24 of 101 checked, 73 not checked yet`).

**Keyless providers.** A provider whose free models answer with no key (Kilo)
is not used until you choose it. Its page says what that means and offers
`Use with no key`, which opens a dialog with the provider's sign-in link
(`o` opens it) and what to do next; the choice is saved as
`"keyless": ["kilo"]` in `config.json`, and `Stop using without a key` undoes
it. Free models used this way are rate limited per address, and a stored key
is used when there is one.

**Settings and setup.** The first run opens a six-step wizard: theme, icon
colour, icons (solid glyphs, line glyphs or badge), spacing (comfortable or
compact), animation, and whether the boot intro plays. Settings lists the
same choices, reopens the wizard, and checks GitHub for the latest release.

The appearance lives in `config.json`:

```json
"ui": {
  "theme": "colour",
  "icon_color": "accent",
  "icons": "solid",
  "spacing": "comfortable",
  "anim": true,
  "intro": true,
  "onboarded": true
}
```

`icon_color` is `accent`, `green`, `amber`, `pink` or `white`. `icons` is
`solid` (heavy glyphs), `line` (thin glyphs) or `badge` (a glyph in a filled
block, the largest). `spacing` is
`comfortable` (a blank row between entries) or `compact`. `intro: false` skips
the boot intro while keeping the rest of the animation; a config that does not
mention `intro` plays it.

## Inside the session

tsunagi hands Claude Code a **mod**, and only to the Claude Code it starts: a
plain `claude` never loads it. Run `/tsunagi` in a session to open a pane with
three tabs:

- **Route** — the channel, and the last few requests with status time and
  failovers (`+N skipped`, `via ...`)
- **Health** — each target's circuit: ready, failing, or open until a time
- **Usage** — each provider's running total since the session began:
  requests, tokens, failures and skipped accounts, with a total

It reads the router's own status through the session token, never Claude
Code's files, and carries no prompt text or credential. `TSUNAGI_NO_MOD=1`
leaves it out.

## Set the plan by hand

The file is the config surface; the Plan tab only writes what you can see. A
plan saved from the interface is a combo named after its head provider
(`cerebras/auto`) with that name as `model`.

```json
{
  "model": "zai/auto",
  "combos": {
    "zai/auto": {
      "targets": ["zai/glm-5.3", "kimi-code/k3.1-pro"],
      "strategy": "priority"
    }
  },
  "tiers": { "haiku": "zai/auto" }
}
```

- **`model`** is what a new session starts on: a single `provider/model`, or a
  combo name.
- **`combos`** are named target lists, tried in the order given. `priority`
  is the only strategy the interface writes. A target is usually
  `provider/model`; `claude/claude-*` is also allowed and keeps using the
  client's own Claude login.
- **`tiers`** point Claude Code's own `opus`, `sonnet` and `haiku` requests at
  a model or combo. Useful for keeping background haiku calls off a metered
  plan.
- **`providers`** holds your own gateways, written by `tsunagi add`.
- **`keyless`** names providers you chose to use with no key.

Keys never live in this file; they are in the keychain.

## Commands

```text
tsunagi                    the workspace: plan, providers, usage, status, settings
tsunagi claude [args]      start Claude Code on the saved model
tsunagi login <provider>   store a key (hidden prompt)
tsunagi logout <provider>  remove a key
tsunagi accounts           keys and sign-ins
tsunagi providers [--all]  providers and key status
tsunagi models <p>         tool-capable model names for one provider (--all includes the rest)
tsunagi model              show or set the launch model
tsunagi add <name> <url>   your own gateway
tsunagi route <m>          how a name would route, without sending
tsunagi ping <m>           one real test request
tsunagi doctor [--fix]     what is in place; repair malformed combos
tsunagi watch              live traffic from every session
tsunagi usage              tokens and balances
tsunagi sync               refresh the models.dev catalogue
tsunagi uninstall          remove what tsunagi added
```

Flags before a command: `--plain`, `--no-color`, `--no-anim`, `--look <braille|dither|halftone|bricks|gradient>`, `--theme <mono|amber|matrix|newsprint|colour>`. Data commands take `--json`. `NO_COLOR=1` and `TSUNAGI_NO_ANIM=1` are honoured.

## Living next to Claude Code

tsunagi runs beside Claude Desktop and plain terminal sessions that use the
same login, and does not change what they do:

- The router address and the model env reach only the `claude` process tsunagi
  starts. Nothing is written to `~/.claude`.
- Claude Code saves every `/model` choice as your default in
  `~/.claude/settings.json`. While a session runs, tsunagi puts that one value
  back when a non-Claude model lands there (the running session keeps its
  model). It edits only that member, in place.
- tsunagi reads your Claude Code settings (read only) for things that would get
  in the way: an `env` block that points Claude somewhere else, a model
  allow-list, a `PreModelSwitch` hook. `tsunagi doctor` reports them, and a
  conflicting base URL is overridden for that session only.

`TSUNAGI_NO_MODEL_GUARD=1` turns the default-model guard off. Checked with
real Claude Code; see [docs/design.md](docs/design.md).

## Policy

tsunagi never pools or shares Claude credentials, never rewrites Claude Code's
identity headers, and only supports sign-in where a provider's own terms allow
it (ChatGPT; not Google's Gemini CLI or Antigravity). Routing Claude Code
through a gateway is unsupported by Anthropic. Read
[docs/policy.md](docs/policy.md) before relying on it.

## Documents

- [docs/design.md](docs/design.md): architecture, routing, hand-off loop, living next to Claude Code
- [docs/free.md](docs/free.md): the free registry and its sources
- [docs/plans.md](docs/plans.md): the subscription coding-plan registry
- [docs/providers.md](docs/providers.md): which providers speak what
- [docs/policy.md](docs/policy.md): compliance stance and known risks
- [docs/tui-v2.md](docs/tui-v2.md): the tabbed workspace, the model checks and the mod
- [docs/roadmap.md](docs/roadmap.md): what is done and what is open
- [docs/ui/captures](docs/ui/captures): every screen, captured from a real terminal by `make e2e-ui`
- [GLOSSARY.md](GLOSSARY.md): project vocabulary
