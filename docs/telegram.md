# Telegram

A bot connects to Telegram as a bot user, through Telegram's Bot API. The user
signs in with a token that Telegram's own bot, BotFather, gives. There is no
pairing. Create one bot user for each bot.

## Create the bot user

1. In Telegram, write `/newbot` to [@BotFather](https://t.me/BotFather) and
   answer its questions.
2. Set the token it gives as `TELEGRAM_TOKEN` in `.env`, or in the service's
   environment file. Anyone who has the token controls the bot, so keep it out
   of git. To replace it, write `/revoke` to BotFather.

## Run

```bash
BOTKIT_PLATFORMS=telegram mise exec -- bin/botkit-community run
```

`telegram,discord` runs a bot on both at once. Only one process can use a token.
A token that is wrong, or that another process or a webhook uses, stops the bot
with exit status 78 and a log line that says what to do. See
[Running](running.md#exit-statuses).

## Add the bot to a group

Add it as any other member. In a group, Telegram shows a bot only commands that
start with `/`, replies to the bot, and who joined. To let it read everything,
so that `!warn` or a tag works, do one of these:

- Make the bot an admin of the group.
- Write `/setprivacy` to BotFather, choose Disable, then remove the bot from the
  group and add it again.

As an admin, the bot needs **Ban Users** to kick and to time out, and **Invite
Users via Link** to make an invite. A command that lacks its permission says
which one.

Whoever writes a command needs the permission for it too:

| Action                        | The admin needs       |
| ----------------------------- | --------------------- |
| Settings, greetings, posts    | Change Group Info     |
| Warnings, kicks, and timeouts | Ban Users             |
| `!invite`                     | Invite Users via Link |

Nobody can warn, kick, or time out an admin. A kicked person can come back.

## What is different

- **Commands** are also in the menu that opens with `/`. Telegram allows only
  small letters, digits, and `_` in a name there. The bot also writes a command
  with `/` in its answers, so `!warn` shows as `/warn`.
- **Questions** from `Chat.Ask` open a reply in the app of the person asked. If
  they close it and write a plain message, a bot that does not read everything
  in the group never gets the answer.
- **Topics** of a group are chats of one community, as the channels of a Discord
  server are. The bot answers in the topic it was asked in.
- **Usernames** lead to a person only when the bot saw them write or join.
  Telegram does not tell a bot whose a username is. Reply to a message, or use
  the ID, for anybody else.
- **Timeouts** need a supergroup, which Telegram makes of a group when it grows
  or turns on a feature such as topics, or when you choose what an admin may do.
- **A group that becomes a supergroup** gets a new ID from Telegram. The bot
  keeps the group's first address and everything it saved about it. Use that
  address in settings such as `BOTKIT_CHATS`, not the new ID. Telegram holds the
  notice for a day, so a bot that was off for longer takes it for a new group.
- **Reactions** are a fixed set, so the bot reacts with 👍 for ✅ and 👎 for ❌
  and 🚫.
- **Files** over 20 MB cannot be downloaded by a bot.
- **Ignored**: other bots, posts of a channel, and admins who write anonymously.
- **Not there**: roles, new chats, and calls. The commands for them refuse.

## Addresses

A bot prints a user as `123456789@telegram`, a group as
`-1001234567890@telegram`, and a topic as `-1001234567890:45@telegram`. To find
the address of a chat, see
[configuration](configuration.md#limit-the-bot-to-some-chats).
