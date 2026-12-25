# Discord

A bot connects to Discord as a bot user. A bot user belongs to an application
that you create in Discord's developer portal, and signs in with a token. There
is no pairing. Create one application for each bot.

## Create the bot user

1. Open <https://discord.com/developers/applications> and create an application.
2. On the Bot page, turn on **Message Content Intent** and **Server Members
   Intent**. Discord refuses the connection while either is off.
3. On the same page, choose Reset Token and copy the token. Discord shows it
   once.
4. Set the token as `DISCORD_TOKEN` in `.env`, or in the service's environment
   file. Anyone who has the token controls the bot, so keep it out of git. To
   revoke a token, reset it.

## Invite the bot to a server

Run the bot. It logs a link that asks for the permissions its commands need, and
those of the tools of its AI. Open the link and pick a server where you have
Manage Server.

When a server withholds one of those permissions, the bot logs which, with a
link for that server. The bot still runs there. A command that lacks its
permission refuses, and most of them answer with the same link.

`!listen` needs View Channels, Send Messages, and Connect in the voice channel
itself. Speak is not needed: the bot joins muted. `!play` of the
[jukebox](jukebox.md) needs Speak too.

Discord often lets only moderators write in an announcement channel. Give the
bot's role View Channel and Send Messages there. The bot refuses to post in a
channel where it lacks either.

The flow bot answers direct messages only, so it needs none of them. Discord
delivers a direct message to a bot from someone who shares a server with it.

The community bot can only give a role that sits below its own, and can only
time out or kick a member whose top role does. In Server Settings, under Roles,
drag the bot's role above the roles it should manage.

## Run

```bash
mise exec -- bin/botkit-community run
BOTKIT_PLATFORMS=discord mise exec -- bin/botkit-latex run
```

The flow and the latex bot run on WhatsApp unless `BOTKIT_PLATFORMS` says
otherwise. `whatsapp,discord` runs a bot on both at once.

One process serves every server the bot is in. The community bot keeps separate
settings for each; see [the community bot](community-bot.md).

## Slash commands

Every bot but flow publishes its commands as slash commands each time it
connects. The list replaces the one the application had, so two bots must not
share an application. A typed command such as `!warn` works too.

The bot shows "thinking" until it answers. A command with nothing to say shows
✅ or ❌ there. Everyone in the channel sees the answer. If Discord refuses the
list, the bot logs a warning and runs on typed commands alone.

## Addresses

Discord's Copy ID, in Developer Mode, gives the ID of a user or a channel. Use
it where a command or a setting asks for an address. A bot prints it with its
service, as `80351110224678912@discord`. To the latex bot, a group on Discord is
one channel.

A bad or missing token, or an intent that is off, stops the bot with exit status
78 and a log line that says what to do. See [Running](running.md#exit-statuses).
