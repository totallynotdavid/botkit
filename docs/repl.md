# Offline REPL

The REPL runs a bot in the terminal. It builds the real app over SQLite and an
in-memory transport, so it never connects to a service and needs no pairing or
token. Rate limiting, command routing, rendering, and stored state all apply.

```bash
mise exec -- bin/botkit-community --repl
mise exec -- bin/botkit-flow --repl
mise exec -- bin/botkit-latex --repl
```

`--repl` must be the first argument. Type a message at `you>`. The bot answers
at `bot>`. An image reply shows as `[image image/png, N bytes]`, a reaction as
`reaction ✅`, and a message the bot ignores as `(no reply)`. Type `:quit` or
`:exit`, or close stdin, to leave. Log lines go to stderr at `BOTKIT_LOG_LEVEL`,
so they can appear between the prompts.

The REPL reads the same environment as `run`, including `BOTKIT_STORE_PATH`, and
writes the bot's tables to that database. Point `BOTKIT_STORE_PATH` at a scratch
file to keep a session apart from a real one.

The flow bot starts Luma, the built-in flow. A path through it: `misteryo`,
`sí`, `recordatorios`, `sí`. The reaction ✅ follows the first `sí` and not the
reminder consent. That `sí` stores nothing: the choice was stored at `misteryo`,
and the route only carries the reaction. `qué elegí` shows the stored memory.

The REPL runs no scheduled work: no reminders from the flow bot and no posts
from the community bot.

## A made-up server

The community bot starts in `#general` of a server that exists only in memory.
Its members are `owner`, `ana`, and `luis`, its channels `general`,
`announcements`, and `mod-log`, and its roles `gamers` and `staff`. The header
lists them. Name them in a command with or without `@` and `#`:

```text
you> !roles add @gamers
bot> reaction ✅
```

Type `:join NAME` to make someone join, which triggers the greeting and the
automatic role. A message the bot sends to another channel shows that channel
first, as `bot> #mod-log owner warned luis: Spam`.

Type `:dm NAME TEXT` to write to the bot in private as someone. Two names stand
for two accounts, which is enough to try
[linking](community-bot.md#linked-accounts). The answer shows whose direct chat
it went to:

```text
you> :dm ana !link
bot> @ana Write me `!link SPTJ44FC` from your other account in the next 10 minutes. …
```

You are `ana`, a plain member. With `--owner` you are `owner`, who owns the
server and can use every command. The server is new each time, but the greeting,
the warnings, and the other settings stay in the database.

## Rank

In the flow and the latex bot, the REPL user is `51900000001@s.whatsapp.net`, or
`100000000000000001@discord` when `BOTKIT_PLATFORMS` names Discord first. The
REPL registers it with the first rank the bot defines besides `owner`: `user`
for the latex bot. The flow bot defines no such rank and checks no rank. Add
`--owner` to run as an owner:

```bash
mise exec -- bin/botkit-latex --repl --owner
```

## What the REPL cannot check

The REPL replaces `internal/whatsapp` and `internal/discord`. It does not
exercise pairing, the socket, reconnection, event translation, media upload and
download, or Discord's permissions and role order. Those need a real account.
