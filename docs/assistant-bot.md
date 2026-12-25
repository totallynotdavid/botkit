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

- Tag it again within five minutes to go on with the last answer in the chat.
  Reply to an answer to go on with that one, for up to 30 days.
- Tag it in a reply to ask about that message, or about the picture in it.
- Send it a voice message in a direct chat or as a reply to its answer. Tag it
  in a reply to a voice message to ask about that one. This needs a
  [transcription server](configuration.md#transcription).
- It [searches the web](#web-search) when it needs to, and names its sources.
- Link a page and ask about it. That costs far less than a search. It reads up
  to three links of your message and of the one you reply to, without
  JavaScript.
- Link a page and ask for a [screenshot](#screenshots), as a computer or a phone
  shows it. `!screenshot LINK` does it without the AI.
- Ask it to remember or forget something. Each chat has its own memories, and
  anyone in the chat can change them.
- Ask it for a YouTube video, or what is said in one. It can also
  [send the file](#youtube).
- Ask about a GitHub repository or its issues. It can [open issues](#github) in
  the repositories that you name.
- Ask it about your [Notion pages and Google Sheets](notion-and-sheets.md), and
  to change them.
- Ask it for a reminder, once, every day or every week. It mentions you when the
  time comes. It asks which city you are in when it needs the timezone and does
  not know it yet.
- Tell it what to put on the list of the chat, and what is done.
- Ask it for a poll, and people vote on it in the chat.
- Send it an image, a GIF or a short video and ask for a sticker, or ask it to
  draw one. Ask it to keep a sticker under a name, and anyone in the chat can
  ask for it later.
- Ask for a sticker with sound: that of the video, that of a voice message you
  reply to, or words it speaks. Only recent versions of WhatsApp play it.
- Ask it to compare things, and it sends the table as a [picture](#tables).
- Ask for a table or a text as a file, such as a CSV.
- Ask it to say something aloud, and it sends a voice message. That needs a
  [speech server](configuration.md#text-to-speech).
- It can react to a message with an emoji.
- Ask it to remove a member, if you may do that yourself. It asks you to
  confirm. The [guardrails of `!kick`](community-bot.md#moderation-guardrails)
  hold here too.
- Choose how it sounds in the chat: `!tone informal, with dry humour`, or ask it
  to talk that way from now on. In a group, only those who manage it can.
- `!digest daily` makes it post what the chat decided, asked and shared.
- `!joining on` lets it [join in](#joining-in) now and then without a tag.

| Command      | Does                                                                                             |
| ------------ | ------------------------------------------------------------------------------------------------ |
| `!memories`  | Lists what it remembers in the chat.                                                             |
| `!reminders` | Lists the reminders of the chat, the next one first.                                             |
| `!list`      | Shows the list of the chat.                                                                      |
| `!help`      | Lists the other commands, such as those of moderation and stickers.                              |
| `!poll`      | Starts a poll without the AI.                                                                    |
| `!tone`      | Shows how it sounds in the chat, or changes it. `!tone off` ends it.                             |
| `!digest`    | `daily`, `weekly` or `off`. Only those who manage the chat can change it.                        |
| `!joining`   | `on` or `off`. Only those who manage the chat can change it.                                     |
| `!reset`     | Ends the conversations of the chat and keeps the rest. In a group, only for those who manage it. |
| `!spent`     | Shows how much of the spending limits is used.                                                   |

## Website

The bot has a [website](configuration.md#website) where you turn its features
off and on. The page of each feature shows what it keeps, in every chat:

| Page        | Shows                                                     | Changes                                     |
| ----------- | --------------------------------------------------------- | ------------------------------------------- |
| `assistant` | What the answers cost, by day, by community and by person |                                             |
| `memory`    | What people asked it to remember                          | Adds a memory, or forgets one               |
| `reminders` | The reminders, the next one first                         | Deletes a reminder                          |
| `list`      | The items of each list                                    | Adds, marks and removes items               |
| `tone`      | How it sounds in the chats that chose it                  | Chooses, changes or ends the tone of a chat |
| `digests`   | The chats with a digest                                   | Stops a digest and deletes its messages     |
| `joining`   | The chats where it joins in                               | Changes how often, and stops it             |
| `stickers`  | The stickers that each community keeps                    | Removes a sticker                           |
| `notion`    | The chats connected to a Notion workspace                 | Connects and disconnects chats              |
| `sheets`    | The sheets connected to each chat                         | Connects and disconnects sheets             |

Whoever has the password also sees the memories and reminders of direct chats,
so tell the people who use the bot. A digest and joining in start only in their
chat, where the bot says that it reads the messages.

## Settings

These add to the settings
[shared by the bots](configuration.md#shared-by-the-bots).

| Variable                              | Default            | What it sets                                                             |
| ------------------------------------- | ------------------ | ------------------------------------------------------------------------ |
| `ASSISTANT_API_KEY`                   |                    | The Claude API key. Required.                                            |
| `ASSISTANT_MODEL`                     | `claude-haiku-5-5` | The model: `claude-haiku-5-5`, `claude-sonnet-5-6` or `claude-opus-5-6`. |
| `ASSISTANT_TIMEOUT`                   | `3m`               | How long one answer may take.                                            |
| `ASSISTANT_PERSON_CENTS_PER_DAY`      | `10`               | What one person may spend in 24 hours, in US cents.                      |
| `ASSISTANT_COMMUNITY_CENTS_PER_MONTH` | `300`              | What one community may spend in 30 days.                                 |

## What an answer costs

With Claude Haiku, a short answer costs about $0.0003. One that uses the web
search of Claude costs about $0.012, and $0.01 of that is the search. The
default limits then give a person about 8 of those searches or 300 short answers
a day. Sonnet and Opus cost 20 and 40 times as much for each token, so raise the
limits with them.

The instructions and the tools come first in each request and are the same for
every chat, so the API reads them from its cache at a tenth of the price or
less. A thread that goes on within five minutes is read from the cache too. The
log line `asked the model` shows the tokens, the cached part, and the cost of
each answer.

## Web search

The bot has its own search, which takes no fee. It asks Wikipedia and an archive
of the news feeds that you name, and reads the two best pages. The AI goes to
the web search of Claude when that has too little, such as for shops or the
price of a product.

| Variable         | What it sets                                                                                |
| ---------------- | ------------------------------------------------------------------------------------------- |
| `SEARCH_FEEDS`   | The RSS or Atom feeds to keep, separated by commas. Without it, only Wikipedia is searched. |
| `SERPER_API_KEY` | A key of [Serper](https://serper.dev), which searches Google when the rest has too little.  |

The bot reads the feeds every 20 minutes, the first time 20 minutes after it
starts, and keeps their articles for 60 days. Name feeds whose terms allow this:
those of Google News and Bing do not.

Serper takes a fee for each search, which the
[spending limits](#spending-limits) do not count.

## YouTube

This needs `yt-dlp` on the `PATH` of the bot, and `ffmpeg` to send a video.
Without `yt-dlp` the bot has none of it. Update `yt-dlp` when YouTube starts to
refuse it.

Finding videos costs no search fee. The bot reads what is said from the
subtitles, up to 12,000 characters. It sends videos of up to 5 minutes and audio
of up to 20, in files of up to 10 MB, and up to 6 an hour to each person.

The terms of YouTube forbid downloads unless YouTube or the owner of the video
allows them. Leave `youtube.New` out of the bot if that matters where you run
it.

## Tables

This needs `typst` and `prlimit` on the `PATH` of the bot, and it draws with the
fonts of the machine: Noto Sans, or DejaVu Sans, and Noto Color Emoji. Without
the programs the bot sends no tables. A table has up to 6 columns and 20 rows.

## Screenshots

This needs Chrome or Chromium on the `PATH` of the bot. Without it the bot takes
no screenshots. It opens the page in a new browser without logins, so a page
that needs one shows its sign-in. Neither the page nor anything in it can reach
a private address, such as another machine of your network.

A picture shows up to 4,000 pixels of the height of a page. One is taken at a
time, and up to 10 an hour for each person.

## GitHub

The bot reads any public repository without a setting. GitHub then allows 60
requests an hour from one address.

| Variable         | What it sets                                                          |
| ---------------- | --------------------------------------------------------------------- |
| `GITHUB_REPOS`   | The repositories where it may open issues: `owner/one, owner/two`.    |
| `GITHUB_TOKEN`   | A fine-grained token that can write the issues of those, and no more. |
| `GITHUB_APP_ID`  | The number of a [GitHub App](#a-github-app), instead of the token.    |
| `GITHUB_APP_KEY` | The path of its private key.                                          |

The token or the App is used for the repositories in `GITHUB_REPOS` only. Anyone
who can write to the bot can read those, so leave private ones out unless the
chat may see them. The bot shows the issue and asks for a `yes` before it opens
one, and opens up to 5 an hour for each person.

### A GitHub App

As a GitHub App, the bot writes under a name of its own, such as `my-bot[bot]`,
and needs no account of a person. One App can serve several bots and workflows.

1. Create the App under "Developer settings" of your account or organization,
   without a webhook. It needs the repository permission "Issues: read and
   write". The [Azumi bot](azumi.md#github) needs more for what it can do.
2. Make a private key on its page. Keep the file where only the bot can read it.
3. Install the App on one account, on the repositories that it may use.
4. Set `GITHUB_APP_ID` and `GITHUB_APP_KEY`.

A GitHub Actions workflow signs in as the same App with
`actions/create-github-app-token`, from the number and the key as secrets.

## Reminders

The bot looks for due reminders every minute, and sending one asks no model. A
reminder that could not be sent, or that came due while the bot was down, still
goes out for 12 hours. It then says when it was due. After that it is dropped,
and one that repeats waits for its next time. A crash while one is being sent
loses it rather than sending it twice.

A reminder that repeats keeps its hour when the clocks change. It also keeps the
timezone that the chat had when it was made.

## Digests

A digest is a summary of one chat, for those who did not read it. It comes after
07:00 in the timezone of the chat, every day or every Monday. It mentions
nobody.

The bot keeps the messages of a chat only while the chat has a digest, and
deletes them once they are in one. Fewer than 10 wait for the next digest, for
up to 14 days. When the chat was only small talk, the bot posts nothing.

Digests go to the API in one batch for all chats. That costs half as much as an
answer, and most batches are done within an hour. The API may take up to a day.
With Claude Haiku, the longest digest costs about $0.005. It counts against the
limit of the community and of no person. The bot deletes the batch at the API
once it has read it.

When the API takes no batch, the bot tries again each hour. Any other digest
that fails is not posted late: its messages go in the next one.

## Joining in

After `!joining on`, the bot reads along in a group and now and then says
something that nobody asked for. Most of the time it stays silent. It looks at a
chat when all of these hold, and the website changes each number for one chat:

- 90 minutes have passed since it last looked.
- There are 8 new messages, and the last one is at most 25 minutes old.
- It is not between 23:00 and 08:00 in the timezone of the chat.
- It joined in fewer than 4 times that day.

The website also takes a text about the chat, such as what its members like.

Nobody asked for what it says, so it gets only the tools that look something up
or post to the chat, and never the paid web search. It mentions nobody. A reply
to what it said continues the conversation. Each look costs about as much as a
short answer. It counts against the limit of the community and of no person.

The bot holds up to 100 messages of the last two hours, and only in memory. It
lets go of them when it has looked.

## Spending limits

The bot checks both limits before it asks the model. It then counts the tokens
and the web searches of the answer at the prices in
[`price.go`](../ai/price.go). The answer that reaches a limit is still given, so
a person can pass it by the cost of one answer. All direct chats together count
as one community.

One web search of Claude costs as much as about 30 answers without one. Once
half of either limit is used, the bot has only [its own search](#web-search), so
a busy chat runs out of paid searches long before it runs out of answers. It
says when an answer may be out of date. With the default limits, the second half
still pays for about 170 answers to one person, or 5,000 in one community.

Set a monthly limit on the API key too. The bot counts what the API reports, and
only the key's own limit holds if a price changes.

## What it stores

For 30 days, the database holds each question, the name of who asked, its
picture, its answer, and the start of what each tool did for it. Of a voice
message it holds the words, and not the sound. It also holds what each question
cost, with the address of the person who asked.

It holds the rest until someone asks the bot to delete it, or until a reminder
is sent. Each chat has its timezone, a tone of up to 300 characters, and up to:

- 50 memories of 300 characters
- 25 reminders of 300 characters, with the name and the address of who asked
- 50 items of 200 characters on its list

It also holds up to 50 stickers of up to 500 KB, with the address of who kept
each. The channels of a Discord server share them.

In a chat with a digest, it also holds the messages that are not in one yet,
with the name and the address of who wrote them. Each is cut at 1,000
characters.

When it joins in, it holds the messages that it read together with what it said,
for the same 30 days.

The model reads the memories, reminders, list and tone with each question,
together with the name of the person who asks.
