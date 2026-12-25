# botkit

botkit is a Go toolkit for self-hosted chat bots. You write a bot once, and it
runs on WhatsApp, Discord, Telegram, or several of them at the same time. Each
bot is one binary and keeps its data in one SQLite file.

```go
func main() {
	botkit.Main(botkit.Bot{
		Name:      "kudos",
		Platforms: []messaging.Platform{discord.Platform(), whatsapp.Platform(), telegram.Platform()},
		Modules:   []module.New{newKudos, welcome.New, identity.New},
	})
}
```

`newKudos` is [a feature you write](example_test.go). The others come with
botkit. A person can link their accounts on several services, once they prove
that all are theirs, and your bot then knows them as one person.

Start your own with Go 1.26 or later, and talk to it without an account:

```bash
go run github.com/risinghq/botkit/cmd/new@latest greeter
cd greeter
go mod tidy
go run . --repl
```

[Writing a bot](docs/writing-a-bot.md) goes on from there, and
[the assistant](cmd/assistant/main.go) is a bot made of a list of modules. Any
bot becomes one with [`assistant.New`](docs/writing-a-bot.md#let-an-ai-use-it).

Ten bots are ready to run:

- **community** helps run a Discord server, or a group on WhatsApp or Telegram:
  it greets members, helps moderators, and posts on a schedule. On Discord it
  also lets members pick roles.
- **team** tells people what they have to do, from the chat or from another
  program over HTTP, and they mark it done.
- **assistant** answers whoever tags it, with Claude. It searches the web and
  remembers what a chat asks it to.
- **bouncer** keeps spam out of group chats: floods, repeats, blocked words and
  links from newcomers.
- **helpdesk** gives a member of a Discord server a private channel with the
  staff, and keeps a transcript of it.
- **lighthouse** runs a game of hidden roles in a group chat, on Discord,
  Telegram or WhatsApp.
- **jukebox** plays music in the voice channels of a Discord server, with a
  queue and votes to skip.
- **yunta** is a member of the group that people tag to ask for things in their
  own words. Its operator runs it from a website.
- **flow** walks everyone who messages it through a conversation that you write
  as a JSON file.
- **latex** answers `!latex <equation>` with the equation rendered as a PNG. It
  answers in direct chats and groups.

On WhatsApp, a bot links to your own account as a linked device through
[whatsmeow](https://github.com/tulir/whatsmeow). It does not use the WhatsApp
Business API. On Discord, it signs in as a bot user through
[disgo](https://github.com/disgoorg/disgo), and on Telegram through
[go-telegram](https://github.com/go-telegram/bot).

The latex bot needs Linux and `prlimit` from util-linux.

## Install

```bash
git clone https://github.com/risinghq/botkit
cd botkit
mise install
mise run build
```

The build writes `bin/botkit-community`, `bin/botkit-team`,
`bin/botkit-assistant`, `bin/botkit-bouncer`, `bin/botkit-helpdesk`,
`bin/botkit-lighthouse`, `bin/botkit-jukebox`, `bin/botkit-yunta`,
`bin/botkit-flow`, and `bin/botkit-latex`. `mise install` installs Go, Typst,
and the other tools pinned in [`mise.toml`](mise.toml).

## Try a bot

The offline REPL needs no account. Type a message at `you>`, read the reply at
`bot>`, and type `:quit` to leave.

```bash
mise exec -- bin/botkit-community --repl --owner
```

```text
you> !welcome set Welcome {user}!
bot> reaction ✅
you> :join Rosa
bot> Welcome @Rosa!
```

`mise exec -- bin/botkit-flow --repl` starts the flow bot. Type `hola` and it
answers as Luma, its built-in Spanish reading-club guide.

## Run a bot on Discord

Create a bot user and invite it to your server ([how](docs/discord.md)), put its
token in `.env` as `DISCORD_TOKEN`, and start the bot:

```bash
mise exec -- bin/botkit-community run
```

## Run a bot on WhatsApp

```bash
mise exec -- bin/botkit-flow pair
mise exec -- bin/botkit-flow run
```

`pair` shows a QR code to scan in WhatsApp under Linked devices. `run` answers
messages until SIGINT or SIGTERM.

## Run a bot on Telegram

Get a token from BotFather ([how](docs/telegram.md)), put it in `.env` as
`TELEGRAM_TOKEN`, and start the bot:

```bash
BOTKIT_PLATFORMS=telegram mise exec -- bin/botkit-community run
```

## Run one bot on several

Pair it, set its `DISCORD_TOKEN`, and name the platforms:

```bash
BOTKIT_PLATFORMS=whatsapp,discord mise exec -- bin/botkit-flow run
```

## Features

- One process serves WhatsApp, Discord and Telegram, with one database and one
  list of owners.
- A website for the operator, to turn features off and on and to see what they
  keep. Any bot made with the kit gets it with one line.
- Community: greetings, warnings, kicks with warn-first and daily cap guardrails
  (`!modguard`), and moderation logs. Discord's permissions, or the admins of
  the group, decide who can use them.
- Community: WebP stickers from images, GIFs, or short videos (`!sticker`), and
  voice notes from text (`!say`) through an OpenAI-compatible speech server.
- Community: polls of each platform, from one command (`!poll`).
- Community: daily and weekly posts on the community's clock.
- Community and team: voice messages and Discord calls written down on request,
  by a whisper.cpp server of yours or a hosted one. The bot tells everyone in a
  call before it listens.
- Community, on Discord and Telegram: timeouts.
- Community, on Discord: an automatic role, and roles members pick themselves.
- Team: tasks with an owner, given from the chat or with one HTTP request, and
  finished from any account the person linked.
- Flow: a conversation graph in JSON, with exact, keyword, regex, and media
  conditions. A keyword tolerates typos.
- Flow: per-user state and message history in SQLite, payment images saved to
  disk, a flag for users who need a person, and reminders for users who opt in.
- Latex: Typst with the Mitex package, under limits on time, memory, file size,
  and image size.
- WhatsApp pairing with a QR code or a pairing code.
- A per-user rate limit and a cap on messages handled at once.
- Exit status 78 when the session needs the operator, so a service manager can
  stop restarting the bot.
- An offline REPL that runs the real bot over an in-memory transport.

## More

The manual is in [docs/readme.md](docs/readme.md). To change botkit, read
[.github/contributing.md](.github/contributing.md).
