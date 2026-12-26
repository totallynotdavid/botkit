# Architecture

botkit has a binary for each bot, two utilities, and one shared runtime. A bot
binary describes its bot and lists the platforms it can run on. One utility
generates `.env.example`, and the other starts a new bot. The runtime owns the
connection, message filtering, concurrency, shutdown, and exit status. This
document maps the code. [The manual](readme.md) lists the page of each bot.

The code, not this document, says which package imports which. Print each
package with its imports:

```bash
mise exec -- go list -f '{{.ImportPath}}: {{join .Imports " "}}' ./...
```

## Packages

| Package                                         | Owns                                                                                                                                            |
| ----------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| [`cmd/envfile`](../cmd/envfile/main.go)         | Generating `.env.example` from the settings the bots read.                                                                                      |
| [`cmd/new`](../cmd/new/main.go)                 | Writing the files of a new bot from its templates.                                                                                              |
| [`botkittest`](../botkittest/botkittest.go)     | Running a bot in a made-up community, for the tests of its author.                                                                              |
| [`botkit`](../botkit.go)                        | `Bot` and `Main`, which start a bot made of modules.                                                                                            |
| [`module`](../module)                           | What a feature is written with: building a bot from modules, the commands that work inside a community, and the settings of each community.     |
| [`ai`](../ai)                                   | Asking Claude for an answer with the tools of a bot, and for texts in a batch, and what each costs.                                             |
| [`features`](../features)                       | The ready modules, one package each.                                                                                                            |
| [`cmd/community`](../cmd/community/main.go)     | Starting the community bot.                                                                                                                     |
| [`cmd/team`](../cmd/team/main.go)               | Starting the team bot.                                                                                                                          |
| [`cmd/assistant`](../cmd/assistant/main.go)     | The assistant bot: its platforms and modules.                                                                                                   |
| [`cmd/bouncer`](../cmd/bouncer/main.go)         | The bouncer bot: its platforms and modules.                                                                                                     |
| [`cmd/helpdesk`](../cmd/helpdesk/main.go)       | The helpdesk bot: its platforms and modules.                                                                                                    |
| [`cmd/lighthouse`](../cmd/lighthouse/main.go)   | The lighthouse bot: its platforms and modules.                                                                                                  |
| [`cmd/jukebox`](../cmd/jukebox/main.go)         | The jukebox bot: its platforms and modules.                                                                                                     |
| [`cmd/azumi`](../cmd/azumi/main.go)             | Starting the azumi bot.                                                                                                                         |
| [`cmd/latex`](../cmd/latex/main.go)             | Starting the latex bot.                                                                                                                         |
| [`cmd/flow`](../cmd/flow/main.go)               | Starting the flow bot, and its `handoff` subcommand.                                                                                            |
| [`internal/cli`](../internal/cli)               | The subcommands `run`, `pair`, and `--repl`, the assembly of a bot, and the exit status. A bot adds its own subcommands, as `handoff` for flow. |
| [`internal/site`](../internal/site)             | The website of a bot: the sign-in, the switches and the pages of the modules.                                                                   |
| [`internal/config`](../internal/config)         | Typed environment settings. It collects every malformed value before anything is opened.                                                        |
| [`internal/envfile`](../internal/envfile)       | `.env.example`, generated from the settings the bots read.                                                                                      |
| [`messaging`](../messaging)                     | The public contract: addresses, events, `Chat`, `Transport`, what a community can do, and what a platform and a subcommand are.                 |
| [`internal/bot`](../internal/bot)               | The runtime: filtering, handler goroutines, shutdown.                                                                                           |
| [`internal/bot/fake`](../internal/bot/fake)     | An in-memory `Transport` and a made-up community for the REPL and the tests.                                                                    |
| [`internal/bot/hub`](../internal/bot/hub)       | Joining the transports of several platforms into one.                                                                                           |
| [`whatsapp`](../whatsapp)                       | The WhatsApp platform, and the only package that imports whatsmeow: connection, pairing, addresses, event translation, and group admins.        |
| [`discord`](../discord)                         | The Discord platform, and the only package that imports disgo: the gateway session, addresses, event translation, permissions, and role order.  |
| [`telegram`](../telegram)                       | The Telegram platform, and the only package that imports go-telegram: long polling, addresses, event translation, formatting, and group admins. |
| [`internal/community`](../internal/community)   | The community bot's platforms and modules.                                                                                                      |
| [`internal/team`](../internal/team)             | The team bot's platforms and modules.                                                                                                           |
| [`internal/azumi`](../internal/azumi)           | The azumi bot: when it answers and what it says to the model, its limits, its stickers, and what it keeps for a chat.                           |
| [`internal/sticker`](../internal/sticker)       | Making stickers and their sounds of what a message brings, for the ready module and for azumi.                                                  |
| [`internal/youtube`](../internal/youtube)       | Running `yt-dlp` to find, describe, read and download videos, for the ready module and for azumi.                                               |
| [`internal/unasked`](../internal/unasked)       | Speaking in a chat when nobody asked: when a bot may, how the model is invited, and what to send of its answer.                                 |
| [`internal/board`](../internal/board)           | Reading a public vote, and working out how one project stands in it.                                                                            |
| [`internal/cron`](../internal/cron)             | Reading the five fields of a cron schedule, and telling whether one was due in a span of time.                                                  |
| [`internal/aitest`](../internal/aitest)         | A made-up Claude for the tests of a bot that answers with one.                                                                                  |
| [`internal/speech`](../internal/speech)         | The clients of the transcription and speech synthesis servers.                                                                                  |
| [`internal/media`](../internal/media)           | Converting images, GIFs, video and audio via `ffmpeg` and `ffprobe` for stickers and voice notes.                                               |
| [`internal/ogg`](../internal/ogg)               | Putting the Opus packets of a call into an Ogg file, and taking them out of one.                                                                |
| [`internal/sqlite`](../internal/sqlite)         | Opening the shared database with foreign keys, WAL mode, and a busy timeout, or only if it exists.                                              |
| [`internal/ratelimit`](../internal/ratelimit)   | The per-user sliding-window limiter.                                                                                                            |
| [`internal/command`](../internal/command)       | Routing `!name args` to commands, reactions, and `help`.                                                                                        |
| [`internal/latex`](../internal/latex)           | The latex module: the `latex` command, its limits, the embedded Mitex package, and the welcome.                                                 |
| [`internal/chrome`](../internal/chrome)         | Taking a picture of a web page with Chrome, whose connections all pass through a proxy that refuses private addresses.                          |
| [`internal/openweb`](../internal/openweb)       | The links of a message, files by their address, and a dialer that opens public addresses only.                                                  |
| [`internal/typst`](../internal/typst)           | Running the `typst` binary under resource limits in a private directory.                                                                        |
| [`internal/flow`](../internal/flow)             | The flow module: user state, conversation history, actions, templates, and replies.                                                             |
| [`internal/flow/fsm`](../internal/flow/fsm)     | Parsing and validating a flow, and choosing the next node.                                                                                      |
| [`internal/flow/names`](../internal/flow/names) | Picking a first name from typed text or a profile name.                                                                                         |

