# Setup flow

`prabu setup` is the only command that changes the host. It validates its
inputs, installs both runtimes when they are missing, seeds ZeroClaw's
configuration, then installs and starts the user-scoped services that keep the
assistant running.

## What setup does

- Installs ZeroClaw and OMO Native using their official installers.
- Configures ZeroClaw with a model provider, a Telegram channel, and agent
  instructions that delegate execution to OMO through the prabu-bridge MCP
  tools.
- Registers the prabu-bridge MCP server in ZeroClaw and grants it to the prabu
  agent through `mcp_bundles`.
- Installs and enables `prabu-omo-host.service`, a oneshot user unit that runs
  `omo host ensure` so the OMO RPC host is up after boot and login.
- Keeps the shell tool restricted to the `omo` executable with a bounded
  30-minute timeout; execution goes through the bridge.
- Installs and starts ZeroClaw's user-scoped systemd service, adds OMO's install
  directory to its `PATH`, and enables systemd lingering.
- Stores the Telegram token through ZeroClaw's secret-aware config interface;
  the token is not written to `config.toml`.

## Order of operations

1. Validate `--provider` and `--model` against a strict charset.
2. Resolve the Telegram bot token: `PRABU_TELEGRAM_BOT_TOKEN`, or a masked
   terminal prompt when stdin is a terminal and setup is interactive.
3. Ask for confirmation unless `--yes` was passed.
4. Resolve `--home` (defaults to the current user's home) and read the existing
   install manifest, refusing to continue if a previously managed install moved.
5. Ensure ZeroClaw exists at `~/.cargo/bin/zeroclaw`, running its official
   installer when needed.
6. Ensure OMO Native exists at `~/.local/bin/omo`, running its official
   installer when needed.
7. Record both binaries in `~/.config/prabu/install.json`.
8. Write the ZeroClaw config seed and apply the JSON Patch containing secrets
   over stdin via `zeroclaw config patch -`.
9. Write the managed delegation block into the prabu agent's `SOUL.md`.
10. Install and start the ZeroClaw user service, and add OMO's directory to its
    `PATH` through a managed drop-in.
11. Enable systemd lingering so the user service survives logout.
12. Install the `prabu-retention` unit and timer.
13. Install and start `prabu-omo-host.service`.
14. Register the `prabu-bridge` MCP server and grant it to the prabu agent.

Every failure is reported with the operation that failed; re-running setup is
safe and preserves an existing workspace, secrets, and memory.

## Flags

| Flag                | Default             | Purpose                                             |
| ------------------- | ------------------- | --------------------------------------------------- |
| `--provider <type>` | `ollama`            | ZeroClaw model provider type.                       |
| `--model <name>`    | `llama3.1`          | Model name for the ZeroClaw agent.                  |
| `--home <path>`     | current user's home | Home directory to configure.                        |
| `--yes`             | off                 | Skip the interactive confirmation.                  |
| `--non-interactive` | off                 | Require secrets through environment variables only. |

## Environment variables

| Variable                   | Used for                                                        |
| -------------------------- | --------------------------------------------------------------- |
| `PRABU_TELEGRAM_BOT_TOKEN` | Bot token; read from the environment or prompted on a terminal. |
| `PRABU_PROVIDER_API_KEY`   | Optional API key for hosted model providers.                    |

Secrets travel by stdin into `zeroclaw config patch -` and are stored in
ZeroClaw's managed secret state. They never land in `config.toml`, argv, or
logs. Keep secret values out of shell history by exporting them rather than
inlining them on the command line.

## Files written

| Path                                                          | Purpose                                                                              |
| ------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| `~/.cargo/bin/zeroclaw`                                       | ZeroClaw binary, installed only when missing.                                        |
| `~/.local/bin/omo`                                            | OMO Native binary, installed only when missing.                                      |
| `~/.config/prabu/install.json`                                | Install manifest (mode `0600`) recording managed paths.                              |
| `~/.zeroclaw/config.toml`                                     | Seeded config: provider, agent, shell policy, Telegram channel, bridge registration. |
| `~/.zeroclaw/agents/prabu/SOUL.md`                            | Managed delegation block for the prabu agent.                                        |
| `~/.zeroclaw/agents/prabu/workspace/`                         | Workspace-only file access root for the agent.                                       |
| `~/.config/systemd/user/zeroclaw.service.d/10-prabu-omo.conf` | Adds OMO's install directory to the service `PATH`.                                  |
| `~/.config/systemd/user/prabu-retention.service`              | Daily session pruning oneshot unit.                                                  |
| `~/.config/systemd/user/prabu-retention.timer`                | Timer that triggers the pruning unit.                                                |
| `~/.config/systemd/user/prabu-omo-host.service`               | Keeps the OMO RPC host up after boot and login.                                      |

Managed files carry the marker `# Managed by prabu. Do not edit this file directly.`

## After setup

Authenticate OMO if the host has not been logged in yet:

```sh
omo login
omo doctor --models --json
```

Then verify the install:

```sh
./prabu doctor --home "$HOME"
```

See [Security model](/guide/security-model) for why the shell is limited to
`omo`, and [Lifecycle commands](/guide/lifecycle) for day-two operations.
