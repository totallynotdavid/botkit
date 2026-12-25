# The helpdesk bot

[`cmd/helpdesk`](../cmd/helpdesk/main.go) gives a member of a Discord server a
private channel with the staff. It has the [tickets](../features/tickets) module
and the warnings and kicks of the [community bot](community-bot.md). Start it
with `mise exec -- bin/botkit-helpdesk run`.

## A ticket

1. A member presses **Open a ticket**, or writes `!ticket`.
2. The bot makes the channel `ticket-N`. The member, the staff role and those
   who manage the server see it. A member has one ticket open at a time.
3. Somebody of the staff presses **Claim**, so the others know who answers.
4. Anyone in the ticket presses **Close**. The bot sends the transcript to the
   log channel and deletes the ticket.

The transcript has the text of what people wrote while the bot was running. An
attachment shows as `[attachment]`.

## Commands

| Command              | Who                | What it does                                  |
| -------------------- | ------------------ | --------------------------------------------- |
| `!desk [role]`       | Managers           | Posts the button and names the staff role.    |
| `!desklog <channel>` | Managers           | Chooses where transcripts go.                 |
| `!ticket [subject]`  | Anyone             | Opens a ticket.                               |
| `!claim`             | Anyone in a ticket | Takes it. The member who opened it cannot.    |
| `!close [reason]`    | Anyone in a ticket | Sends the transcript and deletes the channel. |

## Permissions

The bot needs **Manage Channels**, and the permissions it gives in a ticket:
**View Channel** and **Send Messages**.

Pick a log channel that only the staff read.
