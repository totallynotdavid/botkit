# Configuration

The bots read their settings from environment variables. An empty value uses the
default.

Copy [`.env.example`](../.env.example) to `.env` for local use. The
`mise run dev:*` tasks and `mise exec -- bin/botkit-flow run` load `.env`. A
binary run directly does not read it; export the variables or point a service
manager's `EnvironmentFile=` at the file.

The process reads and validates every setting before it opens SQLite or the
connection. A malformed value names its key, and the process exits with
status 1.

| Type     | Syntax                                                                                                                                                                                                                                                                                                           |
| -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Duration | Go syntax, such as `10s` or `5m`.                                                                                                                                                                                                                                                                                |
| Users    | Comma-separated addresses, from any platform of the bot. On WhatsApp, a JID such as `51999999999@s.whatsapp.net`, without a device part. On Discord, a user ID such as `80351110224678912`, with or without `@discord` after it. On Telegram, a user ID with `@telegram` after it, such as `123456789@telegram`. |
| Bytes    | A plain base-10 integer.                                                                                                                                                                                                                                                                                         |
| Boolean  | `1`, `t`, `true`, `0`, `f`, or `false`, in any case.                                                                                                                                                                                                                                                             |
| Level    | `debug`, `info`, `warn`, or `error`, in any case.                                                                                                                                                                                                                                                                |

## Shared by the bots

