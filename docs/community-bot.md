# The community bot

The community bot helps run a Discord server or a WhatsApp group. It greets new
members, lets members pick roles, helps moderators, and posts on a schedule.
Each community, meaning one server or one group, configures it from the chat.
Its settings apply to that community only.

It runs on Discord unless `BOTKIT_PLATFORMS` says otherwise. First
[create its Discord user](discord.md), or [pair it](pairing.md) with a WhatsApp
account and add that account to the group. To try the commands without an
account, use the [REPL](repl.md#a-made-up-server).

## Commands

Commands start with `!`, or with `COMMUNITY_PREFIX`. They work in a group, or in
any channel the bot can read, and not in a direct message. `!help <command>`
shows the usage and examples. The bot reacts ✅ to a command that worked and ❌
to one that did not, and ignores a command it does not know, since another bot
may own it.

A role or channel is written as a mention, an ID, or a name. A member is written
as a mention or an ID, since two members can share a name. On WhatsApp, a phone
number such as `+51999999999` works too. `here` is the chat the command is
written in.

| Command                                                | Does                                                  |
| ------------------------------------------------------ | ----------------------------------------------------- |
| `!roles`                                               | Lists the roles members can pick.                     |
| `!roles add <@role>`, `!roles remove <@role>`          | Changes that list.                                    |
| `!join <role>`, `!leave <role>`                        | Picks or drops a role from the list.                  |
| `!warn <@member> <reason>`                             | Warns a member and keeps the warning.                 |
| `!unwarn <@member>`                                    | Removes the member's latest warning.                  |
| `!warnings [@member]`                                  | Shows your own warnings, or a member's.               |
| `!timeout <@member> <length> [reason]`                 | Stops a member from writing.                          |
| `!timeout <@member> off`                               | Lifts the timeout.                                    |
| `!kick <@member> [reason]`                             | Removes a member from the community.                  |
| `!modlog <#channel \| here>`, `!modlog off`            | Reports every moderation action in a channel.         |
| `!welcome set <text>`, `!welcome off`                  | Greets new members. `{user}` mentions the member.     |
| `!welcome channel <#channel \| here>`                  | Moves the greeting to another channel.                |
| `!welcome test`                                        | Greets you in the current channel, to check the text. |
| `!autorole <@role>`, `!autorole off`                   | Gives a role to every new member.                     |
| `!post daily <hh:mm> <#channel \| here> <text>`        | Posts a text every day.                               |
| `!post weekly <day> <hh:mm> <#channel \| here> <text>` | Posts a text every week.                              |
| `!posts`, `!unpost <number>`                           | Lists or removes scheduled posts.                     |
| `!timezone`, `!timezone <Area/City>`                   | Shows or sets the clock the posts follow.             |

A timeout length is a number with `m`, `h`, or `d`, such as `10m`, `2h`, or
`7d`, up to 28 days. A greeting, a warning's reason, and a post hold up to 1500
characters.

Until `!welcome channel` names one, greetings go to the WhatsApp group, or to
the Discord server's system messages channel. A server without that channel gets
no greeting.

WhatsApp groups have no roles, channels, or timeouts. There the bot refuses
`!roles`, `!join`, `!leave`, `!autorole`, and `!timeout`, and `here` is the only
chat a command can name.

## Who may do what

The bot keeps no list of moderators. The community's own settings decide.

On WhatsApp, the admins of the group may use every command. The bot's account
must be an admin too before it can kick. Nobody can warn or kick an admin.

On Discord, the bot asks for the permission that Discord's own interface asks
for.

| Action                                             | The member needs               | The bot needs   |
| -------------------------------------------------- | ------------------------------ | --------------- |
| Settings, greetings, posts, and the moderation log | Manage Server                  | —               |
| `!roles add`, `!roles remove`                      | Manage Roles                   | Manage Roles    |
| `!autorole`                                        | Manage Server and Manage Roles | Manage Roles    |
| `!warn`, `!unwarn`, `!warnings` of another member  | Timeout Members                | —               |
| `!timeout`                                         | Timeout Members                | Timeout Members |
| `!kick`                                            | Kick Members                   | Kick Members    |

Rank counts too. A moderator can act only on a member whose top role is below
their own, and can offer only a role below their own. The server's owner is
above every role. Discord allows no timeout for an administrator.

`BOTKIT_OWNERS` gives nobody extra power in a community.

## Scheduled posts

A community holds up to 25 posts. They follow UTC until `!timezone` sets another
clock, such as `America/Lima`. Setting it moves the existing posts to the same
hour on the new clock.

The bot checks once a minute. A post that fails is tried again every minute. A
post that is more than 15 minutes late, because the bot was down or the service
kept refusing it, is skipped until its next time. If the bot crashes while it
sends a post, that post is lost and not repeated.

## What the bot stores

The settings, the roles to pick, the warnings with their reasons, and the
scheduled posts live in the SQLite file. The bot stores no other messages. A
warning stays after the member leaves.
