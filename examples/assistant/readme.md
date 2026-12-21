# assistant

A bot that answers whoever tags it, with Claude. A reply to one of its answers
continues the thread.

It is a Go module of its own, so it only uses the packages of botkit that your
bot can use too. To start from it, copy this directory and remove the `replace`
line from `go.mod`.

```bash
export ASSISTANT_API_KEY=...    # from platform.claude.com
go run . --repl                 # try it, without a chat account
go test ./...                   # needs no key
go run . run                    # run it on Discord; needs DISCORD_TOKEN
```

| Setting             | Default                     | What it sets                       |
| ------------------- | --------------------------- | ---------------------------------- |
| `ASSISTANT_API_KEY` | required                    | The key of the Claude API.         |
| `ASSISTANT_MODEL`   | `claude-opus-5-6`           | The model that answers.            |
| `ASSISTANT_TIMEOUT` | `2m`                        | The longest wait for an answer.    |
| `ASSISTANT_API_URL` | `https://api.anthropic.com` | Where the API is, such as a proxy. |

The bot sends the API the message that tags it, the message that one replies to,
and the earlier questions and answers of the thread. It keeps the threads in its
database for 30 days.