## Public API

A bot outside this repository imports the root package, `module`, `messaging`,
`ai`, `discord`, `whatsapp`, `telegram`, and the packages under `features`.
Their exported signatures name no internal type. Adding a name there is a
promise to keep it, so add one when a bot needs it. Everything else stays
internal and can change. The community bot and the team bot are each a
`botkit.Bot`, as an outside bot is.

`botkittest` is public too. It starts the bot through `cli.Run`, as the binary
does, over the in-memory transport. The templates of `cmd/new` are code that
uses the API, and its test builds them against the checkout, so a change that
breaks a new bot fails there.

[`ai`](../ai) is the only package that imports the Claude SDK, and a lint rule
keeps it so. It asks the model, runs the tools that the model calls, and counts
what that costs. It decides nothing about a bot: who may ask, how much they may
spend, what of a conversation the model reads and where the answer goes belong
to the module that uses it, as [`features/assistant`](../features/assistant)
does.

A `module.Tool` names nothing of the SDK, so a feature offers tools without
knowing which AI uses them. `module.Build` collects the tools of all modules,
with what each tells an AI, and hands them to each `Equip`. The toolbox itself
refuses a tool that is off or does not serve the chat, and `ai` tells the model
the `Guide` and the `Knows` of the modules, so no AI module has to do either.

