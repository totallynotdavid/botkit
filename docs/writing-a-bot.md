# Writing a bot

A bot is a Go program that lists the platforms it runs on and the modules it is
made of. A module is one feature. You write it once, and it runs on every
platform you list.

## Start

Make a Go module and add botkit:

```bash
mkdir greeter && cd greeter
go mod init example.org/greeter
go get github.com/totallynotdavid/botkit@master
```

Save this as `main.go`:

```go
package main

import (
	"context"

	"github.com/totallynotdavid/botkit"
	"github.com/totallynotdavid/botkit/discord"
	"github.com/totallynotdavid/botkit/features"
	"github.com/totallynotdavid/botkit/whatsapp"
)

func main() {
	botkit.Main(botkit.Bot{
		Name:      "greeter",
		Platforms: []botkit.Platform{discord.Platform(), whatsapp.Platform()},
		Modules:   []botkit.New{hello, features.Welcome},
	})
}

func hello(context.Context, botkit.Host) (botkit.Module, error) {
	return botkit.Module{Commands: []botkit.Command{{
		Name:        "hello",
		Description: "Say hello",
		Usage:       "hello",
		Place:       botkit.InBoth,
		Run: func(ctx context.Context, req botkit.Request) error {
			return req.Reply(ctx, "Hello, %s!", req.Message.PushName)
		},
	}}}, nil
}
```

Try it without an account:

```bash
go mod tidy
go run . --repl
```

```text
you> !hello
bot> Hello, ana!
bot> reaction ✅
```

The [REPL](repl.md) has a made-up server, so commands about members, roles, and
channels work there too.

To run it for real, [create its Discord user](discord.md) or
[pair it with WhatsApp](pairing.md), then use `go run . run`. The bot runs on
the first platform of its list unless `BOTKIT_PLATFORMS` says otherwise. The
other settings are in [configuration](configuration.md#shared-by-the-bots).

## Ready modules

| Module                | Gives the bot                                                         |
| --------------------- | --------------------------------------------------------------------- |
| `features.Identity`   | Linked accounts: one person, several platforms.                       |
| `features.Moderation` | Warnings, timeouts, kicks, and a log of them.                         |
| `features.Posts`      | Daily and weekly posts.                                               |
| `features.Roles`      | Roles that members pick, and one for whoever joins.                   |
| `features.Tasks`      | Tasks for members, from the chat or over HTTP. Set `HTTP` in the bot. |
| `features.Welcome`    | A greeting for whoever joins.                                         |

[The community bot](community-bot.md) and [the team bot](team-bot.md) are lists
of these, and describe their commands.

## A module

A `botkit.New` function runs once when the bot starts. It gets a `botkit.Host`
with the database, the log, and the command prefix, and returns a
`botkit.Module`. Every field of it is optional:

| Field      | Runs                                                                         |
| ---------- | ---------------------------------------------------------------------------- |
| `Commands` | When somebody writes `!name`, or picks `/name` on Discord.                   |
| `OnJoin`   | When somebody joins a community.                                             |
| `Jobs`     | Every so often, with no message to answer. The REPL runs none.               |
| `Hooks`    | When another program sends an HTTP request. Needs `HTTP: true` in the `Bot`. |

A module keeps its data in tables that it creates in `host.Database`, which is
SQLite. The modules share the database, so start the names of your tables with
the name of your module. For a value that each community changes from the chat,
`botkit.OpenSettings` needs no table.

[`example_test.go`](../example_test.go) is a whole module: a command that counts
thanks in its own table.

## A command

`Place` says where the command works. The default is `botkit.InCommunity`: a
channel of a Discord server, or a WhatsApp group. `botkit.InDirect` is a direct
message, and `botkit.InBoth` is either.

`Run` gets a `botkit.Request`:

- `Args` is the text after the name. `botkit.CutWord` takes its first word.
- `Reply` answers in the chat.
- `Member`, `Role`, and `Channel` turn what the user typed into the real one.
- `Authorize` asks the platform whether the user may do something to a member.
  Discord answers from its permissions, and WhatsApp from the admins of the
  group.
- `Incomplete` is the error to return when `Args` lacks something.

What `Run` returns is what the user sees. `nil` is a ✅ reaction.
`botkit.Refuse("You cannot thank yourself.")` shows that text and a ❌. Any
other error is logged, and the user learns only that the command failed.

`Params` gives each value its own field in Discord's menu. The command still
reads them from `Args`, in order, so it does not change.

## What differs between platforms

A command does not ask which platform it is on. It asks for what it needs:

```go
roles, err := req.Roles()
if err != nil {
	return err
}
```

Discord has roles and timeouts. WhatsApp has neither, so there `req.Roles`
returns an error that tells the user so.

A `botkit.Address` names a person, a chat, or a community, and ends with its
platform, as in `80351110224678912@discord`. Store it as it is. Use
`req.Message.User` for the author and `req.Message.Community` for the community.

## One person, several accounts

Somebody on Discord may also be in your WhatsApp group. With `features.Identity`
in the bot, they prove it by sending the bot a code from one account that the
other one asked for ([linked accounts](community-bot.md#linked-accounts)). Your
module asks who is who:

```go
people, err := botkit.OpenPeople(ctx, host) // in the New function

accounts, err := people.Accounts(ctx, req.Message.User) // in Run
```

`accounts` has every account of that person, the given one included. Use it for
what belongs to the person, such as points or tasks. Do not use it for
permissions: an admin on one platform is not an admin on the other.
