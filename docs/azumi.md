# The azumi bot

[`cmd/azumi`](../cmd/azumi/main.go) is a bot that a group talks to by tagging
it. It answers with Claude. It has no commands: people ask in their own words,
and its operator runs it from [its website](#the-website).

It is a product of its own, not a list of [ready modules](../features). Its code
is in [`internal/azumi`](../internal/azumi).

## Start it

It runs on WhatsApp unless `BOTKIT_PLATFORMS` says otherwise. It needs an
[API key for Claude](https://platform.claude.com/settings/keys):

```bash
AZUMI_API_KEY=... mise exec -- bin/botkit-azumi run
```

| Variable                      | Default                              | Meaning                                                                                                              |
| ----------------------------- | ------------------------------------ | -------------------------------------------------------------------------------------------------------------------- |
| `AZUMI_API_KEY`               | none                                 | Key of the Claude API. The bot does not start without it.                                                            |
| `AZUMI_API_URL`               | `https://api.anthropic.com`          | Address of the API.                                                                                                  |
| `AZUMI_MODEL`                 | `claude-haiku-5-5`                   | Model that answers.                                                                                                  |
| `AZUMI_TIME_ZONE`             | `UTC`                                | Time zone of the group, such as `America/Lima`.                                                                      |
| `AZUMI_PER_MINUTE`            | `1`                                  | Messages a minute that each person gets answered, at least 1.                                                        |
| `AZUMI_DIRECT_CHATS`          | `false`                              | Answer in private chats too, without a tag.                                                                          |
| `AZUMI_TIMEOUT`               | `3m`                                 | Longest time for one answer, at least 1s.                                                                            |
| `AZUMI_VOICES`                | `alloy,echo,fable,onyx,nova,shimmer` | Voices that people can ask for, by the names of the speech server.                                                   |
| `AZUMI_PER_MINUTE_SUPPORTERS` | `5`                                  | Messages a minute that a [supporter](#supporters-and-the-roadmap) gets answered. Never less than `AZUMI_PER_MINUTE`. |
| `AZUMI_CHIP_IN`               | none                                 | What the bot says to someone who wants to help, such as a link.                                                      |
| `AZUMI_STICKERS`              | none                                 | Folder with a [library of stickers](#the-library).                                                                   |
| `AZUMI_GITHUB_API_URL`        | `https://api.github.com`             | Address of the API of GitHub.                                                                                        |
| `GITHUB_APP_ID`               | none                                 | Number of the [GitHub App](assistant-bot.md#a-github-app) that the bot can act as.                                   |
| `GITHUB_APP_KEY`              | none                                 | Path of its private key. Set both or neither.                                                                        |
| `AZUMI_BOARD_URL`             | none                                 | Address of a [public vote](#the-leaderboard) that your project takes part in.                                        |
| `AZUMI_BOARD_PROJECT`         | none                                 | The `slug` of your project there. Set both or neither.                                                               |
| `AZUMI_BOARD_VOTE_URL`        | none                                 | Where people vote for it.                                                                                            |
| `AZUMI_BOARD_CUT_AFTER`       | none                                 | CSS selector of the last element that a picture of the board shows.                                                  |

The settings [shared by the bots](configuration.md#shared-by-the-bots) apply
too, except `BOTKIT_RATE_LIMIT_*`: this bot has limits of its own.

## When it answers

- In a group, it answers a message that tags it or replies to it. It ignores the
  rest, except where the operator lets it [join in](#joining-in).
- It ignores private chats unless `AZUMI_DIRECT_CHATS` is `true`.
- On WhatsApp, the answer notifies the person who asked, and their message shows
  as read.

It sees the picture or sticker of the message, or else that of the message it
replies to. It does not hear recordings or watch videos: of a YouTube video it
reads [the captions](#youtube). When it searched the web, the links it used come
after the answer.

When no answer comes, it says that it got tangled up.

## Limits

Each person gets `AZUMI_PER_MINUTE` messages a minute answered, across all
chats. Over that, the bot says once how long to wait, and then stays silent
until the wait is over. A supporter gets `AZUMI_PER_MINUTE_SUPPORTERS`. The
operator can give one person another limit, which comes before both.

## The conversation

A chat has one conversation. The bot keeps its last 10 questions and answers,
with no end date. Anyone starts over by tagging the bot with `/reset`.

## What it keeps and does

People ask for all of these in their own words:

- **Memory.** It remembers a fact for the chat, or for every chat when someone
  asks for that. Anyone can do either. A memory for every chat shows in all of
  them, so it is no place for a secret.
- **Tone.** It sounds the way a chat chose, such as "informal, with dry humour",
  until someone changes it. In a group, only those who manage it can.
- **Checklist.** A chat has one list. Anyone adds to it, completes and reopens
  items, and removes them.
- **Reminders.** A person has one in each chat, for a time or again and again,
  every 5 minutes or more. When it is due, the bot carries it out with all that
  it can do, and says the result in the chat. Only its owner cancels it.
- **Reactions.** It reacts to the message that asks, or to the one that message
  replies to.
- **Usage report.** It says how many tokens it used and about what they cost,
  today, in the last 7 days, and in all. It counts the characters it spoke and
  the stickers it drew, but not what those cost.
- **Stickers.** It sends one of [those it keeps](#stickers), or makes one.
- **Files.** It sends a picture, a video, a recording or a document
  [from the web](#files-and-voice-notes).
- **Voice notes.** It says something aloud.
- **Polls.** It asks the chat to vote, with 2 to 12 options.
- **Layouts.** It draws a table, a timetable or a card as a picture.
- **Screenshots.** It sends a picture of [a web page](#layouts-and-screenshots).
- **YouTube.** It finds a video, says what is in it, or sends it, its audio or a
  sticker of it ([how](#youtube)).
- **Notion.** It searches, reads and writes the pages that a chat shared with
  it. People connect their chat with a link that the bot makes
  ([how to set it up](notion-and-sheets.md#notion)).
- **Google Sheets.** It reads a public sheet from its link. It also reads, adds
  to and changes
  [those shared with its account](notion-and-sheets.md#google-sheets).
- **GitHub.** It looks up repositories and issues. It also opens issues,
  comments, commits files and publishes websites, as far as the operator
  [allows it](#github).
- **Supporters and the roadmap.** It says who helps to run it and what gets
  built next. Supporters [vote and suggest](#supporters-and-the-roadmap).
- **Leaderboard.** It says how your project stands in
  [a public vote](#the-leaderboard).

The operator can also have it send [summaries](#summaries) of a group,
[join in](#joining-in) without a tag, and tell a group when the standing in the
vote changes.

A reminder that comes due while the bot is stopped runs when it starts again.
One that runs once is tried up to 3 times, 10 minutes apart, unless the bot
already did something before it failed.

## Stickers

The bot keeps every sticker that people send in its groups, and in private chats
when `AZUMI_DIRECT_CHATS` is `true`. All chats share them. It says nothing when
it keeps one, so tell the group. Within about a minute the model looks at a new
sticker once, and gives it a name and a description. That is one paid call for
each new sticker.

It leaves out stickers of more than 2 MB and the vector animations of Telegram.
A sound of more than 1 MB stays out, and the sticker is kept without it.

The model chooses among the newest 60 and the [library](#the-library). People
ask for a new one in these ways:

- **From a message.** A picture, a GIF or a video, attached or replied to.
- **From the web.** The model searches for a file and opens its address. A page
  about one GIF, picture or sound works too: the bot takes the file that the
  page names for its preview. The file has at most 25 MB.
- **With a sound.** Up to 200 characters that it speaks, a recording from the
  web or from the chat, or the sound that a video has. Speaking needs
  [`BOTKIT_TTS_URL`](configuration.md). The silent sticker stays beside the new
  one.

All but keeping, sending and naming need `ffmpeg`.

### The library

Give a new bot stickers to start with: set `AZUMI_STICKERS` to a folder with
WebP files and this `stickers.json`.

```json
[
  {
    "picture": "stickers/red-alert.webp",
    "name": "Red alert",
    "about": "A dog looks sideways while an alarm flashes. Something went wrong."
  }
]
```

`about` says what the sticker shows and the feeling it stands for, which is what
the model picks it by. The model can always choose from all of them, and never
looks at the pictures. Each one makes every question about 40 tokens longer, and
most of those come from the cache of the API.

The bot reads the folder when it starts, and does not start when an entry is
wrong. It keeps a copy of each sticker. One that you take out of the folder
stays with the bot like those that people sent, until the operator deletes it.
Nobody renames or deletes a sticker of the library from a chat or the website.

## Files and voice notes

The bot fetches files of up to 25 MB. It converts a video so that every phone
plays it: it keeps the first 3 minutes, and makes the picture smaller until the
file has at most 16 MB. A platform that takes less, such as Discord with 10 MB,
gets a smaller one. Videos and recordings need `ffmpeg`.

A voice note has up to 4,000 characters. It needs `ffmpeg` and
[`BOTKIT_TTS_URL`](configuration.md#text-to-speech). People can ask for one of
`AZUMI_VOICES`, and for a manner of speaking. Name the voices of your server
there. The default model, `tts-1`, ignores the manner, and `gpt-4o-mini-tts`
follows it.

## Layouts and screenshots

Both need Google Chrome or Chromium on the `PATH`. The bot takes one picture at
a time, in a browser that has no logins and forgets everything after it.

The model writes the HTML of a layout. That page has no network, so all it shows
must be in the HTML. It is 720 pixels wide unless the model says otherwise, and
up to 4,000 high.

A screenshot shows the top of a page, or on request the page down to 4,000
pixels. It asks for the page in Spanish.

## YouTube

This needs `yt-dlp` on the `PATH` of the bot, and `ffmpeg` to send anything of a
video. Without `yt-dlp` the bot has none of it. Update `yt-dlp` when YouTube
starts to refuse it. The terms of YouTube forbid downloads, so switch `youtube`
off where that matters.

The bot knows what a video says from its captions. It reads up to 48,000 bytes
as they are. The model first makes notes of longer ones, one call for every
30,000 bytes, which the usage report names "reading long videos".

It sends a video of up to 10 minutes, and the audio of one of up to an hour,
both in at most 16 MB or what the platform takes. It also makes a sticker of a
moment. Each person gets 6 of these an hour, and a restart starts the hour anew.
While it works on one, the message that asks has an ⏳.

## Supporters and the roadmap

A supporter is someone who chipped in to run the bot. The operator adds them on
[the website](#the-website), with how they helped and what their vote weighs.
The bot tells anyone who asks their names, how they helped and the note. It
never tells the weight.

To vote, a supporter needs to be known in the chats. The operator writes their
phone number, or their id on the platform, under "Who they are". A supporter
backs up to 3 open items at a time. A vote is worth 1 to 5 points. When an item
is shipped or declined, its votes are free again. A suggestion waits until the
operator approves it.

## GitHub

The operator connects one account on the `github` page of
[the website](#the-website), by its token. Use an account made for the bot: it
reads all that the token sees, and tells it to any chat that asks. The database
keeps the token encrypted with the website password. After a change of that
password, connect the account again.

Or the bot acts as a [GitHub App](assistant-bot.md#a-github-app): set
`GITHUB_APP_ID` and `GITHUB_APP_KEY`, and connect without a token. An App often
sees every private repository of an organization. So the bot reads only public
repositories and those on the operator's list, whoever asks. Each kind of change
needs a permission of the App:

| Change                               | Permission, "Read and write" |
| ------------------------------------ | ---------------------------- |
| Open issues, comment                 | Issues                       |
| Comment on pull requests             | Pull requests                |
| Commit files                         | Contents                     |
| Publish websites                     | Pages                        |
| Create repositories, change who sees | Administration               |

A new account only reads. The operator allows each kind of change on that page:

- open issues
- comment on issues and pull requests
- create repositories, and choose who sees them
- commit files
- publish websites with GitHub Pages
- let repositories be public, without which each new one is private

These hold for every change:

- It goes to a repository on the operator's list. One that the bot creates joins
  the list by itself.
- It counts for the limit of the last 24 hours, which is 10 in all chats
  together. The operator sets it from 0 to 100. A change that fails does not
  count.
- It names who asked, and in which group, where everyone who sees the repository
  can read it.
- It is in the log of the page. The log keeps the change when its chat is
  deleted, without the chat and the name.

The bot asks nobody to confirm. Anyone in the chat can ask for what is allowed,
so choose the chats where it uses GitHub when that is too many people.

A commit has up to 300 files and 40 MB, and replaces whole files. It never
overwrites a commit that someone else made at the same moment.

The bot can also put its stickers on a web page. The page takes the newest 150,
of up to 20 MB together. It counts as two changes: a commit and a publication. A
sticker that the operator deletes leaves the page the next time, but its file
stays in the repository.

GitHub publishes websites from public repositories, and from private ones only
for accounts that pay. Such a website is public either way.

## Summaries

The operator picks a group, the chat that gets its summary, and the times. The
summary says what people decided, asked and shared since the last one, and up to
4 pictures that matter follow it. The first one covers the last day, as far as
the bot kept it.

The times are five fields: minute, hour, day, month and weekday, in
`AZUMI_TIME_ZONE`. Each is `*`, a number, a range, a list or a step. Sunday is 0
or 7.

| When           | Runs                               |
| -------------- | ---------------------------------- |
| `0 9 * * *`    | Every day at 9:00.                 |
| `30 18 * * 5`  | On Fridays at 18:30.               |
| `0 9,21 * * *` | Every day at 9:00 and 21:00.       |
| `0 */6 * * *`  | At 0:00, 6:00, 12:00 and 18:00.    |
| `0 8 1 * 1`    | On the 1st and on Mondays at 8:00. |

- For this the bot reads along. In a group with a summary that is on, it keeps
  every message and picture for 14 days, tagged or not, and its own answers. It
  says so when someone asks. It does the same where it [joins in](#joining-in),
  and keeps nothing of other groups.
- Everyone in the chat that gets the summary reads what the group wrote. The
  text and pictures go to the model too.
- When nobody wrote, the summary says so. When more than 600 messages came, it
  covers the last 600 and says so.
- When one fails, the page says why, and the next one covers its time too. One
  that was due while the bot was stopped still goes out within 10 minutes.

## Joining in

In the groups that the operator picks, the bot now and then says something that
nobody asked for. It looks at what people wrote, and says something or stays
silent. These are the settings of a group:

| Setting                   | Usual         | Bounds     |
| ------------------------- | ------------- | ---------- |
| Minutes between two looks | 90            | 15 to 1440 |
| New messages it takes     | 8             | 2 to 100   |
| Quiet hours               | 23:00 to 8:00 | Any        |
| Times a day at most       | 4             | 1 to 12    |

A note says what the group is about or how to behave in it. The hours are those
of `AZUMI_TIME_ZONE`.

- It joins only a conversation whose last message is at most 25 minutes old. It
  considers each message once, and sends up to 3 short ones at a time.
- With nobody asking, it changes nothing for anyone, and reads no Notion and no
  sheets. It can look things up and send stickers, files and polls.
- For this the bot reads along, and keeps messages as it does for
  [summaries](#summaries).
- When a look fails, the page says why, and the next one covers its messages.

## Removals

In the groups that the operator picks, the bot can remove people. It has to be
an admin of the group. These are the settings of a group:

| Setting                    | Usual | Bounds   |
| -------------------------- | ----- | -------- |
| When an admin asks         | On    |          |
| On its own judgement       | Off   |          |
| Warn first                 | On    |          |
| Hours that a warning lasts | 24    | 1 to 336 |
| Removals a day at most     | 2     | 1 to 5   |

A note says what is out of line in the group.

- An admin replies to a message of the person and asks the bot to remove them.
  Naming the person is not enough. When a member who is no admin asks, the bot
  refuses. It asks for no confirmation.
- On its own judgement, the bot removes only the person it is answering, when
  they are abusive towards it. The first time it warns them. A warning does not
  count as a removal.
- It never removes an admin. On WhatsApp it removes people from that one group,
  and not from the community around it.
- The page keeps what the bot did or refused, also after the operator deletes
  the settings of the group.

## The leaderboard

The bot follows one project in one public vote. `AZUMI_BOARD_URL` is the page of
the board. The bot reads the votes from `/api/leaderboard` below it, which sends
this:

```json
{
  "updatedAt": "2027-01-31T10:00:00Z",
  "live": true,
  "projects": [{ "slug": "moss", "name": "Moss", "votes": 12 }]
}
```

`updatedAt` and `live` are optional. A project whose count is old has
`"stale": true`. Without the two settings the feature does not run, and the
website lists it as not set up.

Anyone can ask how the project stands. The groups that the operator picks also
hear it without asking. These are the settings of a group:

| Setting                        | Usual            | Bounds             |
| ------------------------------ | ---------------- | ------------------ |
| When to look                   | Every 10 minutes | A cron schedule    |
| Quiet from, to                 | 23 to 8          | Hours              |
| Times a day at most            | 6                | 1 to 48            |
| Only when the standing changed | On               |                    |
| With a picture of the board    | On               |                    |
| Language                       | Spanish          | Spanish, English   |
| Tone                           | none             | 300 characters     |
| Until                          | none             | The last day of it |

- The message has the votes, the position, and what separates the project from
  those around it. The bot calculates all of that itself. The model writes only
  the last line, and gets no figure. When that line has a figure or a link, or
  the model fails, the bot sends a line of its own.
- The standing changed when the position, the votes or the distance to the next
  place did. What changes in the quiet hours is told at the first look after
  them.
- Without Chrome, or when the picture fails, the message goes without one.
- _Send now_ asks for no change and no quiet hours. It counts for the day.

## Addresses that the model chooses

The model chooses the addresses that the bot opens. They are on the open web
only, but a page that the model read could have it open an address that carries
words of the chat. Switch `files`, `screenshots`, `sticker making` and
`sticker sound` off where that matters.

## The website

Set `BOTKIT_HTTP_ADDR` and `BOTKIT_SITE_PASSWORD`
([how](configuration.md#website)). Its address opens a page that anyone can
read: what the bot is for, what it can do now, and the roadmap with its votes
while `roadmap` is on. The page names no supporter and no group, and has your
`AZUMI_CHIP_IN`. A change shows there within ten minutes.

The operator signs in at `/dashboard`, which has an overview: the accounts of
the bot and whether they are connected, how many memories, reminders, stickers
and open checklist items there are, and what the answers cost. A feature that
lacks a setting or a program is listed there with what it needs.

The operator turns these off and on:

| Feature              | While it is off                                         |
| -------------------- | ------------------------------------------------------- |
| `limits`             | Nobody has a limit.                                     |
| `quoted messages`    | The bot does not see the message someone replies to.    |
| `web search`         | The bot answers without searching the web.              |
| `memory`             | The bot neither uses nor changes what it remembers.     |
| `tone`               | The bot sounds as usual in every chat.                  |
| `checklist`          | The bot neither sees nor changes the lists.             |
| `reminders`          | Those that come due wait until it is on again.          |
| `reactions`          | The bot does not react when asked to.                   |
| `usage report`       | The bot does not say what it used. It still counts.     |
| `sticker collecting` | The bot keeps no more stickers that people send.        |
| `sticker sending`    | The bot does not send those it keeps.                   |
| `sticker making`     | The bot makes none of a file or a link.                 |
| `sticker sound`      | Every sticker is silent.                                |
| `sticker names`      | Nobody renames one by asking for it.                    |
| `files`              | The bot sends none from the web.                        |
| `voice notes`        | The bot does not speak.                                 |
| `polls`              | The bot asks nobody to vote.                            |
| `layouts`            | The bot draws no tables or cards.                       |
| `screenshots`        | The bot sends no pictures of web pages.                 |
| `youtube`            | The bot finds, reads and sends no videos of YouTube.    |
| `notion`             | The bot reaches no Notion, and connects no chat.        |
| `sheets`             | The bot neither reads nor changes a Google sheet.       |
| `github`             | The bot neither reads nor changes anything on GitHub.   |
| `supporters`         | The bot does not say who helps. They keep their limit.  |
| `roadmap`            | Nobody sees it, votes or suggests.                      |
| `summaries`          | The bot sends none, and keeps no messages for them.     |
| `joining in`         | The bot speaks only when someone asks it.               |
| `removals`           | The bot removes nobody.                                 |
| `leaderboard`        | The bot neither reads the vote nor tells a group of it. |

These have a page:

- `limits` lists the people who wrote to the bot, with the limit and a note for
  each.
- `memory` lists what it remembers. The operator forgets one memory, those of a
  chat, or all.
- `tone` lists the chats that chose how the bot sounds. The operator chooses,
  changes or ends the tone of a chat.
- `reminders` lists what is planned. The operator cancels any of them.
- `usage report` shows the cost of each day, and what each model was used for.
- `sticker collecting` shows every sticker. The operator renames and deletes
  them. A deleted one comes back when someone sends it again.
- `notion` shows the connected chats and who connected them. The operator
  disconnects any, and connects chats to the workspaces of `NOTION_TOKENS`.
- `sheets` gives a sheet a name in a chat, so that people can ask for it without
  its link.
- `github` connects the account, and says what the bot may do with it, in which
  repositories and chats. It shows whether GitHub really lets the bot change
  each repository, and the last 12 changes.
- `supporters` lists who helped. The operator adds, changes and removes them.
- `roadmap` lists the suggestions, the open items with their points, and what is
  finished or declined. The operator adds items and moves them between these.
- `summaries` lists the [summaries](#summaries) with their times, when each was
  last sent and what went wrong. The operator adds, changes and deletes them.
- `joining in` lists the groups where the bot [joins in](#joining-in), whether
  it may speak now, and the last 20 things it said in them.
- `removals` lists the groups where the bot [removes people](#removals), and the
  last 20 things it did or refused, with who asked and why.
- `leaderboard` shows how the project stands in [the vote](#the-leaderboard),
  and the groups that hear of it: why the bot is silent, what it last said, and
  what went wrong.

"Move data" takes memories, checklist items, reminders and the Notion connection
of one group to another. The operator chooses the things one by one, and may
leave a copy of all but the connection, whose keys work in one group only. A
thing that does not fit stays where it is and says why: a person has one
reminder in a group, and a group has one connection. The page also lists what
never moves, such as conversations.
