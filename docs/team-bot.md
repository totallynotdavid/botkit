# The team bot

The team bot tells people what they have to do and keeps track of it. A manager
gives a task in a channel, or another program sends one over HTTP. The person
answers `!done`, from any account they linked. The bot also posts reminders on a
schedule.

It runs on Discord unless `BOTKIT_PLATFORMS` says otherwise. First
[create its Discord user](discord.md), then start it with
`mise exec -- bin/botkit-team run`. It also runs in groups on
[Telegram](telegram.md) and WhatsApp. For the notifications of a company, prefer
Discord or Telegram: botkit connects to WhatsApp as a linked device of a normal
account, and WhatsApp can ban an account that sends automated messages.

## Commands

Commands start with `!`, or with `BOTKIT_PREFIX`. On Discord, they are also
[slash commands](discord.md#slash-commands).

| Command                      | Where            | Does                                                            |
| ---------------------------- | ---------------- | --------------------------------------------------------------- |
| `!task <@member> <what>`     | a channel        | Gives a member a task and mentions them.                        |
| `!tasks`                     | a channel        | Lists the open tasks of the server or group.                    |
| `!tasks`                     | a direct message | Lists your own open tasks, from every community.                |
| `!done [number]`             | both             | Marks a task done. Alone, it means your only task.              |
| `!webhook`, `!webhook off`   | a channel        | Lets other programs give tasks in the channel.                  |
| `!post`, `!posts`, `!unpost` | a channel        | [Scheduled posts](community-bot.md#commands).                   |
| `!timezone`                  | a channel        | The timezone of the posts.                                      |
| `!transcribe`                | both             | Writes down a [voice message](community-bot.md#voice-messages). |
| `!listen`, `!hangup`         | a channel        | Writes down a [call](community-bot.md#calls), or stops.         |
| `!link`, `!accounts`         | a direct message | [Linked accounts](community-bot.md#linked-accounts).            |
| `!unlink`                    | a direct message | Unlinks an account.                                             |

Anyone can give a task to themselves. To give one to somebody else, to finish a
task of two other people, or to use `!webhook`, a member needs Manage Server on
Discord, Change Group Info on Telegram, or has to be an admin of the WhatsApp
group, or of its [community](community-bot.md#whatsapp-communities) when it is
in one.

When a task is marked done in another chat, such as a direct message, the bot
says so in the channel where it was given.

## Tasks from other programs

A program such as a ticket system or a script can give tasks over HTTP.

1. Set `BOTKIT_HTTP_ADDR` to the address to listen on, such as `127.0.0.1:8080`,
   and `BOTKIT_HTTP_TOKEN` to a token made with `openssl rand -hex 32`. Restart
   the bot.
2. Write `!webhook` in the channel that should get the tasks. The bot answers
   with the channel's address.
3. Send the task:

```bash
curl http://127.0.0.1:8080/tasks \
  -H "Authorization: Bearer $BOTKIT_HTTP_TOKEN" \
  -d '{"channel": "80351110224678912@discord", "to": "53908232506183680", "text": "Review the invoice"}'
```

```json
{ "id": 12, "done": false }
```

`to` is the member's ID on Discord, their ID with `@telegram` after it on
Telegram, or their phone number on WhatsApp, such as `+51999999999`.
`GET /tasks/12` answers with the same two fields, and `done` turns `true` once
somebody finishes the task. It knows only the tasks that programs sent.

| Status | Meaning                                                                        |
| ------ | ------------------------------------------------------------------------------ |
| 201    | The bot announced the task in the channel.                                     |
| 200    | The state of a task.                                                           |
| 401    | The token is missing or wrong.                                                 |
| 404    | No program sent a task with that number.                                       |
| 422    | The request cannot work as it is. `error` says why, such as an unknown member. |
| 502    | The bot failed, and its log says why. It kept no task, so send it again.       |

The token gives tasks in every channel where a manager wrote `!webhook`. The
connection is not encrypted. Keep the address on the machine, or put a proxy
that adds TLS in front of it.

## What the bot stores

The tasks with their text, who gave them, and who has them live in the SQLite
file, next to the channels open to programs, the scheduled posts, and the linked
accounts. A finished task stays.
