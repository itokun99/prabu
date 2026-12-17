# Multi-agent and subagent support (design exploration)

Status: **exploration, not implemented.** Issue [#9](https://github.com/itokun99/prabu/issues/9).
Every ZeroClaw behaviour below was verified against `zeroclaw 0.9.0 (6c78ba5)` on itopc on
2026-12-16; verification commands are listed at the end so they can be re-run.

## Why consider this at all

Today one Telegram bot, one session key, and one `risk_profiles.prabu` serve every use case.
A bot mentioned in a family group and the bot that holds full OMO access have the same blast
radius. Splitting them is the only real motivation; "prabu can create N agents" is not.

## What ZeroClaw already provides

Prabu does not need to invent a multi-agent runtime. ZeroClaw 0.9.0 already models it, and
prabu's job would only be to write a supported preset into `config.toml`.

`[agents.<alias>]` (`AliasedAgentConfig`) carries, per agent:

| Field | Meaning |
| --- | --- |
| `channels` | Channel aliases this agent serves, e.g. `["telegram.prabu"]`. Dangling references fail `Config::validate()`. |
| `risk_profile` | Which `[risk_profiles.<alias>]` applies. |
| `runtime_profile` | Which `[runtime_profiles.<alias>]` applies. |
| `model_provider` | Dotted provider alias. |
| `mcp_bundles` | Named MCP server groups. **Omission is not a grant** — an agent with no bundles receives no MCP servers at all. |
| `delegates` | Explicit delegate roster; entries are `{agent, mode}` with mode `bounded` or `independent`. |
| `delegate_same_risk_profile` | Default `true`; `false` restricts delegation to the explicit `delegates` list. |
| `workspace` | Per-agent filesystem jail, cross-agent read allowlist, `unrestricted_filesystem`. |
| `memory` | Memory backend, locked at creation. |
| `identity` | Per-agent `SOUL.md`/`IDENTITY.md` rendering. |
| `enabled` | Disable without deleting. |

Risk profiles decide autonomy: `risk_profiles.<alias>.level` accepts exactly
`readonly`, `supervised`, or `full` (the parser rejects anything else), and
`risk_profiles.<alias>.delegation_policy.mode` accepts `forbidden` or `allow`.

## The two levers that matter for blast radius

1. **`mcp_bundles` omission**: an agent with no bundle cannot see the `prabu-bridge` MCP
   server, so it cannot call `omo_task`. This is a stronger guarantee than a prompt
   instruction, because the tool is absent rather than discouraged.
2. **`risk_profiles.*.level = "readonly"`** plus `workspace_only = true`: no write roots
   outside the agent's own workspace.

Together they give a read-only assistant that structurally cannot reach OMO or the host
filesystem, next to the existing full-access one.

## Verified spike

A two-agent config was written to an isolated `--config-dir` (never the live one) and loaded
by the real binary:

- `agents list` → `prabu`, `prabu_group`; `config migrate` reports no schema drift.
- `config get agents.prabu.mcp_bundles` → `["prabu"]`; `agents.prabu_group.mcp_bundles` → `[]`.
- `security status --agent prabu` → Autonomy `supervised`, 5 read-write roots,
  `workspace-only: false`.
- `security status --agent prabu_group` → Autonomy `read-only`, 1 read-write root,
  `workspace-only: true`.

So the isolation model is real and observable, not aspirational.

## The one unresolved constraint: channel ownership

A channel alias is one bot instance (`[channels.telegram.<alias>]` with its own `bot_token`),
and an agent claims it through `agents.<alias>.channels`. The binary enforces single ownership
on some surfaces — its own messages read `channel <ref> is already bound to agent <alias>` and
`Every configured channel is already bound to an agent` — but **config validation does not
reject two agents naming the same alias**, and `zeroclaw doctor` stays silent about it.

What that means concretely: two agents can be *defined* in one daemon, but pointing both at
`telegram.prabu` has no defined inbound dispatch. The safe reading, and the one this design
assumes, is **one bot token per agent**:

- `telegram.prabu` → agent `prabu` (unchanged, full OMO).
- `telegram.prabu_group` → agent `prabu_group` (read-only, separate `bot_token`).

That means a second Telegram bot from @BotFather. This is the one decision the design cannot
make for you, and it is why nothing is implemented yet.

## Recommendation

Ship the two presets as a prabu flag, not as a new runtime:

1. `prabu setup --agent-profile group` additionally writes `risk_profiles.prabu_group`,
   `agents.prabu_group`, and a disabled `channels.telegram.prabu_group` stub, then asks for
   the second bot token the same way it asks for the first (stdin, never argv, never TOML logs).
2. Default install keeps writing exactly today's single agent — no behavior change for
   existing hosts.
3. `doctor` gains one check: an agent whose `mcp_bundles` is empty must also have
   `allowed_commands = []`, so a misconfigured "safe" agent cannot keep a shell route to OMO.

## Explicitly out of scope

- **Delegates and subagents.** `delegates`, `bounded`/`independent`, and
  `delegate_same_risk_profile` stay untouched. OMO remains the single executor: live config
  sets `delegation_policy.mode = "forbidden"` and `max_delegation_depth = 0`, and internal
  agent-to-agent delegation would create the parallel execution path that design forbids.
  ZeroClaw's own `DelegateTool` is available if that decision ever changes; it is not prabu's
  to enable implicitly.
- **Peer groups.** `[peer_groups.<name>]` makes agents mutual peers on a channel (used for
  `external_peers` and `/model --agent` scoping). It is not inbound per-chat routing, so it
  does not solve the group/personal split.

## Reproducing the verification

```sh
Z=~/.cargo/bin/zeroclaw
$Z --config-dir /tmp/zcspike2 agents list
$Z --config-dir /tmp/zcspike2 config get agents.prabu_group.mcp_bundles
$Z --config-dir /tmp/zcspike2 security status --agent prabu_group
$Z --config-dir /tmp/zcspike2 config migrate
$Z config schema > /tmp/zc-schema.json   # authoritative field and enum source
```