| Variable                     | Default                                         | Meaning                                                                                                                         |
| ---------------------------- | ----------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `BOTKIT_PLATFORMS`           | community and team `discord`, others `whatsapp` | Comma-separated platforms the bot runs on at once, such as `whatsapp,discord`.                                                  |
| `DISCORD_TOKEN`              | none                                            | Token of the bot's Discord application ([Discord](discord.md)). A bot does not start on Discord without it.                     |
| `TELEGRAM_TOKEN`             | none                                            | Token of the bot on Telegram ([Telegram](telegram.md)). A bot does not start on Telegram without it.                            |
| `BOTKIT_STORE_PATH`          | `botkit.db`                                     | SQLite file holding the bot's session and state.                                                                                |
| `BOTKIT_LOG_LEVEL`           | `info`                                          | Level of the logs on stderr.                                                                                                    |
| `BOTKIT_OWNERS`              | none                                            | The people who run the bot ([below](#owners)).                                                                                  |
| `BOTKIT_RATE_LIMIT_REQUESTS` | latex `5`, others `20`                          | Messages each user may send per period, at least 1. The yunta bot has [its own limits](yunta.md#limits) instead of these three. |
| `BOTKIT_RATE_LIMIT_PERIOD`   | `1m`                                            | How long a message counts against the limit, at least 1ms.                                                                      |
| `BOTKIT_RATE_LIMIT_COOLDOWN` | latex `5m`, others `1m`                         | Least time between two notices to a user who stays over the limit.                                                              |
| `BOTKIT_MAX_IN_FLIGHT`       | `10`                                            | Messages handled at once, at least 1. Beyond it the bot reacts ⚠️ and sends a busy notice.                                      |
| `BOTKIT_OWN_MESSAGES`        | `false`                                         | Answer messages sent from the bot's own account.                                                                                |
| `BOTKIT_ALLOW_ONLY`          | none                                            | Users the bot answers. Everyone else is ignored. Empty answers everyone.                                                        |
| `BOTKIT_CHATS`               | none                                            | Places the bot works in ([below](#limit-the-bot-to-some-chats)). Empty means everywhere.                                        |
| `BOTKIT_WHATSAPP_CHANNELS`   | none                                            | WhatsApp channels the bot may post to ([below](#post-to-whatsapp-channels)). Those it made need no entry.                       |
| `BOTKIT_PREFIX`              | `!`                                             | Text that starts a command of the latex, community and team bots, and of any bot [you write](writing-a-bot.md).                 |
| `BOTKIT_TRANSCRIBE_URL`      | none                                            | Server that turns speech into text ([below](#transcription)). Empty turns it off.                                               |
| `BOTKIT_TRANSCRIBE_KEY`      | none                                            | API key of that server. A local one needs none.                                                                                 |
| `BOTKIT_TRANSCRIBE_MODEL`    | `whisper-1`                                     | Model that server runs. whisper.cpp ignores it.                                                                                 |
| `BOTKIT_TTS_URL`             | none                                            | Server that turns text into speech ([below](#text-to-speech)). Empty turns it off.                                              |
| `BOTKIT_TTS_KEY`             | none                                            | API key of that speech synthesis server. A local one needs none.                                                                |
| `BOTKIT_TTS_MODEL`           | `tts-1`                                         | Model that speech synthesis server runs.                                                                                        |
| `BOTKIT_TTS_VOICE`           | `alloy`                                         | Voice name that speech synthesis server uses.                                                                                   |
| `BOTKIT_TTS_LANGUAGES`       | none                                            | Languages to tell that server about, such as `es,en=en_us` ([below](#text-to-speech)).                                          |

A user over the rate limit gets a ⚠️ reaction, and a text notice at most once
per cooldown.

### Owners

`BOTKIT_OWNERS` names the people who run the bot. An owner on two platforms has
two addresses, such as `51999999999@s.whatsapp.net,80351110224678912@discord`.
In the community bot, only they can ask for a
[new WhatsApp community or channel](community-bot.md#new-groups-channels-and-communities).

### Limit the bot to some chats

`BOTKIT_CHATS` is a comma-separated list. The bot ignores messages everywhere
else and sends nothing there in reply. Set it before you pair an account that
has chats of its own. Each entry is one of these:

- A WhatsApp group, such as `120363000000000000@g.us`.
- A WhatsApp community, which covers all its groups.
- A Discord server, which covers all its channels, or one channel.
- A Telegram group, which covers all its topics, or one topic.
- A user, for the direct chat with that person.

The bot greets new members only in a community on the list: a server, a WhatsApp
community, a group that is in none, or a Telegram group. A listed channel does
not cover the members who join its server, and neither does one group of a
community. A community that the bot makes is ignored until you list it.

To find the address of a chat, send a message there while the bot runs with
`BOTKIT_LOG_LEVEL=debug`. The `message_dropped` line has it as `chat`, and its
server or WhatsApp community as `community`.

With `BOTKIT_OWN_MESSAGES`, a message typed on the bot's own account is answered
only in a listed group or in the direct chat with a listed user.

### Post to WhatsApp channels

`BOTKIT_WHATSAPP_CHANNELS` is a comma-separated list of channel invite links,
such as `https://whatsapp.com/channel/0029Va...`. The bot's WhatsApp account
must be an owner or an admin of each channel.

Anyone who may schedule posts or announce in a community the bot serves can then
write to such a channel, with `!post` or
[`!connect`](community-bot.md#connected-channels). A channel belongs to no
community, so list only those that all these people may write to. After you
remove a link and restart the bot, nothing more is sent to that channel.

A channel that the bot made itself needs no entry for the users in
`BOTKIT_OWNERS`. List it to open it to the admins of every community.

The bot only posts in a channel. It reads no commands there and greets nobody.

### Transcription

`!transcribe`, `!listen` and an assistant that understands voice messages need a
server that speaks the OpenAI transcription API. Without one, the bots do not
offer them. `BOTKIT_TRANSCRIBE_URL` is the part of the address before
`/audio/transcriptions`.

[whisper.cpp](https://github.com/ggml-org/whisper.cpp) runs on your own machine,
so the audio stays there. It needs `ffmpeg` to read the recordings:

```bash
whisper-server -m ggml-base.bin --port 8178 -l auto --convert \
  --inference-path /v1/audio/transcriptions
```

Then set `BOTKIT_TRANSCRIBE_URL=http://127.0.0.1:8178/v1`. Without `-l auto`,
whisper.cpp takes every recording for English.

Build whisper.cpp on the machine that runs it. A packaged build may skip the
fast instructions of your processor and fall behind a call.

A hosted server works too, such as `https://api.openai.com/v1` with a key. It
then receives every recording and every call that somebody asks the bot to write
down.

### Text to speech

`!say` needs a server that speaks the OpenAI audio speech API (`/audio/speech`).
Without `BOTKIT_TTS_URL`, bots do not offer `!say`. `ffmpeg` converts the
synthesized audio, which it asks for as WAV, into a mono 48 kHz Ogg/Opus voice
message.

A server that speaks several languages may have to be told which one a text is
in. List the ones your voice speaks in `BOTKIT_TTS_LANGUAGES`, such as
`es,en=en_us`: short codes, each with the name your server gives it after an
equals sign when that is another one. The bot then sends a `language` with each
text. An AI names the language of what it says, and `!say` uses the first of the
list. Leave the setting empty for a server that has no such field, like
OpenAI's.

## Website

The assistant and the community bot have a website, and so does each bot of
yours [with `Site: true`](writing-a-bot.md#the-website). Its operator signs in
with one password, sees whether the bot is connected, turns features off and on,
and sees and changes what they keep. A feature that lacks a setting is listed
with the name of it.

| Variable               | Default | Meaning                                                                            |
| ---------------------- | ------- | ---------------------------------------------------------------------------------- |
| `BOTKIT_HTTP_ADDR`     | none    | Address to open it at, such as `127.0.0.1:8080`. Empty opens none.                 |
| `BOTKIT_SITE_PASSWORD` | none    | The password, at least 16 characters. The bot does not start with only an address. |
| `BOTKIT_HTTP_URL`      | none    | Where the web reaches that address, such as `https://bot.example.org`.             |

The connection is not encrypted, so keep the address on `127.0.0.1`. To reach it
from elsewhere, put a proxy or a tunnel that adds TLS in front, and set
`BOTKIT_HTTP_URL` to its address. Only a bot that other services answer to needs
that setting.

A new password signs everybody out. It also protects the keys that you type on
the website, so after a change you type those again.

While the website is on, the bot keeps the names of the people who write to it,
to show them there.

## Community bot

It has no settings of its own here. They are set from the chat, per server or
group ([the community bot](community-bot.md)).

## Team bot

| Variable            | Default | Meaning                                                                                         |
| ------------------- | ------- | ----------------------------------------------------------------------------------------------- |
| `BOTKIT_HTTP_ADDR`  | none    | Address where the bot answers other programs, such as `127.0.0.1:8080`. Empty answers none.     |
| `BOTKIT_HTTP_TOKEN` | none    | Token those programs send, at least 16 characters. The bot does not start with only an address. |

What programs can ask for is in [the team bot](team-bot.md).

## Latex bot

| Variable                      | Default               | Meaning                                              |
| ----------------------------- | --------------------- | ---------------------------------------------------- |
| `LATEX_TYPST_BIN`             | `typst`               | The `typst` executable: a path, or a name on `PATH`. |
| `LATEX_MAX_LENGTH`            | `1000`                | Most characters of LaTeX in one message, at least 1. |
| `LATEX_MAX_IMAGE_BYTES`       | `5242880` (5 MiB)     | Largest PNG the bot sends.                           |
| `LATEX_TIMEOUT`               | `10s`                 | Longest a render may run, at least 1ms.              |
| `LATEX_DATA_LIMIT_BYTES`      | `268435456` (256 MiB) | Data memory the `typst` process may use.             |
| `LATEX_FILE_SIZE_LIMIT_BYTES` | `16777216` (16 MiB)   | Largest file the `typst` process may write.          |

Each image side is also capped at 4096 pixels. The cap is fixed.

The bot exits at start when `LATEX_TYPST_BIN` names no executable. Under a
service manager, set it to the path of the binary itself: a version manager's
shim on `PATH` fails when the service runs with another `HOME`.

## Flow bot

| Variable            | Default    | Meaning                                                             |
| ------------------- | ---------- | ------------------------------------------------------------------- |
| `FLOW_FILE`         | none       | Path of the flow JSON file. Empty runs Luma's built-in flow.        |
| `FLOW_VOUCHER_DIR`  | `vouchers` | Directory for payment vouchers. Created when the first one arrives. |
| `FLOW_TYPING_DELAY` | `0s`       | How long the bot waits before each reply. `0s` replies at once.     |

The bot reads the flow file once, at startup. A file that cannot be read or is
not a valid flow stops the bot instead of falling back to the built-in flow.
