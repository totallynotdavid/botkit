# Contributing

Read [docs/architecture.md](../docs/architecture.md) for the package map and the
boundaries. [AGENTS.md](../AGENTS.md) holds the rules every change follows.

## Set up

Follow [Install](../readme.md#install) in the README. `mise install` installs
the versions pinned in [`mise.toml`](../mise.toml), including Zig and Node. Zig
is the C compiler for `go test -race`, which needs cgo, so a clean host needs no
`gcc`; Node runs oxfmt, the Markdown formatter. The latex tests also need
`prlimit` from util-linux on `PATH`.

## Tasks

| Task                         | Does                                                                            |
| ---------------------------- | ------------------------------------------------------------------------------- |
| `mise run install`           | Downloads the Go modules.                                                       |
| `mise run lint`              | Checks Go formatting and lint rules, and the Markdown.                          |
| `mise run fix`               | Formats the Go code and the documents, applies lint fixes.                      |
| `mise run test`              | Runs `go test -race ./...` with Zig as the C compiler.                          |
| `mise run test:discord`      | Checks the bot in a real Discord server. See [Tests](#tests).                   |
| `mise run build`             | Builds each bot as `bin/botkit-<bot>`.                                          |
| `mise run check`             | Runs `lint`, `test`, `build`, and `check:env-example`. Changes no tracked file. |
| `mise run install:bin`       | Builds and installs the bots into `$PREFIX/bin`.                                |
| `mise run install:units`     | Installs the systemd units into `$UNIT_DIR`.                                    |
| `mise run env:example`       | Rewrites `.env.example` from the settings the bots read.                        |
| `mise run check:env-example` | Checks `.env.example` against the settings the bots read.                       |
| `mise run dev:community`     | Runs the community bot from source, loading `.env`.                             |
| `mise run dev:team`          | Runs the team bot from source, loading `.env`.                                  |
| `mise run dev:flow`          | Runs the flow bot from source, loading `.env`.                                  |
| `mise run dev:latex`         | Runs the latex bot from source, loading `.env`.                                 |

`install:bin` installs into `$PREFIX/bin` (default `/usr/local/bin`) and
`install:units` into `$UNIT_DIR` (default `/etc/systemd/system`).

Run `mise run check` before you open a pull request. GitHub Actions runs
`mise run install` and `mise run check`.

## Tests

Tests run the real apps over SQLite and the in-memory transport in
`internal/bot/fake`, and never connect to a messaging service. The tests of
`internal/discord` run its real client against a local server that speaks
Discord's protocol. The latex tests run the real `typst`.

`mise run test:discord` is the exception, and `mise run check` does not run it.
Run it after you change how the bot makes or deletes channels. It runs the
community bot in a real server: the bot makes channels, the check reads them
back from Discord, and the bot deletes them. It changes nothing else there, and
it deletes its own channels when it fails. It needs these in `.env`:

- `DISCORD_TOKEN`: the token of a bot that is in the server.
  [docs/discord.md](../docs/discord.md) says how to make one and how to invite
  it.
- `DISCORD_TEST_SERVER`: the server's ID. Use a server made for tests.

## Settings

A bot's settings come from the code that reads them. After you add or change
one, give it an explanation in
[`internal/envfile`](../internal/envfile/envfile.go), run
`mise run env:example`, and update
[docs/configuration.md](../docs/configuration.md). `mise run check:env-example`
fails while `.env.example` is out of date.

## Documentation

oxfmt formats Markdown to 80 columns, as [`.oxfmtrc.json`](../.oxfmtrc.json)
sets. `mise run fix` rewrites the files; `mise run lint` reports the ones that
differ.
