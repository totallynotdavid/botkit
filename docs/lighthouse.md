# The lighthouse bot

[`cmd/lighthouse`](../cmd/lighthouse/main.go) runs a game of hidden roles in a
group chat, with the [lighthouse](../features/lighthouse) module. Start it with
`mise exec -- bin/botkit-lighthouse run`.

## The game

Keepers tend a light. Among them are wreckers, who want it dark.

| Side    | Player  | At night                                   |
| ------- | ------- | ------------------------------------------ |
| Keepers | Keeper  | Sleeps.                                    |
| Keepers | Lookout | Watches one player and learns their side.  |
| Wrecker | Wrecker | Leads one player onto the rocks, together. |

Four to ten play. One in four is a wrecker, counting one player more than there
are, so seven players have two.

A night ends when the wreckers and the lookout have chosen, or after 2 minutes.
A day ends when every player still in has accused somebody, or after 5 minutes.
The player with the most accusations goes ashore. A tie sends nobody.

The keepers win when no wrecker is left. The wreckers win when they are as many
as the others.

## Commands

| Command          | Where     | What it does                               |
| ---------------- | --------- | ------------------------------------------ |
| `!lighthouse`    | The group | Opens a game. It waits 15 minutes.         |
| `!aboard`        | The group | Joins it.                                  |
| `!sail`          | The group | Starts it. Only who opened it.             |
| `!accuse <seat>` | The group | Votes during the day.                      |
| `!wreck <seat>`  | Private   | A wrecker's choice at night.               |
| `!watch <seat>`  | Private   | The lookout's choice at night.             |
| `!abandon`       | The group | Ends the game. Who opened it, or managers. |

Discord and Telegram show them as buttons too.

The bot writes each player their part in private. On Telegram, press Start in a
chat with the bot before you join.

A restart of the bot ends the games in progress.
