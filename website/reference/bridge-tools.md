# Bridge tools

`prabu bridge` is an MCP stdio server registered in ZeroClaw as
`prabu-bridge`. It is the only execution path the Telegram assistant has: the
assistant calls these tools, and the bridge forwards work to the OMO RPC host.

## Transport and registration

- Transport: stdio.
- Command: `prabu bridge --home <home>`.
- OMO RPC socket: `~/.omo/agent/rpc/rpc.sock`.
- Registration: a `[[mcp.servers]]` entry named `prabu-bridge`, granted to the
  prabu agent through `mcp_bundles`.

The OMO host itself is kept alive by `prabu-omo-host.service`, which runs
`omo host ensure` after boot and login with
`SENPI_RPC_HOST_COLD_START=persistent`. Without that override OMO runs a
transient host that idle-exits after 15 minutes and the socket disappears while
the unit still reports `active (exited)`; `prabu doctor` flags a unit written
before the override.

## Tools

### omo_task

Delegates a complete task brief to OMO Native through the prabu RPC bridge. Each
task runs in its own session, so concurrent Telegram turns are safe.

```json
{
  "name": "omo_task",
  "arguments": {
    "task": "Complete technical task brief in English."
  }
}
```

Result fields:

| Field              | Meaning                                                                  |
| ------------------ | ------------------------------------------------------------------------ |
| `sessionId`        | OMO session that handled the task.                                       |
| `sessionPath`      | Session artifact path under `~/.omo/agent/sessions/prabu-v2`.            |
| `reply`            | Assistant reply text for the finished turn.                              |
| `pendingQuestions` | Questions raised during the turn; answer them with `omo_answer`.         |
| `executionBlocked` | OMO executed nothing because the brief closed off its execution channel. |

`executionBlocked: true` means the brief itself prevented execution — for
example by forbidding `eval`/`codemode` or by naming an unavailable transport
such as `omo-relay`. Fix the brief; do not report it as a bridge failure. See
[Security model](/guide/security-model#briefs-must-leave-an-execution-channel-open).

### omo_status

Checks the OMO RPC host: socket presence and reachability.

```json
{ "name": "omo_status", "arguments": {} }
```

Returns the socket path, whether it is a socket, and `host: "reachable"` or
`host: "unreachable"` with an error string when dialing failed.

### omo_answer

Answers a question OMO raised mid-task (from `omo_task` output) so the task can
continue.

```json
{
  "name": "omo_answer",
  "arguments": {
    "questionId": "<id from pendingQuestions>",
    "answer": "Plain-text answer for the user's decision."
  }
}
```

## Calling the server directly

The bridge is meant to be spawned by ZeroClaw. For diagnostics, start it and send
MCP JSON-RPC lines on stdin:

```sh
printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}' \
  '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"omo_status","arguments":{}}}' \
| prabu bridge --home "$HOME"
```

Supported methods: `initialize`, `notifications/initialized`, `ping`,
`tools/list`, and `tools/call`. Unknown methods return JSON-RPC error `-32601`.

## Errors

A failed tool call returns MCP content with `isError: true` and a text payload
prefixed `ERROR:`. The assistant must surface that failure instead of claiming
the work succeeded.

## Long-task recovery

ZeroClaw caps each MCP tool call at 600 seconds (`tool_timeout_secs` cannot be
raised higher), while `omo_task` waits up to 30 minutes. A delegated task that
runs past ten minutes is cut on the ZeroClaw side although OMO keeps working,
so the assistant sees a timeout with no output. The bridge opens task sessions
with `retain_on_disconnect: true`, so that cut only detaches the bridge: the task
keeps running and stays reachable. `omo_task` also reports `running: true` when
the turn did not settle in its own window. Two tools cover the gap:

| Tool            | Contract                                                                                                    |
| --------------- | ----------------------------------------------------------------------------------------------------------- |
| `omo_tail`      | `{ sessionPath \| sessionId, limit? }` returns the newest entries (`id`, `type`, `role`, `text`, `customType`) plus `leafId`. Prefer `sessionPath`: a `sessionId` dies with the bridge process, the path reopens the session. |
| `omo_interrupt` | `{ sessionPath \| sessionId, turnId? }` attaches and stops the turn. It reports `interrupted` and the stopped `turnId`; a session waiting on a background child is ended with OMO's `abort`, reported as `aborted: true`. |

On a timeout, call `omo_tail` first and report real progress; use
`omo_interrupt` only when the task must not continue.

## Related

- [Telegram usage](/guide/telegram) — how tool results reach the chat.
- [Lifecycle commands](/guide/lifecycle#bridge) — running the bridge by hand.
- [Security model](/guide/security-model) — why execution only flows through here.
