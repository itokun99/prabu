# Security model

Prabu configures ZeroClaw so the Telegram assistant delegates execution instead
of running commands itself. The configuration is deliberately narrow, and
`prabu doctor` asserts the important strings are present.

## The enforcement boundary

Prabu manages the `prabu` provider, risk profile, agent, and Telegram channel
aliases in `~/.zeroclaw/config.toml` (schema version 4). The generated
configuration uses:

- a supervised profile,
- workspace-only file access,
- a minimal ZeroClaw tool set that includes the shell tool,
- the prabu-bridge MCP server, granted to the prabu agent.

The shell allowlist contains only `omo`, and `auto_approve` is empty:

```toml
allowed_commands = ["omo"]
auto_approve = []
```

Every shell call that does not start with `omo` is a medium-risk operation that
hits ZeroClaw's approval gate instead of running silently. This keeps the
enforcement boundary honest: the Telegram assistant is meant to delegate
execution to OMO through the prabu bridge, not to run commands itself. Other
tools continue to follow ZeroClaw's policy.

The shell tool also has a bounded 30-minute timeout.

## No probing, delegate instead

The agent's `SOUL.md` defines a single execution channel. The managed block
instructs the assistant to:

- gather context with read-only file tools (`read`, `grep`, `glob`) instead of
  shell probes,
- never run discovery commands (`which`, version checks, `omo --help`,
  `systemctl status`) to inspect the host,
- write a self-contained English task brief with goal, context, constraints, and
  acceptance criteria, and send it with `omo_task`,
- never hand raw user commands to OMO and never include tokens or secrets in a
  brief,
- report results only after the subprocess finishes, and never claim success when
  the tool returned an error.

Probing is both unnecessary and harmful here: the shell allowlist only permits
`omo`, so a probe either fails or lands in the approval gate, and each wasted turn
costs a full round trip through Telegram.

### Briefs must leave an execution channel open

OMO executes through its own built-in tools. A brief must not forbid `eval`,
`codemode`, or OMO's other execution tools, and must not name an execution path
that has not been verified to exist (for example `omo-relay` or SSH to another
device). Forbidding execution makes OMO refuse to do anything, and the result
comes back with `executionBlocked: true`. Fix the brief instead of blaming the
bridge.

### Prohibited paths

- Never run shell commands outside the prabu-bridge tools.
- Never use the v1 pattern `omo -p --approve` on a single long-lived session;
  use `omo_task`.
- Never use ZeroClaw's `opencode_cli` tool. There is no parallel Telegram bridge.

## Model context window

The seeded provider sets `context_window = 1000000` explicitly. ZeroClaw's
auto-detection fills this from the provider's model catalog, and gateways that
expose no context-window metadata silently fall back to a small default, which
breaks long Telegram threads with `context window exceeded` errors before a
request is ever sent. `prabu doctor` warns when the setting is absent.

## Channel policy

The channel has `mention_only = true` and retains ZeroClaw's default per-user
session scope, including within forum topics. The Telegram bot token is set
through ZeroClaw's secret-aware config path and is not placed in the TOML file.

## Secrets

| Secret             | Path                                                                |
| ------------------ | ------------------------------------------------------------------- |
| Telegram bot token | ZeroClaw managed secret state, via `zeroclaw config patch -` stdin. |
| Provider API key   | Same patch path, from `PRABU_PROVIDER_API_KEY`.                     |
| OMO credentials    | Owned by OMO; Prabu never copies them.                              |

Subprocesses spawned by Prabu get a filtered environment: only `HOME`, `PATH`,
and the two `PRABU_*` inputs are forwarded. Secrets never appear in argv, in
`config.toml`, or in logs.

## Service `PATH`

The OMO Native install path is added to the ZeroClaw systemd user service's
`PATH` through
`~/.config/systemd/user/zeroclaw.service.d/10-prabu-omo.conf`, because systemd
does not load an interactive shell profile. Without it, the `omo` allowlist entry
would resolve to nothing inside the service.

## What Prabu does not verify

`prabu doctor` does not verify that OMO provider credentials work. Use
`omo doctor` or run a small delegated task to check authentication.

## Related

- [Setup flow](/guide/setup-flow) — what setup writes.
- [Bridge tools](/reference/bridge-tools) — the only execution path.
- [Lifecycle commands](/guide/lifecycle) — `doctor` assertions and pruning scope.
