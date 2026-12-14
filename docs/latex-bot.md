# The latex bot

The latex bot renders `!latex <equation>` as a PNG. It answers in direct chats
and in groups. It needs `typst` and `prlimit` ([running](running.md)).

## Access

Anyone who may message the account can use the bot, in a direct chat or a group,
subject to `BOTKIT_ALLOW_ONLY`, `BOTKIT_CHATS`, and the rate limit
([configuration](configuration.md)).

## Commands

`!help` lists the commands. `!help latex` describes one.

Send the whole expression after `!latex`:

```text
!latex \frac{a}{b}
```

The bot replies with the PNG and reacts ✅. It reacts ❌ when the command fails.

## Greetings

A user who sends `hi`, `hello`, `hey`, `hola`, `buenas`, `buenos días`,
`buenas tardes`, or `buenas noches` in a direct chat, or `!start` or `!menu`
anywhere, gets a 👋 reaction and a welcome. The first greeting from a user gets
the full welcome. Later ones get a short welcome back. The first visit is stored
in the `latex_user_state` table, so a restart keeps it.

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
