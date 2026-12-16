# CLI commands

```text
prabu — Personal Assistant / AI setup for your homelab

Usage:
  prabu setup --provider <type> --model <name> [--home <path>] [--yes] [--non-interactive]
  prabu doctor [--home <path>]
  prabu update --yes [--home <path>]
  prabu uninstall --yes [--home <path>]
  prabu prune-sessions [--home <path>]
  prabu bridge [--home <path>]
```

Running `prabu`, `prabu help`, `prabu --help`, or `prabu -h` prints this usage.
An unknown command fails with an error naming `prabu --help`.

## setup

```sh
prabu setup --provider ollama --model llama3.1 --yes
```

Installs ZeroClaw and OMO Native, configures Telegram mention and topic routing,
and delegates execution to OMO Native through the prabu-bridge MCP tools.

| Flag                | Default    | Purpose                                        |
| ------------------- | ---------- | ---------------------------------------------- |
| `--provider <type>` | `ollama`   | ZeroClaw model provider type.                  |
| `--model <name>`    | `llama3.1` | Model name for the agent.                      |
| `--home <path>`     | user home  | Home directory to configure.                   |
| `--yes`             | off        | Skip the interactive confirmation.             |
| `--non-interactive` | off        | Require secrets through environment variables. |

Provider types accept lowercase letters, digits, `_`, and `-`, and must not start
with a digit. Model names accept letters, digits, `.`, `_`, `:`, `/`, `+`, and
`-`. Full behavior is described in [Setup flow](/guide/setup-flow).

## doctor

```sh
prabu doctor --home "$HOME"
```

Reads the install manifest and checks binaries, config strings, services,
drop-ins, the bridge registration, and the retention timer. Prints `READY` or a
`NOT READY` list. See [Lifecycle commands](/guide/lifecycle#doctor).

## update

```sh
prabu update --yes --home "$HOME"
```

Updates ZeroClaw and OMO Native, then restarts the managed service. `--yes` is
required. Refuses to run when the `PATH` binaries differ from the manifest.

## uninstall

```sh
prabu uninstall --yes --home "$HOME"
```

Removes the Prabu-managed service and only binaries Prabu installed. Preserves
`~/.zeroclaw`, `~/.omo`, credentials, workspaces, and memory. `--yes` is
required.

## prune-sessions

```sh
prabu prune-sessions --home "$HOME"
```

Deletes delegated OMO session artifacts under
`~/.omo/agent/sessions/prabu-v2` older than 30 days. Prints each pruned path, or
a notice when nothing is stale. `PRABU_RETENTION_CUTOFF` (RFC 3339) overrides the
cutoff time.

## bridge

```sh
prabu bridge --home "$HOME"
```

Runs the v2 MCP stdio server. Normally spawned by ZeroClaw, not by hand. See
[Bridge tools](/reference/bridge-tools).

## version

```sh
prabu version
prabu --version
```

Prints `prabu <version>`.

## Exit behavior

- Success prints to stdout and exits `0`.
- Failures print a wrapped error naming the failed operation to stderr and exit
  non-zero.
- `--help` on a subcommand prints usage and exits `0`.

## Environment variables

| Variable                   | Used by          | Purpose                                                |
| -------------------------- | ---------------- | ------------------------------------------------------ |
| `PRABU_TELEGRAM_BOT_TOKEN` | `setup`          | Bot token; required with `--non-interactive`.          |
| `PRABU_PROVIDER_API_KEY`   | `setup`          | Optional hosted-provider API key.                      |
| `PRABU_RETENTION_CUTOFF`   | `prune-sessions` | RFC 3339 cutoff override, for tests and catch-up runs. |
