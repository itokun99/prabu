# Lifecycle commands

Day-two operations are separate, explicit commands. All of them accept
`--home <path>` and operate only on Prabu-managed paths.

```sh
./prabu doctor --home "$HOME"
./prabu update --home "$HOME" --yes
./prabu uninstall --home "$HOME" --yes
./prabu prune-sessions --home "$HOME"
```

## doctor

Checks the managed binaries, ZeroClaw config, OMO instruction file, systemd
service override, active user service, and the OMO session retention timer. It
prints `READY` with a summary, or a `NOT READY` list naming each failed check.

`doctor` verifies, among other things:

- the ZeroClaw and OMO executables recorded in the manifest exist,
- `config.toml` contains `mention_only = true`, `allowed_commands = ["omo"]`,
  `auto_approve = []`, a `context_window`, and a registered `prabu-bridge`,
- `auto_approve` does not include `shell`,
- the ZeroClaw user service is active and managed by Prabu,
- the `10-prabu-omo.conf` PATH drop-in is present,
- the retention unit and timer exist and the timer is active,
- the OMO host unit and bridge registration are in place.

It does not verify that OMO provider credentials work; use `omo doctor` or run a
small delegated task to check authentication.

See [Security model](/guide/security-model) for what those config strings mean.

## update

Uses ZeroClaw's updater, refreshes OMO Native using its official installer or
package update command, then restarts the managed ZeroClaw service. `--yes` is
required. Update refuses to run when the `zeroclaw` or `omo` found on `PATH`
differs from the path recorded in the install manifest.

## uninstall

`uninstall --yes` removes the Prabu-managed service and only binaries Prabu
installed. It preserves `~/.zeroclaw`, `~/.omo`, credentials, agent workspaces,
and memory. Files outside the manifest-owned paths are never touched.

## prune-sessions

Removes delegated OMO session artifacts under
`~/.omo/agent/sessions/prabu-v2` (the directory the v2 bridge writes) that have
not been modified for 30 days.

- `setup` installs the `prabu-retention` systemd user unit and timer that runs
  this command daily.
- `doctor` verifies the timer is active.
- `uninstall` disables and removes the timer.

Session files outside `prabu-v2` are never touched; the legacy
`prabu-telegram` directory from the v1 delegation is left untouched and can be
removed manually. Pruning is safe to run while a delegation is active: OMO holds
a lock on its active session files, so at worst a stale file is reported instead
of deleted.

`PRABU_RETENTION_CUTOFF` accepts an RFC 3339 timestamp and moves the retention
horizon. It exists for tests and for one-off catch-up runs; leave it unset in
normal operation.

## bridge

`prabu bridge [--home <path>]` runs the v2 MCP stdio server, normally spawned by
ZeroClaw rather than by hand. It connects to the OMO RPC host socket and exposes
`omo_task`, `omo_status`, and `omo_answer`.

Use it directly only for diagnostics: send MCP `initialize`, `tools/list`, and
`tools/call` JSON-RPC lines on stdin. See
[Bridge tools](/reference/bridge-tools) for the tool contracts.

## Command index

The full flag list lives in [CLI commands](/reference/cli). Repository layout is
in [Repository structure](/reference/repository).