How to use it is in [writing a bot](writing-a-bot.md).

## Assembly

A binary builds a [`cli.Command`](../internal/cli/cli.go) and calls `cli.Main`.
`internal/cli` reads the settings, opens SQLite, builds the app from the bot's
modules, creates the rate limiter, opens the transport of each chosen platform,
and starts the runtime and the bot's jobs. The binaries hold no connection or
process lifecycle code.

A [`messaging.Platform`](../messaging/platform.go) is a service a bot can run
on. It opens the transport, parses the addresses an operator types, and adds its
own subcommands: `pair` belongs to WhatsApp. `internal/cli` imports no platform.
A bot lists the platforms it supports, and `BOTKIT_PLATFORMS` chooses among
them.

A [`cli.Job`](../internal/cli/jobs.go) is work a bot repeats while it is
connected. A job runs in one goroutine, so it never overlaps itself, and every
job stops before the app closes. A failed run is logged and tried again at the
next interval.

A [`cli.Hook`](../internal/cli/http.go) is an HTTP request a bot answers, so
another program can make it act. `internal/cli` owns the listener, the token,
the limits, and the statuses, and a hook sees only requests that carry the
token. A public hook sees every request and checks it itself. The port opens
before the bot connects, so a request that comes too early fails and can be sent
again. It closes before the app does, and the requests in progress get 5 seconds
to finish.

[`internal/site`](../internal/site/site.go) is the website, at the same address.
It checks its own password and session, never the token of the hooks. It knows
no module: it shows the switches, figures and pages that `module.Build`
collected, and the accounts that the transport says it runs as. It takes things
from one chat to another through `module.Carrier`, which gives each its own
transaction and holds off the events that change the chats. The public page is
the one thing it does not draw: a module writes it whole as `module.Front`, so
that each bot has a look of its own. The browser side of the rest is in
`internal/site/web`, and the build of it in `internal/site/dist` is committed,
so a Go program that imports botkit has the website without a JavaScript tool.
After a change there run `mise run site`; `mise run check` fails when the two
differ.

## Runtime boundary

`internal/bot` receives events from a `messaging.Transport` and hands accepted
messages to the `App` on handler goroutines. It drops own, unlisted-chat,
non-allowed, unwanted, rate-limited, and over-capacity messages before the app
sees them. It answers a refused message from a separate pool of four, so refusal
replies cannot take a handler slot from real work. `refusals` bounds concurrent
refusal replies only. It does not bound aggregate outbound traffic, which can
grow with the flood rate.

An `App` that is a [`messaging.Observer`](../messaging/app.go) also reads every
accepted message, wanted or not. One goroutine gives them to it in order from a
queue of 1,000. When the queue is full, the message is not observed and
`message_unobserved` is recorded, so a slow observer never holds up the
connection.

An `App` that is a [`messaging.Screener`](../messaging/app.go) decides first
whether the bot goes on with a message. One goroutine screens them in order from
a queue of 1,000, ahead of the `Observer`, the `wants` check and the rate limit.
A message that arrives when the queue is full is dropped as busy. A screening
that fails lets the message through, so a broken filter does not silence the
bot.

A pressed [`messaging.Button`](../messaging/button.go) arrives as a message
whose text is the button's command, so the command router handles it like any
other. It skips the `Screener`. A transport without buttons implements neither
`messaging.Buttons` nor `messaging.ButtonReplier`, and gets the commands as
text.

The runtime owns one lifetime context. A caller cancellation stops the run. A
session end stops it and returns a [`SessionEndedError`](../messaging/event.go),
which `internal/cli` turns into exit status 78.

