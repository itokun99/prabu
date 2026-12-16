# prabu

[![Docs](https://img.shields.io/badge/docs-VitePress-646cff)](website/)

**Personal Assistant / AI setup for your homelab**

Prabu bootstraps a personal AI assistant on a Linux homelab. It installs and configures [ZeroClaw](https://github.com/zeroclaw-labs/zeroclaw) as the Telegram-facing assistant and [OMO Native](https://github.com/code-yeongyu/oh-my-openagent) as its delegated execution harness.

```text
You in Telegram ──DM or mention──> ZeroClaw ──MCP: prabu-bridge──> OMO RPC host ──> OMO Native
                                      └──────── final result + questions ────────> You
```

ZeroClaw owns Telegram polling, authorization, chat sessions, and forum-topic reply routing. The prabu bridge (`prabu bridge`) is an MCP stdio server exposing `omo_task`, `omo_status`, and `omo_answer`; it talks to OMO's RPC host (`omo host ensure`, socket `~/.omo/agent/rpc/rpc.sock`) and gives every task its own OMO session, so concurrent Telegram turns no longer serialize on one shared session. OMO questions raised mid-task flow back through `omo_answer` so the user can answer them from Telegram.

## What setup does

- Installs ZeroClaw and OMO Native using their official installers.
- Configures ZeroClaw with a model provider, a Telegram channel, and agent instructions that delegate execution to OMO through the prabu-bridge MCP tools.
- Registers the prabu-bridge MCP server in ZeroClaw and grants it to the prabu agent through `mcp_bundles`.
- Installs and enables `prabu-omo-host.service`, a oneshot user unit that runs `omo host ensure` with `SENPI_RPC_HOST_COLD_START=persistent` so the OMO RPC host stays up after boot and login instead of idle-exiting after 15 minutes.
- Keeps the shell tool restricted to the `omo` executable with a bounded 30-minute timeout; execution goes through the bridge.
- Installs and starts ZeroClaw's user-scoped systemd service, adds OMO's install directory to its `PATH`, and enables systemd lingering.
- Stores the Telegram token through ZeroClaw's secret-aware config interface; the token is not written to `config.toml`.

Telegram uses the Bot API's long-polling `getUpdates` method. It needs outbound network access to Telegram, but no public URL, webhook, reverse proxy, or inbound port. Only one process should poll a bot token at a time.

## Requirements

- Linux with a systemd user service and `sudo` access for `loginctl enable-linger`.
- Go 1.26 or newer to build Prabu.
- A Telegram bot token from [@BotFather](https://t.me/botfather).
- A ZeroClaw model provider. The default example is a local Ollama model; hosted providers may need `PRABU_PROVIDER_API_KEY`.
- OMO Native model authentication configured on the homelab. Use `omo login` when needed; Prabu does not copy laptop credentials to the server.

## Homebrew install

On macOS or Linux with Homebrew:

```sh
brew install itokun99/prabu/prabu
```

The formula installs a prebuilt binary for darwin/arm64, darwin/amd64, linux/arm64, and linux/amd64. Setup still targets a Linux host — macOS binaries are for local development and building.

## Get the source

```sh
git clone https://github.com/itokun99/prabu.git
cd prabu
```

## Build and configure

From a Prabu checkout:

```sh
go build -o prabu .
```

For a local Ollama installation, set the Telegram token in the environment and run:

```sh
export PRABU_TELEGRAM_BOT_TOKEN='your-bot-token'
./prabu setup --provider ollama --model llama3.1 --yes
```

The default provider and model are `ollama` and `llama3.1`. To use another provider, pass its ZeroClaw provider type and model name. If that provider needs an API key, set `PRABU_PROVIDER_API_KEY` before setup; ZeroClaw receives secrets through its JSON Patch stdin interface, which stores them in its managed secret state. Keep secret values out of shell history and logs.

For interactive setup, omit `PRABU_TELEGRAM_BOT_TOKEN`; ZeroClaw prompts for it using masked input. `--non-interactive` requires the token environment variable. `--home <path>` selects a different home directory, useful for isolated installs and testing.

After setup, authenticate OMO if needed:

```sh
omo login
omo doctor --models --json
```

Send the bot a private message and complete ZeroClaw's pairing flow before using it in a group. Then add the bot to the group and mention it, or reply to one of its messages. If the group uses forum topics, ZeroClaw routes the reply into the same topic. Direct messages are always processed; unmentioned group messages are ignored.

## ZeroClaw configuration

Prabu manages the `prabu` provider, risk profile, agent, and Telegram channel aliases in `~/.zeroclaw/config.toml` (schema version 4). The generated configuration uses a supervised profile, workspace-only file access, and a minimal ZeroClaw tool set that includes the shell tool. The shell allowlist contains only `omo`, and `auto_approve` is empty: every shell call that does not start with `omo` is a medium-risk operation that hits ZeroClaw's approval gate instead of running silently. This keeps the enforcement boundary honest — the Telegram assistant is meant to delegate execution to OMO through the prabu bridge, not to run commands itself. Other tools continue to follow ZeroClaw's policy.

The managed `SOUL.md` block states the same rule from the agent's side: when a shell command is blocked, the assistant must not probe alternative file tools one by one to work around the restriction — that burns the tool-iteration budget and delays the answer. It delegates the inspection to OMO with `omo_task` immediately, makes one delegation attempt, reports the result, and asks the user if delegation is impossible. The `zeroclawconfig` tests assert this directive as an exact string so a future edit of the block cannot drop it silently.

The seeded provider sets `context_window = 1000000` explicitly. ZeroClaw's auto-detection fills this from the provider's model catalog, and gateways that expose no context-window metadata silently fall back to a small default, which breaks long Telegram threads with `context window exceeded` errors before a request is ever sent. `doctor` warns when the setting is absent.

The seed also sets `fallback_models = ["glm-5.3", "gemini-3.8-flash"]` and `[channels] model_fallback_notice = "redacted"`: when the primary model returns a server error, ZeroClaw retries the next model on the same endpoint instead of failing the turn with `The selected model provider returned a server error`, and the notice tells the user a fallback answered without naming the model. Override the chain with `zeroclaw config set providers.models.custom.prabu.fallback_models '["model-a","model-b"]'`. Setup only seeds a config that does not exist yet, so upgrade an existing host with `prabu update` or by patching the chain by hand.

The channel has `mention_only = true` and retains ZeroClaw's default per-user session scope, including within forum topics. The Telegram bot token is set through ZeroClaw's secret-aware config path and is not placed in the TOML file.

The agent's `SOUL.md` instructs ZeroClaw to delegate execution tasks through OMO and to report results only after the subprocess finishes. Ordinary conversational questions can be answered directly. The OMO Native install path is added to the ZeroClaw systemd user service's `PATH`, because systemd does not load an interactive shell profile.

## Lifecycle commands

```sh
./prabu doctor --home "$HOME"
./prabu update --home "$HOME" --yes
./prabu uninstall --home "$HOME" --yes
./prabu prune-sessions --home "$HOME"
```

`doctor` checks the managed binaries, ZeroClaw config, OMO instruction file, systemd service override, active user service, and the OMO session retention timer. It does not verify that OMO provider credentials work; use `omo doctor` or run a small delegated task to check authentication.

`update` uses ZeroClaw's updater, refreshes OMO Native using its official installer or package update command, then restarts the managed ZeroClaw service. `uninstall --yes` removes the Prabu-managed service and only binaries Prabu installed. It preserves `~/.zeroclaw`, `~/.omo`, credentials, agent workspaces, and memory.

`prune-sessions` removes delegated OMO session artifacts under `~/.omo/agent/sessions/prabu-v2` (the directory the v2 bridge writes) that have not been modified for 30 days. `setup` installs the `prabu-retention` systemd user unit and timer that runs this command daily; `doctor` verifies the timer is active, and `uninstall` disables and removes it. Session files outside `prabu-v2` are never touched; the legacy `prabu-telegram` directory from the v1 delegation is left untouched and can be removed manually.

`prabu bridge [--home <path>]` runs the v2 MCP stdio server (normally spawned by ZeroClaw, not by hand). It connects to the OMO RPC host socket and exposes `omo_task`, `omo_status`, `omo_tail`, `omo_interrupt`, and `omo_answer`. Use it directly only for diagnostics: send MCP `initialize` / `tools/list` / `tools/call` JSON-RPC lines on stdin. `omo_task` results carry `executionBlocked: true` when OMO executed nothing because the brief itself closed off its execution channel (forbidding `eval`/`codemode`, or naming an unavailable transport like omo-relay) — fix the brief instead of blaming the bridge.

ZeroClaw caps every MCP tool call at 600 seconds (`tool_timeout_secs` cannot go higher), while `omo_task` keeps waiting up to 30 minutes. Any delegated task longer than ten minutes is therefore cut on the ZeroClaw side even though OMO keeps working, and the assistant sees a timeout with no output. The bridge opens every task session with `retain_on_disconnect: true`, so the cut only detaches the bridge: the task keeps running in OMO and stays listed. Recovery pattern: on a timeout, call `omo_tail {sessionPath}` to read the newest entries and report real progress, and `omo_interrupt {sessionPath}` to stop a task that should not continue. Prefer `sessionPath` over `sessionId`: a `sessionId` is a per-host-epoch routing handle that dies with the bridge process, while the path survives and reopens the session. `omo_task` reports `running: true` when the turn did not finish inside its own window, so the assistant knows to tail instead of reporting an empty success.

## Repository structure

```text
main.go          CLI entry point
cli.go           command dispatch and flags
setup.go         ZeroClaw/OMO setup orchestration
setup_input.go   setup flags, validation, and confirmation
cli.go            command dispatch and shared flag parsing
setup.go          setup orchestration (install, config, services)
install.go        installer download/ensure logic
manifest.go       ~/.config/prabu/install.json state
doctor.go         readiness checks
lifecycle.go      update/uninstall orchestration
retention.go      prune-sessions command dispatch
internal/paths          single source of path and unit-name constants
internal/bridge         MCP stdio server + OMO RPC client (omo_task/omo_status/omo_tail/omo_interrupt/omo_answer)
internal/zeroclawconfig TOML seed, JSON patch ops, SOUL.md block writer
internal/systemd        systemd unit/timer/drop-in writers + subprocess runner
internal/retention      session pruning logic
install.go       official installer and subprocess handling
manifest.go      managed install state
doctor.go        runtime readiness checks
lifecycle.go     update and uninstall
```

## Development

```sh
go test ./...
go build -o prabu .
go vet ./...
```

Prabu itself uses only the Go standard library.

## Documentation

The documentation site lives in [`website/`](website/) and is built with VitePress. Its pages are ported from this README. Multi-agent support is still an exploration, not a feature; the design notes and the verified ZeroClaw constraints live in [`website/reference/multi-agent.md`](website/reference/multi-agent.md).

```sh
cd website
npm install
npm run dev     # local preview with hot reload
npm run build   # static build into website/.vitepress/dist
```

`bun install` works as well. Build artifacts (`node_modules/`, `.vitepress/dist/`, `.vitepress/cache/`) are gitignored.

### Deploy to Vercel

1. Import this repository in Vercel.
2. Set **Root Directory** to `website/`.
3. Keep the detected settings, or set Build Command `npm run build` and Output Directory `.vitepress/dist` (both already pinned in [`website/vercel.json`](website/vercel.json)).
4. Deploy. Pushes to `main` deploy automatically, and pull requests get preview URLs.

The site is served from the domain root. Set `VITEPRESS_BASE` when hosting it under a sub-path.

## Licensing

This repository is licensed under CC BY-NC 4.0; see [LICENSE](LICENSE). ZeroClaw and OMO are installed separately and retain their own licenses. ZeroClaw is MIT OR Apache-2.0. OMO's repository uses the Sustainable Use License (SUL-1.0); review its terms before redistributing OMO or offering it as part of a paid or hosted service.
