---
layout: home

hero:
  name: PlayHead
  text: Every play, kept for years.
  tagline: A long-term Spotify listening tracker. One Go binary on SQLite with a web UI, statistics, an MCP server that lets your assistant see and control Spotify, and events for your own automations.
  image:
    src: /logo.svg
    alt: PlayHead logo, a play triangle on a line with a dot at the top
  actions:
    - theme: brand
      text: Try it locally
      link: /guide/try-locally
    - theme: alt
      text: What is PlayHead?
      link: /guide/what-is-playhead
    - theme: alt
      text: Known limits
      link: /reference/limits

features:
  - title: Tracking that fills its gaps
    details: PlayHead asks Spotify what is playing every few seconds and records each play with the time you actually listened, the device and where it was played from. Downtime is filled from Spotify's recently played list.
    link: /guide/what-is-playhead
  - title: Your whole history
    details: Import Spotify's extended streaming history export, and the statistics reach back years. Plays that PlayHead also saw live are merged, and importing a file twice does nothing.
    link: /guide/import
  - title: Statistics you can trust
    details: Listening time, top tracks, artists and albums, a timeline, a weekday-by-hour heatmap, streaks and discoveries, cut in your own time zone and computed from the recorded plays.
    link: /guide/statistics
  - title: Assistants are first-class
    details: Every operation that is not browser-only is an MCP tool, with the same permissions and audit log as the web UI. Connect by signing in or with a token that holds only the permissions you choose.
    link: /guide/mcp
  - title: Events for your automations
    details: Track started and finished, playback paused, resumed and stopped, and device changed go to Pulse through a transactional outbox, in order and at least once.
    link: /guide/pulse
  - title: Control from anywhere
    details: Play, pause, skip, seek, volume, devices, the queue, search, saved tracks and playlists, in the web UI and over MCP. The web UI works at phone width and installs as an app.
    link: /guide/web-ui
  - title: Yours to run
    details: One static binary or container, a SQLite file and a key. Sign-in with a password and an authenticator app or OIDC, least-privilege API tokens, an audit log, metrics, and online backup and restore.
    link: /operators/install
  - title: Honest about its limits
    details: Nothing here has run against the real Spotify yet. The known limits are listed, and kept in step with what was and was not checked.
    link: /reference/limits
---

<div class="playhead-home">

## A look at the UI

These are real screenshots of the PlayHead web UI, running against the fake Spotify (`cmd/fakespotify`) with an invented
listening history imported through the UI. Nothing in them is real listening data. PlayHead has one theme, and it is dark.

<div class="playhead-gallery">
<Shot name="now-playing" alt="Now playing: a track with its seek bar, shuffle, previous, pause, next and repeat buttons, a volume slider, a device picker, the queue and the latest plays" caption="Now playing, with control" />
<Shot name="statistics" alt="Statistics for the last 90 days: totals for listening time, plays, tracks, artists and albums, and a bar chart of listening time per day" caption="Statistics: totals and listening over time" />
<Shot name="statistics-patterns" alt="Top music ranked by plays, and a weekday-by-hour heatmap of when the listening happens" caption="Top music and when you listen" />
<Shot name="history" alt="The History page: plays grouped by day, each with an Imported or Skipped badge and its listening time" caption="History, newest first" />
<Shot name="settings-import" alt="The Import page: instructions for requesting the extended streaming history, an upload area and a finished import with its count of plays added" caption="Importing the streaming history" />
<Shot name="mcp" alt="The MCP screen with the server address, instructions for connecting by signing in and the token snippets" caption="Connecting an assistant over MCP" />
</div>

<div class="playhead-phones">
<Shot name="phone-now-playing" alt="Now playing in a phone-sized window with the tab bar below the player" caption="Now playing at phone width" />
<Shot name="phone-statistics" alt="The Statistics page in a phone-sized window with the totals in two columns" caption="Statistics at phone width" />
<Shot name="phone-history" alt="The History page in a phone-sized window, plays grouped by day" caption="History at phone width" />
</div>

The phone pictures are a 390 px wide browser window, not an iPhone.

</div>
