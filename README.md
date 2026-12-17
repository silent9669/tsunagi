# tsunagi (繋ぎ)

Claude Code on other providers' models, free or paid. Pick the provider first, then the model, set what it falls back to, and go. Your Claude credentials are never copied or stored, the picker does not offer your Claude subscription as a target, and your Claude Desktop and plain `claude` sessions carry on exactly as they are.

```text
◆ tsunagi 0.10.0                                                                           Providers

    READY
  ❯   Mistral
      Kilo Gateway            [keyless]   trains

    FREE
      OpenRouter              [no key]    trains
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

`tsunagi login <provider>` stores a key: one hidden prompt, straight to the macOS keychain. `tsunagi providers` lists the names.

Then run `tsunagi`. With no saved model it opens the provider picker.

## The interface

**Home.** A saved launch model is remembered: `tsunagi` opens on it, shows the chain it will run, and enter starts Claude Code. `Change model` opens the picker with the cursor already on the saved provider.

```
    SAVED SETUP
  ❯   Mistral · zai-glm-5-4                    primary
      Token Harbor · deepseek-v4.1-flash:free  fallback

      → Start Claude Code
      Change model
```

**Provider.** Ready, free, plan, paid and local providers in one list, names only, grouped by what you can do with them. Keyed providers sort before keyless firehoses. Enter opens a provider; one that needs a key opens a masked key form, while ChatGPT points at its browser sign-in instead.

**Model.** Entering a provider opens only its models, without repeating the provider prefix. A usable provider's list is fetched from the provider itself when the screen opens — the head reads `MODELS · fetching…` until it answers — so you pick from what that key can serve now, with the catalogue behind it for the rest. A provider that answers with nothing offers a `Fetch this provider's models` row to try again. `+ Add another key` stores a second key for the same provider under its own account; the router uses every account of a model before it moves on to the fallback, so two keys on one provider are one more place to run from a limit. Back returns to the provider list. The picker does not offer your Claude subscription as a target.

**Chain.** Choosing a model opens its fallback order: the model you picked is `primary`, and you can add up to two more. When a primary fails — a 429, a balance that ran out, a rejected key — the router tries the next one before Claude Code ever sees an error. `a` opens the fallback browser: choose the provider, then one of its models, name only. `d` or `x` removes a fallback, `J`/`K` reorder targets, and enter on a target or the start row saves and starts.

The interface is vim-modal. Normal mode is the default: `j`/`k` or arrows move, `l` or enter opens, `h` or escape goes back, `gg`/`G` jump top/bottom, `ctrl+d`/`ctrl+u` move half pages and `ctrl+f`/`ctrl+b` whole pages. `/` or `i` opens search; escape returns to normal mode with the query preserved. Mouse clicks, wheel, PgUp/PgDown, Home and End still work.

**Start.** Choosing a model and saving shows the sea and the chain once, then the terminal belongs to Claude Code.

The chain is saved to `~/.config/tsunagi/config.json` as a combo and becomes the launch model, so the next `tsunagi` starts where you left off.

## Set the chain by hand

The file is the config surface; the interface only writes what you can see.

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
tsunagi                    the provider picker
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
- [docs/tui-v1.md](docs/tui-v1.md): the interface design and the decisions behind it
- [docs/roadmap.md](docs/roadmap.md): what is done and what is open
- [docs/ui/captures](docs/ui/captures): every screen, captured from a real terminal by `make e2e-ui`
- [GLOSSARY.md](GLOSSARY.md): project vocabulary