`messaging.Transport` is the boundary to the messaging service. `whatsapp`
implements it over whatsmeow, `discord` over disgo, `telegram` over go-telegram,
and `internal/bot/fake` in memory. Lint rules in
[`.golangci.toml`](../.golangci.toml) stop other packages from importing those
libraries.

A transport whose groups are communities the bot can manage also implements
[`messaging.Community`](../messaging/community.go): it finds members, removes
them, and says whether a member may do an action. What only some services have
is an interface of its own. Discord implements `messaging.Roles`,
`messaging.Channels`, `messaging.TimeOuts`, and `messaging.Calls`, and Telegram
only `messaging.TimeOuts`. A command that needs one asks for it and answers that
the community has none when it is missing, so a module runs everywhere and never
asks which service it is on.

A WhatsApp channel has no members the bot can manage, so it is a place to post
and never a `messaging.Community`. The transport itself implements
`messaging.Broadcasts`, which finds a channel from its link. The hub asks each
platform, so a Discord server can use one too. The transport says whether the
channel belongs to the bot's account alone, and `module.Request` then lets only
an owner of the bot use it. Each time the transport sends there, it checks that
the operator listed the channel or the bot made it, and that the account still
administers it, because a scheduled post outlives both.

A community that can get new chats implements `messaging.ChatMaker`, as both
platforms do. A transport that can start a community or a channel of its own
implements `messaging.Founder`, as WhatsApp does. WhatsApp may not let the bot
add the person who asked. [`whatsapp`](../whatsapp/store.go) then remembers a
promise and makes them an admin when they enter.

Both interfaces delete any place the account may delete. The
[`places`](../features/places/store.go) module is what limits `!delete`: it
records each place it makes in `places_made`, and looks only there.

`messaging.Channels` finds and lists the chats of a community, and
`messaging.Invites` gets a link to one. `messaging.ChatLinker` moves a chat that
exists into a community or out of it, which only WhatsApp can do. WhatsApp can
refuse one group without an error that reaches the bot, so the transport reads
the group back after each move.

A message names its chat and its community. On Discord these are the channel and
the server. WhatsApp sends only the group, so `whatsapp` keeps
[the place of each group](../whatsapp/places.go): the community it is linked to,
or the group itself when there is none. It reads the list again after a
connection, after joining a group, and after a link changes. While WhatsApp has
not answered, the community is empty, and a command in that group is refused
instead of filing data under the wrong community. On Telegram the community is
the group, and the chat is a topic of it when it has topics.

Telegram does not tell a bot whose a username is. `telegram` keeps the usernames
of the people who wrote or joined, and checks with Telegram that the person
still has the name before it uses one. Telegram also gives a group another ID
when it becomes a supergroup. `telegram` keeps [both IDs](../telegram/groups.go)
and shows the rest of the bot only the first.

An app reaches the community through `messaging.Chat`. An app that implements
`messaging.JoinHandler` hears about new members. Work that outlasts its message,
such as a call, runs in `Chat.Go`: it frees the handler slot, and the runtime
ends it on shutdown.

