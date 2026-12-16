# Telegram usage

ZeroClaw owns the Telegram connection. Prabu only configures the channel and the
agent that sits behind it.

## Long polling, no inbound port

Telegram uses the Bot API's long-polling `getUpdates` method. It needs outbound
network access to Telegram, but no public URL, webhook, reverse proxy, or inbound
port. Only one process should poll a bot token at a time.

## Pairing and direct messages

1. Send the bot a private message.
2. Complete ZeroClaw's pairing flow to authorize your Telegram account.
3. Direct messages are always processed.

Authorize your account before using the bot in a group; group traffic from
unpaired users is not a supported path.

## Groups and mentions

After pairing, add the bot to the group and mention it, or reply to one of its
messages. The seeded channel sets `mention_only = true`, so unmentioned group
messages are ignored.

If the group uses forum topics, ZeroClaw routes the reply into the same topic.
Sessions stay per-user, including within forum topics.

## What happens to a request

```text
Your message ──> ZeroClaw ──omo_task──> OMO RPC host ──> OMO Native
                      │                                  │
                      └── reply, or a question ──────────┘
```

The assistant turns your request into an English technical task brief and calls
`omo_task`. Each task runs in its own OMO session, so parallel Telegram turns do
not serialize on one shared session.

If OMO needs a decision mid-task, `omo_task` returns `pendingQuestions`. The
assistant asks you in Telegram and forwards your answer through `omo_answer`, so
the task continues without leaving the chat.

Small talk is answered directly, without a tool call. Any work that touches code,
files, shell, or the system is delegated.

## Result signals

`omo_task` results carry:

| Field              | Meaning                                                                  |
| ------------------ | ------------------------------------------------------------------------ |
| `sessionId`        | OMO session that handled the task.                                       |
| `sessionPath`      | Session artifact path under the bridge session directory.                |
| `reply`            | Assistant reply text for the finished turn.                              |
| `pendingQuestions` | Questions raised during the turn, to be answered with `omo_answer`.      |
| `executionBlocked` | OMO executed nothing because the brief closed off its execution channel. |

`executionBlocked: true` is a brief problem, not a bridge failure: forbidding
`eval`/`codemode` or naming an unavailable transport prevents OMO from executing.
The fix is a better brief. See [Security model](/guide/security-model#no-probing-delegate-instead).

## Troubleshooting

- Nothing replies in a group: mention the bot or reply to one of its messages.
- `context window exceeded` before any request is sent: the provider's
  `context_window` is missing. Re-run setup or check with `prabu doctor`.
- No execution at all: confirm the OMO host is reachable with `omo_status` and
  check that OMO is authenticated on the host (`omo login`).
- Stale session artifacts: `prabu prune-sessions` removes delegated sessions
  untouched for 30 days. See [Lifecycle commands](/guide/lifecycle).
