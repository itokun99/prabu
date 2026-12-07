# Contributing

Contributions should improve Prabu's homelab bootstrap experience and preserve its ZeroClaw-to-OMO architecture.

## Ground Rules

- Prabu is standard-library-only Go. Do not add external Go dependencies without explicit approval.
- ZeroClaw owns Telegram channels, including direct messages, group mentions, authorization, and forum-topic routing.
- OMO Native is invoked through the ZeroClaw shell tool with `omo -p`; do not add `opencode_cli` or a parallel Telegram bridge.
- Keep secrets out of configuration TOML, command arguments, logs, and tests. Use ZeroClaw's secret-aware config interface.
- `uninstall` must preserve ZeroClaw/OMO user configuration, credentials, memory, and workspaces.
- This repository is licensed CC BY-NC 4.0. Read [LICENSE](LICENSE) before contributing.

## Before Submitting

```sh
go test ./...
go build -o prabu .
go vet ./...
```

Add tests for new CLI behavior and preserve existing tests. For changes to installers or lifecycle commands, include an isolated-home scenario with controlled upstream executables; never run installer or service changes on a developer host as part of tests.

## Release Versions

Releases use the highest stable SemVer tag as their baseline. Tags in the old `v0.0.0-<sha>` format are ignored. Commits since that baseline determine the next version:

- `feat:` produces a minor release.
- `fix:`, `perf:`, and `revert:` produce a patch release.
- A `!` before the colon or a `BREAKING CHANGE:` footer produces a major release, regardless of type.
- Other Conventional Commit types do not trigger a release unless they declare a breaking change. Non-conventional commit messages are ignored.

The highest required bump wins when several commits are included. If no commit requires a release, the workflow does not publish one. Manual workflow dispatch uses the same calculation and must run from `main`. Re-running a release at a SemVer-tagged commit resumes that version rather than creating another one.

Keep user-facing documentation in English. Do not commit unless the repository owner asks for it.
