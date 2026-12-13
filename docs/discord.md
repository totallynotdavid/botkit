# Discord

The community bot connects to Discord as a bot user. A bot user belongs to an
application that you create in Discord's developer portal, and signs in with a
token. There is no pairing.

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

On the OAuth2 page, under URL Generator, choose the scope `bot` and these
permissions. Open the URL and pick a server where you have Manage Server.

| Permission           | Needed for                          |
| -------------------- | ----------------------------------- |
| View Channels        | Everything.                         |
| Send Messages        | Everything.                         |
| Add Reactions        | The ✅ or ❌ on each command.       |
| Read Message History | The same reactions.                 |
| Manage Roles         | `!join`, `!leave`, and `!autorole`. |
| Timeout Members      | `!timeout`.                         |
| Kick Members         | `!kick`.                            |

The bot can only give a role that sits below its own, and can only time out or
kick a member whose top role does. In Server Settings, under Roles, drag the
bot's role above the roles it should manage.

## Run

```bash
mise exec -- bin/botkit-community run
```

One process serves every server the bot is in. The bot answers in each one
separately; see [the community bot](community-bot.md).

A bad or missing token, or an intent that is off, stops the bot with exit status
78 and a log line that says what to do. See [Running](running.md#exit-statuses).
