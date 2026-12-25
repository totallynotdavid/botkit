# The jukebox bot

[`cmd/jukebox`](../cmd/jukebox/main.go) plays music in the voice channels of a
Discord server, with the [jukebox](../features/jukebox) module. Start it with
`mise exec -- bin/botkit-jukebox run`. It needs `ffmpeg`, which `mise install`
provides.

## Music

A member asks for a track in one of two ways:

- They attach a recording to `!play`, or reply to one with `!play`.
- They write `!play` and a title. The bot looks in the folder that `JUKEBOX_DIR`
  names.

A track's title is its file name without the extension. Part of a title is
enough when only one track has it. The bot reads the files of the folder itself,
not of folders inside it.

The bot does not fetch links.

## A queue

1. A member in a voice channel asks for a track. The bot joins them.
2. It says what plays, with **Skip** and **Stop** buttons.
3. Tracks asked for meanwhile wait their turn, at most 20.
4. The bot leaves after the last track, or when everyone else has left.

The queue is kept in memory, so a restart empties it. The bot plays in one voice
channel of a server at a time.

## Commands

| Command          | What it does                                                     |
| ---------------- | ---------------------------------------------------------------- |
| `!play [title]`  | Plays a track in your call, or queues it.                        |
| `!skip [number]` | Skips the track when most listeners ask. Its requester skips it. |
| `!queue`         | Shows what plays and what waits.                                 |
| `!tracks`        | Lists the titles in the folder.                                  |
| `!stop`          | Leaves and empties the queue, for a lone listener or a manager.  |

A manager has **Manage Server**.

## Permissions

The bot needs **Connect** and **Speak** in the voice channel.
