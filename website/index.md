---
layout: home

hero:
  name: Prabu
  text: Personal Assistant / AI setup for your homelab
  tagline: Telegram-facing assistant, OMO Native execution, one command to bootstrap it all.
  actions:
    - theme: brand
      text: Get started
      link: /guide/getting-started
    - theme: alt
      text: Security model
      link: /guide/security-model
    - theme: alt
      text: View on GitHub
      link: https://github.com/itokun99/prabu

features:
  - title: One-command bootstrap
    details: Installs ZeroClaw and OMO Native with their official installers, seeds a working config, and starts a user-scoped systemd service.
  - title: Telegram-native
    details: Long polling, no public URL, no webhook, no inbound port. Direct messages always work; groups respond to mentions and replies, including forum topics.
  - title: Delegation, not chat-only
    details: The assistant hands execution to OMO Native through the prabu bridge MCP tools, so every task runs in its own OMO session.
  - title: Least-privilege shell
    details: The shell allowlist contains only omo and auto_approve is empty, so anything else hits the approval gate instead of running silently.
  - title: Honest readiness checks
    details: doctor verifies binaries, config strings, the service, the PATH drop-in, the bridge registration, and the session retention timer.
  - title: Bounded session growth
    details: A daily systemd timer prunes delegated OMO session artifacts under prabu-v2 that have not changed for 30 days.
---

## How it works

```text
You in Telegram ──DM or mention──> ZeroClaw ──MCP: prabu-bridge──> OMO RPC host ──> OMO Native
                                      └──────── final result + questions ────────> You
```

Prabu bootstraps a personal AI assistant on a Linux homelab. It installs and
configures [ZeroClaw](https://github.com/zeroclaw-labs/zeroclaw) as the
Telegram-facing assistant and
[OMO Native](https://github.com/code-yeongyu/oh-my-openagent) as its delegated
execution harness.

ZeroClaw owns Telegram polling, authorization, chat sessions, and forum-topic
reply routing. The prabu bridge (`prabu bridge`) is an MCP stdio server
exposing `omo_task`, `omo_status`, and `omo_answer`; it talks to OMO's RPC host
(`omo host ensure`, socket `~/.omo/agent/rpc/rpc.sock`) and gives every task its
own OMO session, so concurrent Telegram turns no longer serialize on one shared
session. OMO questions raised mid-task flow back through `omo_answer` so the
user can answer them from Telegram.

## Where to go next

- [Getting started](/guide/getting-started) — requirements, install, first setup.
- [Setup flow](/guide/setup-flow) — what `prabu setup` writes and why.
- [Telegram usage](/guide/telegram) — pairing, groups, mentions, topics.
- [Security model](/guide/security-model) — the `omo`-only allowlist and delegation rules.
- [Lifecycle commands](/guide/lifecycle) — `doctor`, `update`, `uninstall`, `prune-sessions`.
- [Bridge tools](/reference/bridge-tools) — the MCP tools the assistant calls.
- [CLI commands](/reference/cli) — every subcommand and flag.
- [Repository structure](/reference/repository) — how the codebase is laid out.
- [Development](/guide/development) — build, test, and vet.
