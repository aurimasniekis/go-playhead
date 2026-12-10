# What is PlayHead?

PlayHead keeps a long-term record of what one Spotify account plays. It polls Spotify's playback state, writes every
play to SQLite (track, start, end, the time actually listened, device, where it was played from, whether it was
skipped), and computes statistics from that record. The same server lets you and your AI assistants see, search and
control Spotify, and publishes what happens as events. It is one Go binary with the web UI built in; you run it
yourself.

![Now playing: the player with its controls, the device picker, the queue and the latest plays](../../site/public/screenshots/now-playing.png "Now playing, on the fake Spotify")

## What it does

- **Tracking.** PlayHead asks Spotify what is playing every few seconds and records each play. Gaps (while
  PlayHead was down) are filled from Spotify's recently played list, and Spotify's *extended streaming history*
  export can be imported to reach back years ([Import your history](import.md)).
- **Statistics.** Listening time, plays, top tracks, artists, albums and playlists, a timeline, a weekday-by-hour
  heatmap, streaks, discoveries and breakdowns by device and source ([Statistics](statistics.md)).
- **Control.** Play, pause, skip, seek, volume, shuffle, repeat, devices, the queue, search, saved tracks and
  playlists, in the web UI and as MCP tools. Controlling playback needs Spotify Premium ([Spotify app](spotify-app.md)).
- **MCP server.** Every operation that is not browser-only is also an MCP tool, with the same permissions and
  audit log. Assistants connect with an API token or by signing in ([MCP](mcp.md)).
- **Events.** Track started and finished, playback paused, resumed and stopped, and device changed are published
  to Pulse (NATS JetStream) through a transactional outbox ([Pulse events](pulse.md)).

One instance tracks one Spotify account. People sign in with a password (optionally with an authenticator app) or
through OIDC single sign-on ([Security](security.md)).

## How it fits together

```mermaid
flowchart LR
  S["Spotify Web API"] <-->|"poll, control"| P["PlayHead<br/>(one binary, SQLite)"]
  B["Browser or installed web app"] -->|"session"| P
  M["MCP client (your assistant)"] -->|"API token or OAuth"| P
  P -->|"events (optional)"| N["Pulse / NATS JetStream"]
```

PlayHead reaches Spotify only at the configured base URLs. Nothing is sent anywhere else unless you turn Pulse on.

## Words used in these pages

- **Play.** One listen of a track or podcast episode, from when it started until it ended. Pausing and resuming
  within [`tracker.pause_grace`](configuration.md#spotify-and-tracking) continues the same play.
- **Listened time.** How long the play was actually heard, not the track's length.
- **Source.** Where a play came from: *live* (the tracker saw it), *recovered* (filled in from Spotify's recently
  played list) or *imported* (from a streaming history export). A play can have more than one source, for
  example an imported row that matched a play PlayHead had recorded itself.
- **Skipped.** A play cut short by another track starting. **Completed:** the track played to its end.
- **Uncertain.** A play whose numbers are estimates, for example because it was shorter than the gap between two
  polls or was seeked between polls.
- **Context.** The playlist, album, artist or show playback was started from, when Spotify says.

## How tracking works

The tracker is a loop around a pure function (`internal/tracker`, `Step`): each poll result and the state kept from the
last one decide what to open, extend or close. Polling is adaptive and configurable
([`tracker.*` keys](configuration.md#spotify-and-tracking)):

| State | Default interval |
|---|---|
| Something is playing | every 5 s (the poll before a track ends comes sooner) |
| Paused | every 15 s |
| Nothing is active | every 30 s, twice as long after ten idle minutes |

A pause longer than 15 minutes closes the play. A play counts in play counts from 30 s of listening
(`tracker.min_play`); listening time always adds up every play. Every 10 minutes the recently played list is
compared with the recorded plays to fill gaps. Private Spotify sessions are not recorded unless
`tracker.record_private` is set. The plays themselves are kept forever; the log of playback state transitions
is kept for 14 days.

What this cannot do, and what was never run against the real Spotify, is listed under
[Known limits](../../README.md#known-limits).

## Where to go next

- [Try it locally](try-locally.md) runs PlayHead against a stand-in for Spotify, with no account.
- [Installation](install.md) and [Spotify app setup](spotify-app.md) set up a real instance.
- [The web UI](web-ui.md) tours the screens.
