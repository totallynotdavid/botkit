# Writing a bot

A bot is a Go program that lists the platforms it runs on and the modules it is
made of. A module is one feature. You write it once, and it runs on every
platform you list.

## Start

You need Go 1.26 or later. Make a bot called greeter:

```bash
go run github.com/risinghq/botkit/cmd/new@latest greeter
cd greeter
go mod tidy
```

Its `main.go` describes the bot:

```go
func newBot() botkit.Bot {
	return botkit.Bot{
		Name:      "greeter",
		Platforms: []messaging.Platform{discord.Platform(), whatsapp.Platform(), telegram.Platform()},
		Modules:   []module.New{hello, welcome.New},
		Site:      true,
	}
}
```

`hello` is a module in the same file, with one command. Try it without an
account:

```bash
go run . --repl
```

```text
you> !hello
bot> Hello, ana!
bot> reaction ✅
```

The [REPL](repl.md) has a made-up server, so commands about members, roles, and
channels work there too.

To run it for real, create its user on [Discord](discord.md) or
[Telegram](telegram.md), or [pair it with WhatsApp](pairing.md), then use
`go run . run`. The bot runs on the first platform of its list unless
`BOTKIT_PLATFORMS` says otherwise. The other settings are in
[configuration](configuration.md#shared-by-the-bots).

## Ready modules

Each is a package under [`features`](../features).

| Module            | Gives the bot                                                                                                 |
| ----------------- | ------------------------------------------------------------------------------------------------------------- |
| `connect.New`     | One announcement for connected communities, on one platform or two, and for WhatsApp channels.                |
| `events.New`      | Events, who goes to them, and a reminder. Needs `posts.New`, for its `!timezone`.                             |
| `files.New`       | Text files that an AI writes, such as a CSV.                                                                  |
| `github.New`      | GitHub repositories and their issues, for an AI. [Settings](assistant-bot.md#github).                         |
| `identity.New`    | Linked accounts: one person, several platforms.                                                               |
| `jukebox.New`     | Music in a Discord call, with a queue. Needs `ffmpeg`. [What](jukebox.md)                                     |
| `lighthouse.New`  | A game of hidden roles. [Rules](lighthouse.md)                                                                |
| `moderation.New`  | Warnings, timeouts, kicks, and a log of them.                                                                 |
| `places.New`      | Groups, channels, and WhatsApp communities, made and deleted from the chat.                                   |
| `polls.New`       | Polls of the platform, with `!poll`.                                                                          |
| `posts.New`       | Daily and weekly posts.                                                                                       |
| `roles.New`       | Roles that members pick, and one for whoever joins.                                                           |
| `say.New`         | Text as voice notes. Needs a [server](configuration.md#text-to-speech).                                       |
| `screenshots.New` | Pictures of the pages that people link, with `!screenshot`. Needs Chrome or Chromium.                         |
| `spam.New`        | Removes floods, repeats, blocked words and links of newcomers. [What](bouncer.md)                             |
| `stickers.New`    | Stickers from pictures and short videos or drawn by an AI, kept by name. Needs `ffmpeg`, and `typst` to draw. |
| `tables.New`      | Tables as pictures, for an AI to send. Needs `typst` and `prlimit`.                                           |
| `tasks.New`       | Tasks for members, from the chat or over HTTP. Set `HTTP` in the bot.                                         |
| `tickets.New`     | A private channel with the staff, on Discord. [What](helpdesk.md)                                             |
| `transcribe.New`  | Voice messages and Discord calls as text, on request. Needs a [server](configuration.md#transcription).       |
| `web.New`         | A web search, and the pages that people link, for an AI to read. [Settings](assistant-bot.md#web-search).     |
| `welcome.New`     | A greeting for whoever joins.                                                                                 |
| `youtube.New`     | YouTube videos, for an AI to find, read and send. Needs `yt-dlp`, and `ffmpeg` to send a video.               |

[The community bot](community-bot.md) and [the team bot](team-bot.md) are lists
of these, and describe their commands.

## A module

A `module.New` function runs once when the bot starts. It gets a `module.Host`
with the database, the log, and the command prefix, and returns a
`module.Module`. Every field of it is optional:

| Field       | Runs                                                                      |
| ----------- | ------------------------------------------------------------------------- |
| `Commands`  | When somebody writes `!name`, or picks `/name` in the menu.               |
| `OnMessage` | On a message that is no command. `Wants` narrows which messages it gets.  |
| `Overhear`  | On every message that is no command, to read it and not answer.           |
| `OnJoin`    | When somebody joins a community, and again for each WhatsApp group in it. |
| `OnMove`    | When a WhatsApp group is linked to a community, or unlinked from it.      |
| `OnDelete`  | When the bot deletes a place it made.                                     |
| `Jobs`      | Every so often, with no message to answer. The REPL runs none.            |
| `Hooks`     | When another program sends an [HTTP request](#hooks).                     |

Give it a `Name` and an `About`, one sentence on what it does, and the operator
can [switch it off](#switches).

A module keeps its data in tables that it creates in `host.Database`, which is
SQLite. The modules share the database, so start the names of your tables with
the name of your module. For a value that each community changes from the chat,
`module.OpenSettings` needs no table.

`module.Together` keeps several writes, or none of them when one fails.
`module.AddColumn` gives a table from an older release of your module a column
that it lacks. For the queries, use `database/sql`, or [sqlc](https://sqlc.dev),
which checks them against your tables as it does for
[the features](architecture.md#data-ownership).

A table that names a community needs `OnMove`. It gets the chat, the community
it left, and the one it is in now, and changes the rows in the transaction it is
given. `OpenSettings` does this by itself.

A table that names a place needs `OnDelete`. It gets the address of the place
that no longer exists, and drops its rows in the transaction it is given. A
setting whose value is that address is unset by itself.

In this repository, `module/places_test.go` fills every table that names a chat
or a community, and fails when a row is left behind. When a row has to stay, add
it to the list there with the reason.

[`example_test.go`](../example_test.go) is a whole module: a command that counts
thanks in its own table.

### Switches

`host.Switches` lists the named modules of the bot and turns them off and on, in
all chats and from the next message. While a module is off:

- its commands answer that they are switched off, and `!help` leaves them out
- an AI in the bot does not see its tools
- it gets no messages, joins or jobs, and its hooks answer 404

Its data stays. `OnMove`, `OnDelete` and `Close` still run, and so does a job
with `Always: true`. Set that on a job that deletes what you promised not to
keep.

### The website

Set `Site: true` in the `Bot`, and it has a website where its operator turns the
modules off and on. Nothing else is needed: the website is in the binary. It
opens once `BOTKIT_HTTP_ADDR` and `BOTKIT_SITE_PASSWORD` are set
([how](configuration.md#website)).

A module can show what it keeps there, and let the operator change it. It
describes its page as data, and brings no HTML:

```go
Page: []module.Section{{
	Title: "Notes",
	About: "What people asked the bot to note.",
	Read: func(ctx context.Context, visit module.Visit) (module.Content, error) {
		// Rows with an ID, the cells to show and, if any, the values of a form.
		return module.Content{Columns: []string{"Note", "Chat"}, Rows: rows, Empty: "No notes yet."}, nil
	},
	RowActions: []module.Action{{
		Label:   "Delete",
		Confirm: "Delete this note?",
		Run: module.Submits(func(ctx context.Context, visit module.Visit, id string, _ struct{}) (string, error) {
			return "Deleted.", store.drop(ctx, id)
		}),
	}},
}},
```

- `Content` also takes figures, with how much of a limit is used, and one bar
  for each day. A section with a `Picture` shows its rows as pictures.
- `module.Submits` makes the form of an action from the fields of a struct, as
  `module.Takes` does for a command. `Content.Values` fills in the form of an
  action of the section, and `Row.Values` that of an action of the row.
- A `module.Secret` is a field for a key or a password. The website does not
  show what is typed into it. Keep it with `host.Vault`.
- `visit.Chat` and `visit.Person` turn addresses into names, and `visit.Now` is
  the time. `visit.People` are all who wrote to the bot since it has a website.
- An error made with `messaging.Refuse` is shown to the operator. The cause of
  any other is only in the log.

The page works while the module is off.

A module with several abilities can list them as `Parts`, which are modules with
a switch of their own. They are off while the whole is off. For an ability that
is a branch in the code of the whole, ask `host.Switches.On("name of the part")`
there.

The website opens on an overview: which accounts the bot runs as, whether they
are connected, and what each module says of itself:

- `Glance` reads one to three figures, such as how many notes there are. They
  link to the page of the module.
- `Needs` says what a module cannot run without and does not have, such as
  `"ffmpeg on the server"`. The website lists it with that and without a switch,
  and nothing of it runs. Return it instead of an empty `Module` when a setting
  is missing, so that the operator finds out.
- `Fixed` is for a module that describes what the bot always does. It has no
  switch.

A bot can also have a page for everyone, without a sign-in. One module gives it
as `Front`, and the address of the website then opens that page. The overview
moves to `/dashboard`, so link to that:

```go
//go:embed front.html front.woff2
var files embed.FS

Front: &module.Front{Write: writeFront, Files: files},
```

- `Write` returns the whole page as HTML. The website keeps it for five minutes,
  so many visitors cost one call. When it fails, the last page stays.
- `Files` are the fonts, pictures and styles of the page, under `/front/`.
  Everything in it is public.
- The page can have its own styles, but no scripts, and it loads nothing from
  other servers.
- `room.Front()` returns the page in a test.

The operator can take what a module keeps for one group to another. `Carries`
lists the kinds of things, such as reminders:

```go
Carries: []module.Cargo{
	{Title: "Notes", List: n.loads, Carry: carryNote},
	{Title: "Votes", Stays: "They count only in the group that voted."},
},
```

- `List` returns the things of a chat, each with a label that tells it from the
  others.
- `Carry` takes one of them to `trip.To`, or copies it when `trip.IsCopy`. It
  writes only through the transaction it gets, so a thing arrives whole or stays
  where it was. Return `module.ErrNoLoad` when the thing is gone. Refuse what
  does not fit in the other chat with `messaging.Refuse`.
- `OnlyMoves` is for what must not be in two chats, such as a key.
- `Stays` names what the module never takes away, and why.

An AI module takes `Toolbox.In(ctx, chat)` again for each answer, because what
is in it changes with the switches and the chat.

### Hooks

A hook answers requests that carry the operator's token. Set `HTTP: true` in the
`Bot` for them.

With `Public: true` it answers without the token, in a bot with a website too.
That is for a service that signs what it sends, or for a browser that comes back
from one. The hook must check the signature, or a code that it gave out, before
it does anything.

The answer is a `Body`, sent as JSON, or a `Notice`, a page with a title and a
sentence for a person. `host.URL` is where the web reaches the bot, to tell a
service where to send. It is empty until the operator
[sets it](configuration.md#website).

### Secrets

`host.Vault` encrypts a key that somebody gives the bot, before your module
writes it to the database:

```go
sealed, err := host.Vault.Seal("answers key", key)
key, err := host.Vault.Open("answers key", sealed)
```

The password of the website protects it. After the operator changes that, `Open`
fails with `module.ErrSealed`, and your module asks for the key again. In a bot
without a password `host.Vault` is nil, and the module has nowhere safe to keep
a key.

### Names of chats

A module keeps the address of a chat, never its name, which people change.
`host.NameChat(ctx, transport, chat)` gives the name of now, such as "#general,
Plaza", to a job that writes about one chat in another. A page has the same in
`visit.Chat`.

### Settings of a module

`host.Env` reads what the operator of the bot sets in the environment or in
`.env`:

```go
func newAnswers(_ context.Context, host module.Host) (module.Module, error) {
	feature := &answers{
		key:     host.Env.Required("ANSWERS_API_KEY"),
		timeout: host.Env.Duration("ANSWERS_TIMEOUT", 30*time.Second, time.Second),
	}
```

There is no error to check. With a value missing or malformed, the bot does not
start, and its error names every bad setting of every module. Start the names
with the name of your module.

## A command

`Place` says where the command works. The default is `module.InCommunity`: a
channel of a Discord server, a Telegram group, or a WhatsApp group, whether or
not the group is part of a WhatsApp community. `module.InDirect` is a direct
message, and `module.InBoth` is either.

`Run` gets a `module.Request`:

- `Arg` is the value of one of the `Params` of the command.
- `Args` is all the text after the name, for a command with a grammar of its
  own. `module.CutWord` takes its first word.
- `Reply` answers in the chat.
- `Member`, `Role`, and `Channel` turn what the user typed into the real one.
- `Feed` is `Channel` for a command that only posts news. It also takes the link
  of a WhatsApp channel that the user
  [may use](configuration.md#post-to-whatsapp-channels). `Broadcast` takes only
  such a link.
- `Authorize` asks the platform whether the user may do something to a member.
  Discord and Telegram answer from their permissions, and WhatsApp from the
  admins of the group. When the bot acts and no person asked, call it on
  `Server` with the bot's own address, from `messaging.Self`.
- `Incomplete` is the error to return when `Args` lacks something. The user is
  pointed to the help of the command.

`req.Chat` is the chat itself. `Post` sends a text there and returns it, so that
`Edit` can change it later:

```go
sent, err := req.Chat.Post(ctx, "Thinking...")
if err != nil {
	return err
}

_, err = req.Chat.Edit(ctx, sent, answer)

return err
```

`SendFile` sends a video or a document. Anything but an MP4 arrives as a
document. Each platform has its own largest file and longest poll, and
`req.Chat.Limits()` tells those of this chat. What is over them is refused in
words for the user:

```go
err := req.Chat.SendFile(ctx, messaging.File{Name: "orders.csv", MIME: "text/csv", Data: table})
```

`SendImage`, `SendAudio`, and `SendSticker` send the rest.

`Ask` sends a question and waits for the next message of the same user in that
chat:

```go
drink, err := req.Chat.Ask(ctx, "What do you drink?", time.Minute)
if errors.Is(err, messaging.ErrNoAnswer) {
	return messaging.Refuse("The bar has closed.")
}

if err != nil {
	return err
}

return req.Reply(ctx, "One %s.", drink.Text)
```

The bot serves everyone else meanwhile. A command the user writes still runs and
is not the answer. A question that waits when the bot stops is lost, so keep in
the database what must survive a restart.

Write text as Markdown on every platform. WhatsApp and Telegram get `**bold**`,
`~~strikethrough~~`, headings, and links in the form they show. Use `**` for
emphasis: a single `*` is italic on Discord and bold on WhatsApp. On Discord,
`[label](address)` shows no preview of the page, and an address on its own does.

What `Run` returns is what the user sees. `nil` is a ✅ reaction.
`messaging.Refuse("You cannot thank yourself.")` shows that text and a ❌. Any
other error is logged, and the user learns only that the command failed.

`Does` lists what the bot itself does to the community in the command, such as
`messaging.KickMember`. The bot asks each Discord server for
[those permissions](discord.md#invite-the-bot-to-a-server). `Run` still calls
`Authorize` for the user who wrote the command.

`Params` are the values the command takes, in order:

```go
Params: []messaging.Param{
	{Name: "member", Description: "Who to thank", Kind: messaging.Member, Required: true},
	{Name: "reason", Description: "What for"},
},
```

`req.Arg("member")` reads one, whether the user typed the command or filled in
its field in the menu of Discord. Each value is one word, and the last one takes
the rest of the text. Only the last may be optional. Without the `Required`
ones, the user is pointed to the help of the command and `Run` is not called.

## Buttons

A button runs a command when somebody presses it:

```go
err := req.Chat.SendButtons(ctx, "Lunch on Friday?",
	messaging.Button{Label: "Join", Command: req.Prefix + "join 7"},
	messaging.Button{Label: "Leave", Command: req.Prefix + "leave 7"},
)
```

The command runs as the member who pressed, as if they had written it. Its
permissions, rate limits and switch apply, so it needs no code of its own for a
press. `msg.Pressed` tells the two apart. `Screen` does not get a press.

On Discord only the presser sees the answer. On Telegram the answer goes to the
chat, and the ✅ or ❌ shows to the presser alone. WhatsApp has no buttons, so
the message lists each label with its command to write.

A message takes up to 10 buttons. A label has up to 80 characters, and a command
up to 64 bytes, so put an ID in it and keep the rest in the database. A button
stays after a restart. Anyone who sees it can press it, so the command checks
who they are.

## Private chats

A `ChatSpec` with `Private` set makes a channel that only its `Members`, its
`Roles`, the bot and those who manage the server can see. Only Discord has them,
and the other platforms refuse. `req.Chat.In(address)` writes to it, or to any
other chat of the community.

## Private messages

`req.Chat.Direct(ctx, user)` is the direct chat with a member, for what only
they should read. Sending there fails with a `*messaging.RefusalError` when they
take no message from the bot. On Telegram a person must have written to the bot
first. Return the error, and they read why.

`req.Chat.Aloud()` answers in the chat for everyone, also after a press, whose
answer only the presser sees on Discord.

## Calls

`req.Players()` gets the bot into the call a member is in, and refuses where the
platform cannot. Only Discord can. `Player.Play` takes an Ogg file of Opus with
20 ms packets and returns when it has been heard. Run it in `req.Chat.Go`, as
the [jukebox](../features/jukebox) does. A command that does this says so in
`Does`, with `messaging.JoinCall` and `messaging.SpeakInCall`.

## A message that is no command

`OnMessage` gets the message and its chat, for each message that `Wants`
accepts. This module answers whoever talks to the bot:

```go
module.Module{
	Wants:     messaging.Message.ForBot,
	OnMessage: answer,
}
```

`ForBot` is true for a direct message, a mention of the bot, and a reply to one
of its messages. On the `messaging.Message`:

- `Text` is what the user wrote. `WithoutTag` leaves out the mention of the bot.
- `Quoted` is the message it replies to, or `nil`: its text, its author, and its
  media. `FromBot` says whether the bot wrote it.

`ShowTyping` shows that the bot is writing while it works on a slow answer. Stop
it before you send the answer:

```go
stop := chat.ShowTyping(ctx)
answer, err := think(ctx, msg.WithoutTag())
stop()
```

Discord and Telegram show the sign. On WhatsApp it does nothing.

WhatsApp has two others, and on the rest these do no more than `Post` and
nothing:

- `chat.Notify` answers, and notifies who wrote the message without naming them.
- `chat.MarkRead` shows that the bot has read the message.

A bot whose modules limit people themselves sets `OwnLimits: true` in the `Bot`.
It then has no other limit, and `BOTKIT_RATE_LIMIT_*` do nothing.

`Overhear` reads what people write without tagging the bot, such as for a count
or a summary. It gets one message at a time, in order, and has no chat to answer
in, so it costs nobody their rate limit. `heard.Download` fetches a file of the
message. Leave slow work such as a call of a model to a `Job`, because the next
message waits for `Overhear`. A bot that stores what it overhears should say so
in the chat.

## Screen messages

`Screen` sees each message before the commands and the other modules do, so a
spam filter or a word filter goes there. Return `false` to stop the message:

```go
module.Module{
	Screen: func(ctx context.Context, msg messaging.Message, chat *messaging.Chat) (bool, error) {
		if !isSpam(msg.Text) {
			return true, nil
		}

		return false, chat.Delete(ctx)
	},
}
```

It gets one message at a time, so keep it short. An edited message comes again,
with `msg.Edited` set, and reaches nothing but `Screen`. It also sees the
messages the bot does not answer, and the same ones `Overhear` would. A `Screen`
that fails lets the message through.

To ban whoever wrote it, ask the community for `messaging.Bans`. Discord and
Telegram have bans and WhatsApp has none:

```go
community, err := chat.Community()
if err != nil {
	return true, err
}

if bans, ok := community.(messaging.Bans); ok {
	err = bans.Ban(ctx, msg.Community, msg.User, "spam")
}
```

`chat.Delete` needs the bot to be an admin of the chat, or on Discord to have
**Manage Messages** there. List `messaging.DeleteMessages` and
`messaging.BanMember` in the `Does` of a command, so that Discord asks for those
permissions, and call `Authorize` for the user who wrote it.

## Let an AI use it

`assistant.New`, in [`features/assistant`](../features/assistant), makes any bot
an AI assistant. It answers whoever tags the bot, with Claude. It takes its key
from [`ASSISTANT_API_KEY`](assistant-bot.md).

```go
Modules: []module.New{assistant.New, polls.New, newOrders},
```

Add `tone.New`, in [`features/tone`](../features/tone), to let each chat choose
how the AI sounds. It works with [your own assistant](#write-your-own-assistant)
too, when that tells the model what `Toolbox.Known` returns.

A module gives it an ability with a `Tool`. Here `newOrders` lets people ask for
the state of an order in their own words:

```go
type order struct {
	Number int `about:"The number of the order"`
}

func newOrders(context.Context, module.Host) (module.Module, error) {
	return module.Module{Tools: []module.Tool{{
		Name:        "find_order",
		Description: "Look up where an order is, when someone asks for it.",
		Place:       module.InBoth,
		Run: module.Takes(func(ctx context.Context, req module.Request, asked order) (string, error) {
			return findOrder(ctx, asked.Number)
		}),
	}}}, nil
}
```

- The AI reads the description to know when to use the tool, and the `about` of
  each field to fill it in. `choices:"slow,fast"` limits a field: the AI is told
  of any other value that it is not a choice. `optional:"true"` lets the AI
  leave it out.
- The AI reads what `Run` returns, and then writes its answer. It also reads a
  refusal made with `messaging.Refuse`. Any other error ends the answer.
- The `Request` is that of the person who wrote. Call `Authorize` before a tool
  does what not everyone may do, because anyone can ask the AI for it. Before
  one that cannot be undone, ask the person with `req.Confirm`. The AI does not
  see that question, so no text that it reads can answer it.
- `Does` is as for a [command](#a-command): what the bot itself does to the
  community, so that it asks a Discord server for the permission.
- Set `Unasked` on a tool that only looks something up or posts to the chat. The
  AI may then use it when it [joins in](assistant-bot.md#joining-in), where no
  person asked and `Confirm` refuses.
- Each tool makes every question cost a little more. Leave a module out of the
  list, and its tools are gone.

Three more fields of the module are for the AI:

| Field    | What it gives                                                                                             |
| -------- | --------------------------------------------------------------------------------------------------------- |
| `Guide`  | A rule for using the tools, the same in every chat. The AI reads it only while it has one of the tools.   |
| `Knows`  | What the AI should know in this chat, such as the open orders. It is asked for each answer.               |
| `Serves` | Whether the AI has the module in this chat. Where it does not, it hears of neither the tools nor `Knows`. |

`Serves` also covers the `Parts`. It limits only the AI: commands and messages
still reach the module everywhere.

### Write your own assistant

When `assistant.New` decides something in another way than your bot should,
write the module that answers yourself, and let [`ai`](../ai) ask Claude.
`Equip` gives it the tools of the whole bot:

```go
func newButler(_ context.Context, host module.Host) (module.Module, error) {
	model, err := ai.New(host.Env.Required("BUTLER_API_KEY"), "https://api.anthropic.com", "claude-haiku-5-5")
	if err != nil {
		return module.Module{}, err
	}

	var tools module.Toolbox

	return module.Module{
		Equip: func(all module.Toolbox) { tools = all },
		Wants: messaging.Message.ForBot,
		OnMessage: func(ctx context.Context, msg messaging.Message, chat *messaging.Chat) error {
			reply, err := model.Answer(ctx, ai.Prompt{
				Rules: "You are the butler of this chat. Answer in one sentence.",
				Asked: ai.Question{At: msg.Time, From: msg.PushName, Text: msg.WithoutTag()},
				Tools: tools, Message: msg, Chat: chat,
			})
			if err != nil {
				return err
			}

			if reply.Answer == "" {
				return nil
			}

			return chat.Send(ctx, reply.Answer)
		},
	}, nil
}
```

- `Answer` gives the model the tools that the chat has, with the `Guide` and the
  `Knows` of their modules, and runs the ones it calls for whoever wrote.
- `Answer` is empty in the reply when a tool gave the answer, such as a sticker.
- `reply.Usage` is what the answer cost, also when it failed. Nothing here
  limits that. `Model.Hold` is what to set aside before you ask, when a limit is
  yours to keep.
- To go on with a conversation, keep each `reply.Exchange` and pass them in
  `Past`, oldest first.

## Choose the commands

A bot offers every command of its modules, and `!help`. A bot that people only
talk to can offer fewer:

```go
return botkit.Bot{
	Name:     "helper",
	Prefix:   "/",
	Commands: []string{"reset"},
```

There is no help then, and any other word after the prefix is a message like any
other. An empty list offers none. `BOTKIT_PREFIX` still wins over `Prefix`.

## Test it

`botkittest` runs your bot in a made-up community, with a database that the test
throws away:

```go
func TestHelloGreetsTheWriterByName(t *testing.T) {
	room := botkittest.NewServer(t, newBot())

	got := room.Write("ana", "!hello")
	if got.Text() != "Hello, ana!" {
		t.Errorf("the bot said %q", got.Text())
	}
}
```

`owner` may do everything there. `ana` and `luis` are members without
permissions. `Write` returns the messages the bot sent and its reaction.
`WriteDirect` writes to the bot in private, and `Join` adds a member.

`NewServer` has channels and roles, as Discord has. `NewGroup` has neither, as
WhatsApp. Run a test in both when a command asks for a role or a channel.

Both take options, and a room does more than read commands:

- `botkittest.Setting("API_KEY", "test")` sets a variable that a module reads.
- `botkittest.StartingAt(moment)` sets the clock of the room. Jobs and message
  dates follow it. Code that calls `time.Now` does not.
- `room.Advance(time.Hour)` moves the clock, runs each job that falls due, ends
  each `Ask` that got no answer in time, and returns what the bot sent. A job
  that fails, fails the test.
- `room.SkipAhead(30 * 24 * time.Hour)` does the same as if the bot had been off
  until then: each job runs once, at the end. It is quick for a long time.
- `room.Write("ana", botkittest.Tag+" hello")` tags the bot.
- `room.Reply("ana", got.Messages[0], "thanks")` replies to a message.
- `botkittest.Puppet`, added to the modules of the bot, uses a tool as an AI
  would: `room.Write("ana", "use find_order {\"number\": 5}")`.
- `room.WriteImage("ana", messaging.Image{Data: png})` sends a picture, and
  `room.SpeakDirect("ana", messaging.Audio{Data: ogg})` a voice message in
  private. To reply to one, set `Image` or `Audio` in the `botkittest.Message`.
- `room.Tap("ana", got.Messages[0], "Join")` presses a button.
- `room.CloseDirect("ben")` makes a member take no private message.
- `room.Page("notes", "Notes")` is what a section of the website shows, and
  `room.Press("notes", "Notes", "Delete", row, "{}")` presses a button there.
  `room.Switch("notes", false)` turns a feature off.
  `room.Carry("Notes", "Buy bread", trip)` takes a thing to another chat, and
  `room.Loads("Notes", chat)` lists what a chat has. None of them needs the
  website to be on.
- `room.Duties()` is what the bot asks a server's permissions for.

`room.In(chat)` is the same room, writing in another of its chats, and
`room.Sees("ben", chat)` says whether a member can see it. A test fails when a
member writes where they cannot see.

## What differs between platforms

A command does not ask which platform it is on. It asks for what it needs:

```go
roles, err := req.Roles()
if err != nil {
	return err
}
```

Discord has roles and timeouts, Telegram only timeouts, and WhatsApp neither.
Where there are no roles, `req.Roles` returns an error that tells the user so.

`req.ChatMaker` makes a chat in the community: a channel on Discord, a group in
a WhatsApp community. Telegram lets no bot make one. Set `Announcements` in its
`messaging.ChatSpec` for one that members only read. `req.Founder` makes a
WhatsApp community or channel, which belongs to the bot's account. Check
`host.IsOwner` before you use it. A job has no request: it gets the first from
`messaging.CommunityAt`. Both also delete, and neither checks who made the
place, so keep a list of those your bot made.

`req.Channels` lists the chats of a community, and `req.Invites` gets a link to
the community or to one of them. `req.ChatLinker` moves a WhatsApp group into a
community or out of it, which no other service has.

`req.Channel` understands `here` and `announcements` on every platform
([where that is](community-bot.md#commands)), so a module that posts news works
in a Discord server, a WhatsApp community, and any single group. Send news with
`messaging.Publish`, which also reaches the servers that follow a Discord
announcement channel.

A `messaging.Address` names a person, a chat, or a community, and ends with its
platform, as in `80351110224678912@discord`. Store it as it is. Use
`req.Message.User` for the author and `req.Message.Community` for the community.

## One person, several accounts

Somebody on Discord may also be in your WhatsApp group. With `identity.New` in
the bot, they prove it by sending the bot a code from one account that the other
one asked for ([linked accounts](community-bot.md#linked-accounts)). Your module
asks who is who:

```go
people, err := identity.OpenPeople(ctx, host) // in the New function

accounts, err := people.Accounts(ctx, req.Message.User) // in Run
```

`accounts` has every account of that person, the given one included. Use it for
what belongs to the person, such as points or tasks. Do not use it for
permissions: an admin on one platform is not an admin on the other.
