# tsunagi (繋ぎ)

Claude Code on other providers' models, free or paid. Set the channel it runs
on, order the fallbacks, and go. Your Claude credentials are never copied or
stored, the workspace does not offer your Claude subscription as a target, and
your Claude Desktop and plain `claude` sessions carry on exactly as they are.

```text
◆ tsunagi 0.13.0 · claude ✓                                               Plan
  Home           CHANNEL  mistral/mistral-large-latest +1 fallback
  Plan     2     ❯  1  mistral-large-latest      mistral      verified    primary
  Providers 4       2  deepseek-v4.1-flash:free  tokenharbor  verified    fallback 1
  Usage             ACTIONS
  Status    1!      → Start session  saves the plan and starts Claude Code
 1-6 tabs · tab next tab · j/k move · space grab · J/K swap · a add · enter start · q quit
```

macOS only (arm64 and amd64). Open source, built on your own keys.

## Why

Claude Code reads one `ANTHROPIC_BASE_URL` per process, so `/model` cannot move between providers, and a usage limit stops the session even when other models could carry on. tsunagi is a small router on `127.0.0.1`. Claude Code talks to it and it forwards each request by its `model` field:

| Model name | Goes to | Credential |
| --- | --- | --- |
| `claude-*` | `api.anthropic.com`, request forwarded byte for byte | Your own Claude login, sent by the unmodified client |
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
## First run

`tsunagi login <provider>` stores a key: one hidden prompt, straight to the macOS keychain. `tsunagi providers` lists the names. The same key can be
stored from the workspace's **Providers** tab, which then checks what that
key can serve.

Then run `tsunagi`, add a target in **Plan**, and press enter on **Start
Claude Code** in **Home**.

## The interface

`tsunagi` opens a workspace with a sidebar of tabs: **Home**, **Plan**,
**Providers**, **Usage** and **Status**. It always opens on Home.

```
◆ tsunagi 0.15.0 · claude ✓                                               Home
                   PLAN
❯ ⌂ Home           1  mistral-large-latest  mistral  verified  primary
  ☰ Plan     2    2  deepseek-v4.1-flash:free  tokenharbor  verified  fallback 1
  ◈ Providers 4   SESSION
  ▤ Usage        ❯ → Start Claude Code  saves the plan and starts a session
  ✓ Status
 1-6 tabs · tab next tab · j/k move · enter start · q quit
```

**Home** is the dashboard: the plan, with the cursor on `→ Start Claude Code`.
One enter saves the plan and starts Claude Code. Start lives here only.

**Plan** edits the target list. `enter` on a target opens its provider's
models to change it in place. **space** picks a target up, `j`/`k` carries
it, **space** drops it, `esc` puts it back; `J`/`K` swaps one step. `a` or
`+ Add target` opens the target dialog: choose a provider, then its model,
with a search field always ready. `d` removes any target, primary included.
Plan never starts a session.

**Providers** is a single list; `/` searches it. `enter` opens a provider's
page — its endpoint, keys, models and actions — and fetches its models right
away. `a` stores a key (or paste it), `d` removes every key of that provider
(after a `y`/`n` confirmation) and takes its targets out of the plan, `r`
re-checks the models, `/` filters the models, `esc` goes back.

A provider whose free models answer with no key (Kilo) is not used until you
choose it: its page says what that means and offers `Use with no key`. The
choice is kept in `config.json` as `"keyless": ["kilo"]`, and the page offers
`Stop using without a key` to undo it. Free models used this way are rate
limited per address, and a stored key is used when one exists.

**Settings** shows the appearance and version, reopens setup, and checks
GitHub for the latest release. On first run a setup wizard asks for the theme,
icon colour, animation and whether the boot intro plays; a short boot
screen plays first when animation and the intro are both on.

Every model is marked with what a check found: `verified`, `no tools`,
`not on tier`, or `unverified`. Checking happens when a key is stored — the
provider's own `/models` list for entitlement, then one small tool-carrying
request per model on a shortlist of up to 24 — and the answers are cached for
a week, so the check is paid once rather than at every launch.

**Usage** reads the router's own record: traffic per account. Each target's
health and each provider's usage appear inside the session, in `/tsunagi`.
**Status** is the launch checks, each with the action that fixes it.

The UI settings written to `config.json`:
```json
"ui": { "theme": "colour", "icon_color": "accent", "anim": true, "onboarded": true }
```
`icon_color` is one of `accent`, `green`, `amber`, `pink`, `white`. To skip
the boot intro and keep every other animation, add `"intro": false`; a config
that does not mention `intro` plays it. The setup wizard and Settings list
the two switches apart.

## Inside the session

tsunagi also hands Claude Code a **mod**, and only the Claude Code it starts:
a plain `claude` never loads it. Run `/tsunagi` in a session to open a pane
with the recent requests, every target's health and each provider's usage
since the session began. It reads the
router's own status, never Claude Code's files. `TSUNAGI_NO_MOD=1` leaves it
out.

The old `.claude`-touching behaviour is unchanged: nothing is written there,
and plain sessions keep their own defaults.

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

- **`model`** is what a new session starts on. A single `provider/model`, or a combo name.
- **`combos`** are named target lists, tried in the order given. `priority` is the only strategy the interface writes. A target is usually `provider/model`; `claude/claude-*` is also allowed and keeps using the client’s own Claude login.
- **`tiers`** point Claude Code's own `opus`, `sonnet` and `haiku` requests at a model or combo. Useful for keeping background haiku calls off a metered plan.
- **`providers`** holds your own gateways, written by `tsunagi add`.

Keys never live in this file; they are in the keychain.

## Commands

```text
tsunagi                    the workspace: plan, providers, usage, status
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

tsunagi runs beside Claude Desktop and plain terminal sessions that use the same login, and does not change what they do:

- The router address and the model env reach only the `claude` process tsunagi starts. Nothing is written to `~/.claude`.
- Claude Code saves every `/model` choice as your default in `~/.claude/settings.json`. While a session runs, tsunagi puts that one value back when a non-Claude model lands there (the running session keeps its model). It edits only that member, in place.
- tsunagi reads your Claude Code settings (read only) for things that would get in the way: an `env` block that points Claude somewhere else, a model allow-list, a `PreModelSwitch` hook. `tsunagi doctor` reports them, and a conflicting base URL is overridden for that session only.

`TSUNAGI_NO_MODEL_GUARD=1` turns the default-model guard off. Checked with real Claude Code; see [docs/design.md](docs/design.md).

## Policy

tsunagi never pools or shares Claude credentials, never rewrites Claude Code's identity headers, and only supports sign-in where a provider's own terms allow it (ChatGPT; not Google's Gemini CLI or Antigravity). Routing Claude Code through a gateway is unsupported by Anthropic. Read [docs/policy.md](docs/policy.md) before relying on it.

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
