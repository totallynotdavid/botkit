# The community bot

The community bot helps run a Discord server, or a group on WhatsApp or
Telegram. It greets new members, lets members pick roles, helps moderators,
posts on a schedule, plans events and reminds whoever goes, writes down voice
messages and calls, turns media into stickers, speaks text as voice notes, links
the accounts one person has on several platforms, and announces in several
communities at once. Each community configures it from the chat, and its
settings apply to that community only. A community is a Discord server, a
WhatsApp group, a Telegram group, or a
[WhatsApp community](#whatsapp-communities) with all its groups.

It runs on Discord unless `BOTKIT_PLATFORMS` says otherwise. First
[create its Discord user](discord.md) or [its Telegram user](telegram.md), or
[pair it](pairing.md) with a WhatsApp account and add that account to the group.
To try the commands without an account, use the
[REPL](repl.md#a-made-up-server).

## Commands

Commands start with `!`, or with `BOTKIT_PREFIX`. They work in a group, or in
any channel the bot can read. The commands for
[linked accounts](#linked-accounts) work only in a direct message,
`!transcribe`, `!sticker`, `!say`, `!poll`, `!create`, and `!delete` work in
both places, and the others never work in a direct message. `!help <command>`
shows the usage and examples. The bot reacts ✅ to a command that worked and ❌
to one that did not, and ignores a command it does not know, since another bot
may own it.

On [Discord](discord.md#slash-commands) and Telegram, the same commands are also
slash commands, such as `/warn`. In a Telegram group, `!warn` works only
[when the bot may read everything](telegram.md#add-the-bot-to-a-group).

A role or channel is written as a mention, an ID, or a name. A member is written
as a mention or an ID, since two members can share a name. On WhatsApp, a phone
number such as `+51999999999` works too.

Two words name a channel on every platform. `here` is the chat the command is
written in. `announcements` is where the community tells its members news:

- On Discord, the channel named `announcements`, or else the server's only
  announcement channel.
- In a WhatsApp community, its announcement group. The bot's account must be an
  admin of the community to write there.
- In a WhatsApp group without a community, and in a Telegram group, the group
  itself.

`!post` and [`!connect`](#connected-channels) also take the invite link of a
WhatsApp channel, such as `https://whatsapp.com/channel/0029Va...`. It works
from Discord too, when the bot also runs on WhatsApp. Who may use a channel
depends on how the bot got it:

- The admins of every community can use a channel that the operator lists in
  [`BOTKIT_WHATSAPP_CHANNELS`](configuration.md#post-to-whatsapp-channels).
- Only the users in `BOTKIT_OWNERS` can use a channel that the bot
  [made](#new-groups-channels-and-communities) and the operator did not list.

| Command                                            | Does                                                   |
| -------------------------------------------------- | ------------------------------------------------------ |
| `!roles`                                           | Lists the roles members can pick.                      |
| `!roles add <@role>`, `!roles remove <@role>`      | Changes that list.                                     |
| `!join <role>`, `!leave <role>`                    | Picks or drops a role from the list.                   |
| `!warn <@member> <reason>`                         | Warns a member and keeps the warning.                  |
| `!unwarn <@member>`                                | Removes the member's latest warning.                   |
| `!warnings [@member]`                              | Shows your own warnings, or a member's.                |
| `!timeout <@member> <length> [reason]`             | Stops a member from writing.                           |
| `!timeout <@member> off`                           | Lifts the timeout.                                     |
| `!kick <@member> [reason]`                         | Removes a member from the community.                   |
| `!modlog <channel>`, `!modlog off`                 | Reports every moderation action in a channel.          |
| `!modguard [warn <span \| off> \| cap <n \| off>]` | Shows or sets kick guardrails.                         |
| `!welcome set <text>`, `!welcome off`              | Greets new members. `{user}` mentions the member.      |
| `!welcome channel <channel>`                       | Moves the greeting to another channel.                 |
| `!welcome test`                                    | Greets you in the current channel, to check the text.  |
| `!autorole <@role>`, `!autorole off`               | Gives a role to every new member.                      |
| `!post daily <hh:mm> <channel> <text>`             | Posts a text every day.                                |
| `!post weekly <day> <hh:mm> <channel> <text>`      | Posts a text every week.                               |
| `!posts`, `!unpost <number>`                       | Lists or removes scheduled posts.                      |
| `!timezone`, `!timezone <Area/City>`               | Shows or sets the timezone of posts and events.        |
| `!event <day> <hh:mm> <title>`                     | Plans an event, here and in every connected community. |
| `!events`                                          | Lists the coming events and how many people go.        |
| `!yes`, `!no`, `!yes <number>`, `!no <number>`     | Says whether you go to an event.                       |
| `!cancel <number>`                                 | Cancels an event of this community and tells everyone. |
| `!create group <name>`                             | Makes a group, or a channel on Discord.                |
| `!create channel <name>`                           | Makes a channel.                                       |
| `!create announcements <name>`                     | Makes a place that only admins and the bot write in.   |
| `!create community <name>`                         | Makes a WhatsApp community.                            |
| `!delete <place>`, `!delete confirm`               | Deletes a place the bot made.                          |
| `!places`                                          | Lists the groups or channels the bot is in.            |
| `!places add <group>`                              | Adds a WhatsApp group to the community.                |
| `!places remove <group>`                           | Takes a WhatsApp group out of the community.           |
| `!invite`, `!invite <channel>`                     | Gets a link to the community, or to one place.         |
| `!connect`, `!connect <code>`, `!connect confirm`  | Connects two communities.                              |
| `!connect <channel link>`                          | Connects a WhatsApp channel.                           |
| `!connections`, `!disconnect <number>`             | Lists what is connected, or ends one connection.       |
| `!announce <text>`                                 | Posts news here and everywhere that is connected.      |
| `!transcribe`, in reply to a voice message         | Writes down what it says.                              |
| `!sticker`, with or replying to image/GIF/video    | Turns it into a WebP sticker.                          |
| `!sticker <name>`                                  | Sends a kept sticker.                                  |
| `!stickers`, `!stickers keep <name>`               | Lists the kept stickers, or keeps one.                 |
| `!stickers remove <name>`                          | Removes a kept sticker.                                |
| `!say <text>`                                      | Speaks text as a voice message.                        |
| `!poll <question> \| <option> \| <option>`         | Asks the chat to vote.                                 |
| `!listen`, `!hangup`                               | Writes down the call you are in, or stops.             |
| `!link`, `!link <code>`, `!link confirm`           | Links two of your accounts.                            |
| `!accounts`                                        | Lists the accounts you linked.                         |
| `!unlink`, `!unlink <number>`                      | Unlinks this account, or another from the list.        |

A timeout length is a number with `m`, `h`, or `d`, such as `10m`, `2h`, or
`7d`, up to 28 days. A greeting, a warning's reason, a post, an announcement,
and the title of an event hold up to 1500 characters.

Until `!welcome channel` names one, greetings go to the group on WhatsApp and
Telegram, or to the Discord server's system messages channel. A server without
that channel gets no greeting.

WhatsApp groups have no roles or timeouts, and the bot cannot join their calls.
There it refuses `!roles`, `!join`, `!leave`, `!autorole`, `!timeout`, and
`!listen`. Telegram groups have timeouts, and the bot refuses the rest there,
and `!create` too.

Where a command takes a `<channel>`, write `here`, `announcements`, or a name.
On WhatsApp the name is that of a group in the same community. `!welcome`,
`!modlog`, and `!post` read it as one word, so write dashes for its spaces:
`!modlog book-club`. On Telegram, use `here` in the topic itself. `!post` also
takes the link of a WhatsApp channel.

A post or an announcement in a Discord announcement channel also goes out to the
servers that follow the channel. Nothing else the bot writes there does.

## Who may do what

The bot keeps no list of moderators. The community's own settings decide.

On WhatsApp, the admins of the group may use every command. In a group of a
WhatsApp community, they are the admins of the community, and an admin of that
group alone is a plain member. The bot's account must be an admin too before it
can kick, make or move a group, or get a link. Nobody can warn or kick an admin.

On Telegram, each admin may do what
[their own permissions allow](telegram.md#add-the-bot-to-a-group).

On Discord, the bot asks for the permission that Discord's own interface asks
for.

| Action                                                 | The member needs               | The bot needs   |
| ------------------------------------------------------ | ------------------------------ | --------------- |
| Settings, greetings, posts, and the moderation log     | Manage Server                  | none            |
| `!modlog`, `!modguard`                                 | Manage Server                  | none            |
| `!roles add`, `!roles remove`                          | Manage Roles                   | Manage Roles    |
| `!autorole`                                            | Manage Server and Manage Roles | Manage Roles    |
| `!warn`, `!unwarn`, `!warnings` of another member      | Timeout Members                | none            |
| `!timeout`                                             | Timeout Members                | Timeout Members |
| `!kick`                                                | Kick Members                   | Kick Members    |
| `!create`, `!delete`                                   | Manage Channels                | Manage Channels |
| `!places`                                              | Manage Server                  | none            |
| `!connect`, `!connections`, `!disconnect`, `!announce` | Manage Server                  | none            |
| `!event`, `!cancel`                                    | Manage Server                  | none            |
| `!invite`                                              | Create Invite                  | Create Invite   |

Rank counts too. A moderator can act only on a member whose top role is below
their own, and can offer only a role below their own. The server's owner is
above every role. Discord allows no timeout for an administrator.

### Moderation guardrails

Kicking a member enforces three guardrails, and records every moderation attempt
and refusal in an audit table:

- **Self and bot protection (always on):** A moderator cannot warn, time out, or
  kick themselves or the bot's own account.
- **Warn before kick:** By default a member must have received a warning within
  the last 24 hours before `!kick` runs. Adjust with `!modguard warn <duration>`
  or turn off with `!modguard warn off`.
- **Daily kick cap:** By default at most 2 kicks succeed in any rolling 24-hour
  window. Adjust with `!modguard cap <number>` or turn off with
  `!modguard cap off`.

`BOTKIT_OWNERS` gives nobody extra power in a community. It says who may ask for
a new WhatsApp community or channel, delete one, or choose where such a channel
gets its news from, because those belong to the bot's account.

## New groups, channels, and communities

`!create` makes places from the chat:

| Place         | On Discord                            | On WhatsApp                                        |
| ------------- | ------------------------------------- | -------------------------------------------------- |
| Group         | A text channel in the server          | A group in the community the command came from     |
| Channel       | The same                              | A channel that anyone can follow from its link     |
| Announcements | A text channel that members only read | A group of the community that members only read    |
| Community     | Refused. A bot cannot make a server   | A community with announcements and a General group |

In a place for announcements, the bot and the admins write. On Discord, those
are the roles that have Manage Channels or Manage Server when the channel is
made. Change who writes there in the channel's own settings. A WhatsApp
community has its own announcement group already, so use this for a second one
about a single topic.

On WhatsApp, the bot answers with an invite link. It also adds whoever asked and
makes them an admin. If their privacy settings do not let the bot add them, they
enter with the link, and the bot makes them an admin then. Nobody but the bot's
account is an admin of a new channel. Add others in WhatsApp.

`!places add` brings a WhatsApp group that already exists into the community.
Both the bot and whoever asks must be admins of that group, and it must be in no
community yet. From then on the community's settings, warnings, and scheduled
posts apply there. `!places remove` takes it out again: the group keeps its
members, and goes back to the settings it had on its own. The announcement group
cannot leave.

An invite from Discord works for seven days. A WhatsApp link works until an
admin resets it in WhatsApp.

Only the users in `BOTKIT_OWNERS` can ask for a WhatsApp community or channel,
in a direct message too. A group that is in no community cannot get more groups.

WhatsApp asks an account to accept its terms for channels before the first one.
The bot does not accept them for you. If the first `!create channel` fails, make
one channel in the app with the bot's account.

### Delete a place

`!delete Book club` deletes a place that `!create` made, and no other. The bot
says what goes away and waits five minutes for `!delete confirm`, from the same
person in the same chat. Nothing brings the place back.

- A Discord channel goes away with its messages.
- A WhatsApp group has no deletion of its own. The bot removes everybody, takes
  the group out of the community, and leaves. The members keep the old messages
  on their phones.
- A WhatsApp community ends, and so do its announcements and its General group.
  Its other groups go on, each on its own.
- A WhatsApp channel goes away for its followers.

The connections and the scheduled posts of the place end with it, and a setting
that named it, such as the welcome channel, is unset. The groups that end with a
community are such places too.

Write the command outside the place that goes away. The bot cannot delete a
group that somebody took out of its community, nor a place made before it kept
this list, in version 0.1.0 and earlier.

## WhatsApp communities

WhatsApp lets an admin link several groups into one community. The bot treats
them as one place:

- The settings, warnings, and scheduled posts are the same in every group.
- `!kick` removes the member from the community and all its groups.
- A person who joins several groups at once is greeted once, in the first one.
  Somebody who joins the community and none of its groups is greeted only when
  `!welcome channel` names a group.

A group keeps what it had when it is linked to a community. Where both have a
setting, the community's stays. A group that is unlinked takes a copy of the
settings and warnings with it, and the posts that go to it. The bot notices at
the next command or the next join in that group.

## Connected communities

Two communities can agree to announce in each other, such as a Discord server
and the WhatsApp community of the same club. The bot must be in both. They can
be on one platform or, with `BOTKIT_PLATFORMS=discord,whatsapp`, on two. The
admins of each side prove that they agree:

1. An admin writes `!connect` in one community. The bot answers with a code that
   works once, for 10 minutes. A new code replaces the earlier one.
2. An admin of the other community writes `!connect <code>` there. The bot tells
   the first community who wrote the code, and where.
3. If that is the right community, an admin of the first one writes
   `!connect confirm` within 10 minutes.

The third step is there because everyone in a chat can read a code posted in it.
Nobody else can use a code that was already written once.

`!announce <text>` then posts the text where each community has its
`announcements`. The other communities also see which one the news is from. If
the bot cannot post in its own community, it posts nowhere. If it cannot post in
another one, it posts in the rest and says which one failed and why.

A connection joins two communities and reaches no third one, even when one of
them is connected to others. It gives no other permission, and moves no settings
or warnings. Either side ends it with `!disconnect <number>`, and the bot tells
the other.

A WhatsApp group with connections loses them when it joins a community, because
the agreement was with that group alone. Connect the community instead.

### Connected channels

`!connect https://whatsapp.com/channel/0029Va...` connects a WhatsApp channel to
the community, with no code to confirm. [Who may use the channel](#commands)
depends on how the bot got it. From then on `!announce` also posts there, only
the text and without the name of the community. `!connections` lists the channel
after the communities, and `!disconnect <number>` ends it.

Once somebody connected a channel, every admin of that community reaches it with
`!announce`. Events are not announced there, because nobody can answer in a
channel.

## Events

`!event fri 19:00 Game night` plans an event. The day is `today`, `tomorrow`, a
weekday, or a date such as `2027-03-06`. The time is in the timezone of the
community, so an admin sets `!timezone` first. A community holds up to 25 coming
events.

The bot writes the invitation in the community's `announcements` and in those of
every [connected community](#connected-communities). People answer `!yes` or
`!no` in a chat of any of them, with the event's number if there is more than
one. A new answer replaces the last one. `!events` shows how many people go, and
no names. Someone who [linked their accounts](#linked-accounts) counts once,
with the last answer from any of them.

An hour before the event, the bot mentions the people who go, each in the chat
where they answered. An event planned less than an hour ahead has its reminder
at the start. A reminder that fails is tried again every minute until 15 minutes
after the start.

Only the community that planned an event can cancel it. The bot announces that
first. If it cannot, the event stays, so nobody goes to an event that quietly
disappeared.

## Scheduled posts

A community holds up to 25 posts. They follow UTC until `!timezone` sets another
clock, such as `America/Lima`. Setting it moves the existing posts to the same
hour on the new clock.

The bot checks once a minute. A post that fails is tried again every minute. A
post that is more than 15 minutes late, because the bot was down or the service
kept refusing it, is skipped until its next time. If the bot crashes while it
sends a post, that post is lost and not repeated.

## Voice messages

Reply to a voice message or an audio file with `!transcribe`, and the bot
answers with the text. Anyone who can read the message can ask. The bot fetches
a recording only when somebody asks for that one, and takes up to 25 MB.

The command exists only when the bot has a
[transcription server](configuration.md#transcription). On Discord, type it: a
slash command does not say which message it answers.

## Calls

On Discord, join a voice channel and write `!listen`. The bot joins your call
and writes what each person says, under their name, in the chat of that voice
channel. Anyone who can read that chat can read the text.

The bot hears nobody in secret. It mentions each person in that chat before it
keeps a word of theirs, and does the same for whoever joins later. If it cannot
write there, it leaves. It ignores other bots.

Anyone who was in the call can stop it with `!hangup`, and so can a member with
Manage Server. The bot also leaves when the last person does, or when somebody
moves or disconnects it. It is in one call per server at a time.

Each sentence goes to the same
[transcription server](configuration.md#transcription) as a voice message, and
without one these commands do not exist. If the server falls far behind or keeps
failing, the bot says so and leaves. The bot needs
[three permissions](discord.md#invite-the-bot-to-a-server) in the voice channel.

## Polls

`!poll When do we meet? | Friday | Saturday` sends a poll of the platform, which
counts the votes and shows them. A person chooses one option. A poll takes 2 to
12 options of up to 100 characters. On Discord it takes 10 options of up to 55
characters, and ends after a week.

## Stickers

Attach or reply to an image, GIF, or short video with `!sticker`. The bot crops
or pads it onto a transparent 512×512 WebP canvas and steps quality/frame rate
down to stay within WhatsApp sticker size caps (100 KB static, 500 KB and up to
6 seconds animated).

Reply to a sticker or to any of those with `!stickers keep <name>`, and anyone
in the community can send it with `!sticker <name>`. A community keeps up to 50.
The person who kept a sticker can remove it, and so can those who manage the
community.

On WhatsApp a sticker can have a sound, which the bot keeps with it. An AI can
also give a sticker a sound of up to 10 seconds: that of its video, that of an
audio someone replies to, or a spoken text. WhatsApp does not tell whether a
phone plays it, and the other services get the sticker silent.

An AI draws a sticker by writing an SVG. `typst` renders it, without scripts or
links, and the bot puts a white edge around it. This needs `typst` and `prlimit`
on `PATH`.

All of this needs `ffmpeg` on `PATH`. Without it the commands do not exist.

## Text to speech

`!say <text>` sends text up to 500 characters to a
[speech synthesis server](configuration.md#text-to-speech), normalizes it to a
mono 48 kHz Ogg/Opus voice message with `ffmpeg`, and sends it back. Without
`BOTKIT_TTS_URL`, `!say` does not exist.

## Linked accounts

A person who is on two services can tell the bot that both accounts are theirs.
The bot must run on both at once, such as with
`BOTKIT_PLATFORMS=discord,whatsapp`. The person proves each account by writing
from it:

1. From one account, they send `!link` to the bot in a direct message. It
   answers with a code that works once, for 10 minutes. A new code replaces the
   earlier one.
2. From the other account, they send `!link <code>`. The bot names the account
   that asked for the code.
3. If that account is theirs, they send `!link confirm`. The bot tells the first
   account too.

The third step protects a person who is handed a stranger's code. Anyone who
confirms it joins the stranger's accounts.

A third account joins the other two the same way. A person who lost a phone
removes its number from another account with `!unlink <number>`.

A link gives no permission. A moderator on Discord is a plain member in a
WhatsApp group until its admins say otherwise.

## What the bot stores

The settings, the roles to pick, the warnings with their reasons, the moderation
audit log, the scheduled posts, the linked accounts, and the connected
communities live in the SQLite file. A linked account is its address and its
name or phone number. `!unlink` deletes it. A connection is the address and name
of both communities and the chats they were connected from, or the address and
name of a channel. `!disconnect` deletes it. An answer to an event is the
address and the mention of the person, the chat they wrote in, and whether they
go. It is deleted with the event, 15 minutes after the start. The file also says
which community each chat belongs to, which WhatsApp channels the bot made, and
who becomes an admin of a new group when they enter it. The bot stores no other
messages, no recordings, and no transcripts. A warning stays after the member
leaves.
