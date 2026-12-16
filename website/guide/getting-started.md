# Getting started

Prabu bootstraps a personal AI assistant on a Linux homelab. It installs and
configures [ZeroClaw](https://github.com/zeroclaw-labs/zeroclaw) as the
Telegram-facing assistant and
[OMO Native](https://github.com/code-yeongyu/oh-my-openagent) as its delegated
execution harness.

```text
You in Telegram ──DM or mention──> ZeroClaw ──MCP: prabu-bridge──> OMO RPC host ──> OMO Native
                                      └──────── final result + questions ────────> You
```

## Requirements

- Linux with a systemd user service and `sudo` access for `loginctl enable-linger`.
- Go 1.26 or newer to build Prabu.
- A Telegram bot token from [@BotFather](https://t.me/botfather).
- A ZeroClaw model provider. The default example is a local Ollama model;
  hosted providers may need `PRABU_PROVIDER_API_KEY`.
- OMO Native model authentication configured on the homelab. Use `omo login`
  when needed; Prabu does not copy laptop credentials to the server.

Setup targets a Linux host. macOS binaries are for local development and
building only.

## Homebrew install

On macOS or Linux with Homebrew:

```sh
brew install itokun99/prabu/prabu
```

The formula installs a prebuilt binary for darwin/arm64, darwin/amd64,
linux/arm64, and linux/amd64.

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

For a local Ollama installation, set the Telegram token in the environment and
run:

```sh
export PRABU_TELEGRAM_BOT_TOKEN='your-bot-token'
./prabu setup --provider ollama --model llama3.1 --yes
```

The default provider and model are `ollama` and `llama3.1`. To use another
provider, pass its ZeroClaw provider type and model name. If that provider needs
an API key, set `PRABU_PROVIDER_API_KEY` before setup; ZeroClaw receives secrets
through its JSON Patch stdin interface, which stores them in its managed secret
state. Keep secret values out of shell history and logs.

For interactive setup, omit `PRABU_TELEGRAM_BOT_TOKEN`; ZeroClaw prompts for it
using masked input. `--non-interactive` requires the token environment variable.
`--home <path>` selects a different home directory, useful for isolated installs
and testing.

See [Setup flow](/guide/setup-flow) for what the command changes on the host and
[Security model](/guide/security-model) for the limits it enforces.

## Authenticate OMO

After setup, authenticate OMO if needed:

```sh
omo login
omo doctor --models --json
```

## First message

Send the bot a private message and complete ZeroClaw's pairing flow before using
it in a group. Then add the bot to the group and mention it, or reply to one of
its messages. If the group uses forum topics, ZeroClaw routes the reply into the
same topic. Direct messages are always processed; unmentioned group messages are
ignored.

Read [Telegram usage](/guide/telegram) for the full conversation flow.

## Next steps

- [Setup flow](/guide/setup-flow)
- [Telegram usage](/guide/telegram)
- [Lifecycle commands](/guide/lifecycle) — check health with `prabu doctor`.
- [CLI commands](/reference/cli)
