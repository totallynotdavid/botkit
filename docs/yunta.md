# The yunta bot

[`cmd/yunta`](../cmd/yunta/main.go) is a bot that a group talks to by tagging
it. It answers with Claude. It has no commands: people ask in their own words,
and its operator runs it from [its website](#the-website).

It is a product of its own, not a list of [ready modules](../features). Its code
is in [`internal/yunta`](../internal/yunta).

## Start it

It runs on WhatsApp unless `BOTKIT_PLATFORMS` says otherwise. It needs an
[API key for Claude](https://platform.claude.com/settings/keys):

```bash
YUNTA_API_KEY=... mise exec -- bin/botkit-yunta run
```

| Variable             | Default                     | Meaning                                                       |
| -------------------- | --------------------------- | ------------------------------------------------------------- |
| `YUNTA_API_KEY`      | none                        | Key of the Claude API. The bot does not start without it.     |
| `YUNTA_API_URL`      | `https://api.anthropic.com` | Address of the API.                                           |
| `YUNTA_MODEL`        | `claude-haiku-5-5`          | Model that answers.                                           |
| `YUNTA_TIME_ZONE`    | `UTC`                       | Time zone of the group, such as `America/Lima`.               |
| `YUNTA_PER_MINUTE`   | `1`                         | Messages a minute that each person gets answered, at least 1. |
| `YUNTA_DIRECT_CHATS` | `false`                     | Answer in private chats too, without a tag.                   |
| `YUNTA_TIMEOUT`      | `3m`                        | Longest time for one answer, at least 1s.                     |

The settings [shared by the bots](configuration.md#shared-by-the-bots) apply
too, except `BOTKIT_RATE_LIMIT_*`: this bot has limits of its own.

## When it answers

- In a group, it answers a message that tags it or replies to it. It ignores the
  rest.
- It ignores private chats unless `YUNTA_DIRECT_CHATS` is `true`.
- On WhatsApp, the answer notifies the person who asked, and their message shows
  as read.

It sees the picture or sticker of the message, or else that of the message it
replies to. It does not hear recordings or watch videos. When it searched the
web, the links it used come after the answer.

When no answer comes, it says that it got tangled up.

## Limits

Each person gets `YUNTA_PER_MINUTE` messages a minute answered, across all
chats. Over that, the bot says once how long to wait, and then stays silent
until the wait is over. The operator can give one person another limit.

## The conversation

A chat has one conversation. The bot keeps its last 10 questions and answers,
with no end date. Anyone starts over by tagging the bot with `/reset`.

## The website

Set `BOTKIT_HTTP_ADDR` and `BOTKIT_SITE_PASSWORD`
([how](configuration.md#website)). The operator turns these off and on there:

| Feature           | While it is off                                      |
| ----------------- | ---------------------------------------------------- |
| `limits`          | Nobody has a limit.                                  |
| `quoted messages` | The bot does not see the message someone replies to. |
| `web search`      | The bot answers without searching the web.           |

The page of `limits` lists the people who wrote to the bot, with the limit and a
note for each.
