# The assistant bot

The assistant answers questions in a group chat, with Claude. Tag it, and it
replies. It runs on Discord unless `BOTKIT_PLATFORMS` says otherwise, and also
on [Telegram](telegram.md) and WhatsApp.

Put a Claude API key in `ASSISTANT_API_KEY`, and talk to it without an account
on any service:

```bash
mise exec -- bin/botkit-assistant --repl
```

To run it on Discord, [create its Discord user](discord.md), then start it with
`mise exec -- bin/botkit-assistant run`.

- Reply to an answer to go on with it. A thread is kept for 30 days.
- Tag it in a reply to ask about that message, or about the picture in it.
- It searches the web when it needs to, and names its sources.
- Ask it to remember or forget something. Each chat has its own memories, and
  anyone in the chat can change them.

| Command     | Does                                                                                                 |
| ----------- | ---------------------------------------------------------------------------------------------------- |
| `!memories` | Lists what it remembers in the chat.                                                                 |
| `!reset`    | Ends the conversations of the chat and keeps its memories. In a group, only for those who manage it. |
| `!spent`    | Shows how much of the spending limits is used.                                                       |

## Settings

These add to the settings
[shared by the bots](configuration.md#shared-by-the-bots).

| Variable                              | Default           | What it sets                                         |
| ------------------------------------- | ----------------- | ---------------------------------------------------- |
| `ASSISTANT_API_KEY`                   |                   | The Claude API key. Required.                        |
| `ASSISTANT_MODEL`                     | `claude-opus-5-6` | The model: `claude-opus-5-6` or `claude-sonnet-5-6`. |
| `ASSISTANT_TIMEOUT`                   | `3m`              | How long one answer may take.                        |
| `ASSISTANT_PERSON_CENTS_PER_DAY`      | `50`              | What one person may spend in 24 hours, in US cents.  |
| `ASSISTANT_COMMUNITY_CENTS_PER_MONTH` | `1000`            | What one community may spend in 30 days.             |

## Spending limits

The bot checks both limits before it asks the model. It then counts the tokens
and the web searches of the answer at the prices in
[`spending.go`](../cmd/assistant/spending.go). The answer that reaches a limit
is still given, so a person can pass it by the cost of one answer. All direct
chats together count as one community.

Set a monthly limit on the API key too. The bot counts what the API reports, and
only the key's own limit holds if a price changes.

## What it stores

For 30 days, the database holds each question, its picture, and its answer. It
also holds what each question cost, with the address of the person who asked.

It holds the memories of a chat until someone asks the bot to forget them. A
chat has up to 50, of up to 300 characters each. The model reads all of them
with each question, together with the name of the person who asks.
