# The bouncer bot

[`cmd/bouncer`](../cmd/bouncer/main.go) keeps spam out of group chats on
Discord, WhatsApp and Telegram. It has the [spam](../features/spam) module and
the warnings and kicks of the [community bot](community-bot.md). Start it with
`mise exec -- bin/botkit-bouncer run`.

## What it removes

| Rule                 | A message is removed when                                            |
| -------------------- | -------------------------------------------------------------------- |
| Flood                | its author wrote more than 5 messages in a chat in 10 seconds        |
| Repeat               | its author wrote the same text 3 times in a chat in a minute         |
| Blocked word         | it has a word or phrase that an admin blocked                        |
| Link from a newcomer | it has a link, and its author just joined and wrote under 3 messages |
| Known spam           | an admin marked the same text with `!spam`                           |

The third removal of a member's messages in a day bans them, and the bot says
so. On WhatsApp, which has no bans, it kicks them. Admins are never removed.

A member is a newcomer only if they joined while the bot was running, so those
who were already there keep sharing links.

An edited message is checked again, so nobody can slip a link in afterwards.

## Commands

| Command                                  | Who      | What it does                                         |
| ---------------------------------------- | -------- | ---------------------------------------------------- |
| `!spam`, as a reply                      | Ban      | Removes that message and its author, and its copies. |
| `!blockword <add\|remove\|list> [words]` | Managers | Chooses the blocked words of the community.          |

## Permissions

The bot must be an admin of each WhatsApp or Telegram group, with the right to
delete messages and ban users. On Discord it needs **Manage Messages** and **Ban
Members**, and its role must be above those of the members it removes.

The website lists what was removed. **Not spam** there lets members send a text
again that an admin had marked.
