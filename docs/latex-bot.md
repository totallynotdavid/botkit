# The latex bot

The latex bot renders `!latex <equation>` as a PNG. It answers in direct chats
and in groups. It needs `typst` and `prlimit` ([running](running.md)).

## Access

Every command needs a registered user. A command sent in a group also needs the
group to be registered. The router checks, in order, that the user exists, that
the user's rank lists the command, and that the group is registered. A refusal
gets a 🚫 reaction and a reply that names the reason.

| Rank    | Commands        |
| ------- | --------------- |
| `user`  | `help`, `latex` |
| `owner` | every command   |

Set `BOTKIT_OWNERS` to register owners on every start:

```dotenv
BOTKIT_OWNERS=51999999999@s.whatsapp.net,80351110224678912@discord
```

An owner on two platforms has two addresses, and each is registered.

The seed creates a missing owner. It leaves a user who already has another rank,
or who is deactivated, unchanged, and logs a warning.

Register other users and groups with the `user` and `group` commands. They work
while the bot runs, and the bot applies a change on the next message:

```bash
mise exec -- bin/botkit-latex user add 51999999999@s.whatsapp.net
mise exec -- bin/botkit-latex user add 51999999998@s.whatsapp.net --rank owner
mise exec -- bin/botkit-latex user list
mise exec -- bin/botkit-latex user remove 51999999999@s.whatsapp.net
mise exec -- bin/botkit-latex group add 120363000000000000@g.us
mise exec -- bin/botkit-latex group list
mise exec -- bin/botkit-latex group remove 120363000000000000@g.us
```

`user add` gives the `user` rank unless `--rank` names another. A WhatsApp
group's JID ends in `@g.us`. A group on Discord is one channel, given by its
[ID](discord.md#addresses). `remove` deactivates the row, so the user or group
can no longer use the bot, and `add` registers it again. To change a rank,
remove the user, then add them again. The tables are owned by
[`internal/auth`](../internal/auth).

The commands open the bot's database and fail with an error naming the path when
it does not exist; they never create one. Run them in the bot's working
directory (`/var/lib/botkit-latex` under the shipped unit), or with the same
`BOTKIT_STORE_PATH`, and pair or start the bot once first. Under mise, `.env`
supplies the variable. [Running](running.md#operator-commands) shows the
commands for a service.

## Commands

`!help` lists the commands. `!help latex` describes one.

Send the whole expression after `!latex`:

```text
!latex \frac{a}{b}
```

The bot replies with the PNG and reacts ✅. It reacts ❌ when the command fails.

## Greetings

An authorized user who sends `hi`, `hello`, `hey`, `hola`, `buenas`,
`buenos días`, `buenas tardes`, `buenas noches`, `!start`, or `!menu` gets a 👋
reaction and a welcome. The first greeting from a user gets the full welcome.
Later ones get a short welcome back. The first visit is stored in the
`latex_user_state` table, so a restart keeps it. Greetings from users who may
not run `help` get no reply.

## Equations

The bot renders one math expression with Typst and the Mitex 0.2.8 package,
which is embedded in the binary. It handles fractions, roots, sums, integrals,
matrices, `align`, `\text{...}`, and `\textbf{...}`. The bot also defines the
`physics` macros `\abs`, `\norm`, `\dv`, and `\pdv`.

Mitex ignores `\usepackage`. The bot refuses text environments, such as
`document`, `center`, `itemize`, and `tabular`, because Mitex draws the math in
them wrong.

Mitex does not know `mhchem`'s `\ce` or the `physics` macro `\qty`. The bot
replies with the first line of the renderer's message and no image. It never
downloads packages.

## Limits

[Configuration](configuration.md#latex-bot) sets the limits. A failed request
gets one of these replies:

| Cause                                    | Reply                                        |
| ---------------------------------------- | -------------------------------------------- |
| No expression after `!latex`             | A request for LaTeX, with an example.        |
| More than `LATEX_MAX_LENGTH` characters  | The limit and a request for a shorter input. |
| A text environment                       | A request for the math without it.           |
| Time or memory limit, or a runaway macro | A notice to try a shorter or simpler input.  |
| An image over the pixel or byte limit    | A notice that the equation is too large.     |
| Any other Typst or Mitex error           | The first line of the renderer's message.    |

Each render runs in a private temporary directory that the bot removes when the
render ends.