`messaging.Calls` gives a module what each person in a call said, one sentence
at a time, as an Ogg file. The transport reports whoever is in the call first,
and keeps nothing a person said before the module returned from that report. So
a module can tell people before it hears them, and one that cannot tell them
returns an error and hears nothing. Discord encrypts calls end to end (DAVE).
`discord` uses [dave-go](https://github.com/thomas-vilte/dave-go) for it,
because Discord's own library would need cgo.

`messaging.Players` lets a module be heard in a call. The module hands a
`Player` one Ogg file of Opus at a time, and the transport paces its packets.
`Player.Audience` is who hears it, without bots, so a module can leave an empty
call and count votes.

A `messaging.Address` names a user or a chat. It ends with its service, as in
`80351110224678912@discord`. Only the platform that made it reads the rest. The
transport also says how an ended session is fixed, since the answer differs by
service.

A bot on several platforms gets one transport, the
[`hub`](../internal/bot/hub/hub.go). It sends through the platform that owns the
recipient's address, so the app never asks where a message came from. What only
some platforms can do, such as replying to a slash command or managing a
community, stays on their own transports. The hub is a
[`messaging.Joined`](../messaging/client.go): `messaging.ServiceFor` gets the
owner's transport from it, and `messaging.ReplyText`, `messaging.CommunityAt`,
and the other helpers look for the ability there. How large a file or a poll can
be also depends on the service: `messaging.LimitsOf` tells it for an address,
and a transport that says nothing gets the limits that every service takes. A
platform whose session ends is left out until the next start, and the others go
on. The session of the bot ends when the last one does. Any other failure to
connect stops the bot, and the service manager starts it again.

An app writes its commands once, as text. An app that implements
[`messaging.CommandLister`](../messaging/menu.go) also describes them, and a
transport that implements `messaging.CommandMenu` shows them in the service's
own menu. Discord and Telegram show slash commands and WhatsApp has no menu. The
transport turns a picked command into the message the user would have typed, so
permissions, rate limits, and the command itself do not know the difference.
`messaging.Replier` lets the transport answer such a message in its own place.
`Chat.Send`, `Chat.Post`, and `Chat.React` use it. `Chat.Ask` sends its question
through `messaging.Asker` where there is one, because Telegram gives a bot in a
group only the messages that reply to it.

`SendText` returns a [`messaging.Sent`](../messaging/message.go), which names
the messages that carry the text, and `EditText` changes them. A long text takes
several messages on Discord, so an edit may add some or delete some, and returns
the new `Sent`.

Every `messaging.Community` names the chat for its announcements, so a module
asks for it instead of knowing what WhatsApp and Discord call it. News goes out
through [`messaging.Publish`](../messaging/publish.go). A transport that
implements `messaging.Publisher` also passes it to the chat's followers, as
Discord does for an announcement channel. Replies and log entries use
`SendText`, because what is published leaves the community.

## Commands and permissions

The router in `internal/command` runs the command that a message names, and
turns its result into a reaction and a reply. A message that names no command
goes to the modules that want it.

The only list of people the bot keeps is `BOTKIT_OWNERS`, for what would belong
to the bot's own account. A module asks `module.Host.IsOwner`. The router lets
everyone run a command, and each command asks `messaging.Community.Authorize`
about the action and its target. `discord` answers from the server's permissions
and role order, `whatsapp` from the group's admins, and `telegram` from the
permissions of each admin, so the community's own settings stay the only list of
moderators.

What the bot itself does is a separate question, because Discord gives each bot
permissions of its own. An app lists its
[`messaging.Duties`](../messaging/duties.go): whether it works in communities at
all, and the actions its commands and the tools of its AI carry out. `discord`
turns them into the invite link.

## Modules

A [`module.Module`](../module/module.go) is one feature of a bot: its commands,
what it does with other messages and when a member joins, its jobs, and its
hooks. `module.Build` makes a bot of a list of them, so a new bot picks the
features it needs and adds its own. `internal/community` is such a list:
`roles`, `moderation`, `welcome`, `posts`, `places`, `connect`, `events`,
`transcribe`, `stickers`, `say`, `polls`, and `identity`. `internal/team` is
another: `tasks`, `posts`, `transcribe`, and `identity`. The latex and the flow
bot are one module each.

[`module.Switches`](../module/switches.go) keeps which named modules are off, in
the table `module_switches`. `module.Build` puts the check in front of all that
a module runs, so no module checks its own switch.

A module creates its own tables and reads no other module's. It asks the other
package instead, as `tasks` asks `identity.People` which accounts are one
person's. `module.Settings` keeps the values a community changes from the chat,
under the community's address and the module's name, so one process serves
several communities. When a member joins, every module runs, even when another
fails.

The community of a WhatsApp group changes when an admin links or unlinks it.
[`module_places`](../module/places.go) remembers the last community of each
chat. Before a command or a join runs, a chat found in another community has its
settings moved there, and each module moves its own tables in `OnMove`, all in
one transaction. When the bot deletes a place,
[`Request.Forget`](../module/command.go) drops the settings that name it and
each module drops its own rows in `OnDelete`.

The `scheduled-posts` job of [`posts`](../features/posts/posts.go) runs every
minute. A post is moved to its next time before it is sent, so a crash loses one
and never repeats it. A failed send moves it back, and the next run tries again
for up to 15 minutes.

[`identity`](../features/identity/identity.go) keeps which accounts belong to
one person. It works on addresses, which name their service, so it knows no
platform. Both accounts write to the bot, so each service vouches for its own
side, and no website has to sign anyone in. Its commands are `InDirect`: the
router refuses them in a group, where others would read the code.

[`connect`](../features/connect/connect.go) keeps which communities announce in
each other. It also works on addresses alone. `messaging.Chat.CommunityOf` and
`messaging.Chat.Publish` reach a community on any platform of the hub. They
check no permission there, so a module asks first that both communities agreed.
A connection is a pair and never a set: in a set, one member could admit a
community that the others never agreed to. It also keeps the feeds that get the
announcements of a community. `connect.Network`, which `events` uses, leaves
them out, because nobody can answer in a feed.

[`events`](../features/events/events.go) joins three other modules. It asks
`connect.Network` who hears of an event, `identity.People` which answers are one
person's, and `posts.Clock` for the timezone. It asks each time and copies
nothing, so a connection or a link that ends stops counting at once. An event
keeps the timezone it was announced in. An answer keeps the chat it was written
in, which is where the `event-reminders` job writes. The job marks an answer as
reminded before it sends, for the same reason as a post.

[`tasks`](../features/tasks/tasks.go) saves a task before it announces it, since
the announcement shows the number. A program's task that cannot be announced is
removed again, so the program can retry without leaving a task that nobody heard
of.

## Flow app

`internal/flow/fsm` parses, validates, and routes. `internal/flow` applies one
message as one turn: [`Store.Turn`](../internal/flow/store.go) loads the user's
state, runs the turn, and saves the state and history in one transaction. The
app sends the replies after the save. The store is the only writer of flow state
and history. Its per-user lock is in memory, which is why
[one process runs on each database](running.md).

### Flow state

`user_state` holds one row per user. `conversation_history` is the append-only
record of text in both directions, including reminders.

| Column                                                     | Meaning                                       | Written by                                                                                                                                  |
| ---------------------------------------------------------- | --------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| `current_node`                                             | Current node of the flow                      | An inbound turn: a matching transition, a restart at `start_node`, or no change on a fallback.                                              |
| `user_name`                                                | Name from the profile or `save_user_name`     | An inbound turn on a name transition: set, cleared, or kept.                                                                                |
| `course_interest`, `selected_course_id`, `consulted_price` | Lead facts                                    | Only their named inbound actions.                                                                                                           |
| `last_choice`                                              | Last choice in the guide                      | An inbound `remember_choice` action. The reminder reads it.                                                                                 |
| `follow_up_opt_in`                                         | Consent to reminders                          | An inbound `opt_in_follow_up` (true) or `opt_out_follow_up` (false). The scheduler only reads it.                                           |
| `last_follow_up`                                           | UTC time of the latest claim or reminder sent | The scheduler. See [Reminders](#reminders). Inbound turns never change it.                                                                  |
| `voucher_path`                                             | Latest voucher                                | An inbound voucher action.                                                                                                                  |
| `requires_human_agent`                                     | The hand-off flag                             | An inbound turn raises it, and only the turn that escalates. A save never lowers it. Only `handoff clear` lowers it, from a second process. |
| `last_updated`                                             | Time of the last committed inbound turn       | Every inbound turn, including fallbacks and unsupported media. A reminder never changes it, so it cannot reset the 24-hour clock below.     |

An inbound turn writes the row and appends to `conversation_history`. The
scheduler changes one column, `last_follow_up`, when it claims a reminder and
when it releases the claim ([Reminders](#reminders)). It never changes
`current_node`, `user_name`, the lead facts, `last_choice`, the consent, the
voucher or hand-off columns, or `last_updated`. After a send it only appends to
`conversation_history`. The per-user lock serializes the bot's own writes. The
one write from outside the bot, `handoff clear`, takes no lock; see
[Data ownership](#data-ownership).

A conversation is stale when the later of `last_updated` and `last_follow_up` is
more than 24 hours old. A stale conversation restarts at `start_node`.

A claim newer than `last_updated` counts as activity. A reply to a reminder
therefore resumes the live flow. A user who returns after that day starts again.

### Reminders

[`App.FollowUp`](../internal/flow/app.go) sends one reminder to each user who
has opted in and has had none for 24 hours. The bot's `follow-up` job calls it
every hour while `run` is active. A reminder moves in three steps:

1. **Claim.** Under the lock, the store sets `last_follow_up` to `now` for each
   eligible user. The write leaves `last_updated` alone.
2. **Send.** The app sends the text outside the lock. If the send fails, the
   store clears `last_follow_up` for that claim, and a later check retries.
3. **Record.** After a send that succeeds, the store appends the reminder to
   `conversation_history`. If that append fails, the claim stays, so the user
   gets the reminder at most once.

A user who opts out after the claim still gets the reminder already claimed.

## Latex module

`internal/latex` passes one expression to `internal/typst`, which runs the
binary named by `LATEX_TYPST_BIN` with the embedded Mitex package and never
downloads packages. The command turns empty input, invalid input, and limit
violations into chat notices. The router adds the reaction and returns the error
to the runtime. The module also answers greetings and keeps the
`latex_user_state` table.

## Data ownership

```text
whatsapp           whatsapp_channels, whatsapp_promises, session tables of whatsmeow
telegram           telegram_supergroups, telegram_usernames
module             module_places, module_settings, module_switches, module_people,
                   module_vault
internal/flow      user_state, conversation_history, voucher files in FLOW_VOUCHER_DIR
internal/latex     latex_user_state
features           the tables of each feature
internal/azumi     the tables of Azumi
```

The CLI opens one SQLite database for the session and the app's data. Each
package makes its own tables from its `internal/tables/schema.sql`, except those
of whatsmeow, which that library makes.

Inside a feature, and inside Azumi, one store owns each table. It lives in a
file whose name ends in `store.go`, such as
[`github_store.go`](../internal/azumi/github_store.go). Its methods take and
return values of the feature. The code that talks to a chat, a page or the model
calls them, and decides what to tell people. The assistant has no such file: its
code calls the queries in `internal/tables` directly.

[sqlc](https://sqlc.dev) checks the queries of every package with tables, which
[`sqlc.yaml`](../sqlc.yaml) lists. Such a package has a package
`internal/tables`, as [tasks](../features/tasks/internal/tables/schema.sql)
does. `schema.sql` makes the tables, and `queries.sql` holds the SQL. The
assistant and Azumi have a file for each kind of thing in `queries` instead.
sqlc writes a Go method for each query, with the types of the columns. A query
that names a column that is not there fails `mise run check`, and so does Go
code that is older than its query.

The linter refuses SQL in Go code. Only `module/storage.go` and the tests may
have it: `Together` begins a transaction, and `AddColumn` changes a table that
it knows only by name.

A second process writes to that database while the bot runs: the operator
command `handoff` (flow bot). It owns one transition, and the package that owns
the table still defines it:

| Command              | Process     | Writes                                       | Owner                |
| -------------------- | ----------- | -------------------------------------------- | -------------------- |
| `handoff clear`      | the command | `user_state.requires_human_agent = 0`.       | `internal/flow`      |
| Chat commands, posts | the bot     | `module_settings` and the modules' tables.   | `module`, `features` |
| Turns, follow-up     | the bot     | The rest of `user_state`, both history rows. | `internal/flow`      |

The commands open an existing database only. A missing file is an error that
names the path, and the command creates nothing, so a command run from another
directory or without the bot's environment cannot report success on a database
the bot does not read. The database exists after `pair` or the first `run`.

The per-user lock covers only the bot's own turns. The commands take none: each
is one atomic statement, and the flow store's saves leave `requires_human_agent`
alone unless the turn raises it.
