# Repository structure

Prabu is a Go standard-library-only CLI. Everything lives in one module
(`github.com/itokun99/prabu`); the documentation site in `website/` is isolated
from it.

```text
main.go          CLI entry point; signal-aware context
cli.go           command dispatch, usage, shared flag parsing
setup.go         setup orchestration (install, config, services)
setup_input.go   setup flags, validation, terminal token prompt
install.go       installer download/ensure logic, subprocess runner
manifest.go      ~/.config/prabu/install.json read/write
doctor.go        readiness checks against manifest and live files
lifecycle.go     update / uninstall with ownership checks
bridge_cmd.go    `prabu bridge` dispatch into internal/bridge
retention.go     `prabu prune-sessions` dispatch into internal/retention
website/         VitePress documentation site (deployed on Vercel)
```

## Internal packages

```text
internal/paths          single source of path and unit-name constants
internal/bridge         MCP stdio server + OMO RPC client
internal/zeroclawconfig TOML seed, JSON patch ops, SOUL.md block writer
internal/systemd        unit/timer/drop-in writers + subprocess runner
internal/retention      session pruning logic
```

| Package                   | Responsibility                                                                                                                  |
| ------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `internal/paths`          | Every filesystem path and systemd identifier Prabu owns or references.                                                          |
| `internal/bridge`         | MCP stdio server (`omo_task`, `omo_status`, `omo_answer`) and the JSON-lines RPC client for the OMO host.                       |
| `internal/zeroclawconfig` | Base `config.toml` seed, JSON Patch operations for secrets and bridge registration, and the managed `SOUL.md` delegation block. |
| `internal/systemd`        | Writes units, timers, and drop-ins, and runs subprocesses with a filtered environment.                                          |
| `internal/retention`      | Scans and prunes stale delegated OMO session artifacts.                                                                         |

## Tests

Go tests sit next to the code they cover: `cli_test.go`, `setup_test.go`,
`lifecycle_test.go`, `retention_test.go`, and package-level tests under
`internal/`. They sandbox `HOME`, stub external executables, and log every stub
call. See [Development](/guide/development).

## Documentation site

`website/` holds the VitePress site you are reading. Content is Markdown;
configuration is `website/.vitepress/config.mts`; deployment is configured by
`website/vercel.json`.

## Related

- [Development](/guide/development)
- [CLI commands](/reference/cli)
- [Bridge tools](/reference/bridge-tools)
