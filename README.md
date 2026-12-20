<p align="center">
  <img src="site/public/logo.svg" alt="" width="72" height="72">
</p>

<h1 align="center">PlayHead</h1>

<p align="center">
  <strong>Every play, kept for years. Let your assistant help.</strong><br>
  A long-term Spotify listening tracker: one Go binary on SQLite with an embedded web UI, statistics, an MCP server
  that lets assistants see and control Spotify, and events for your own automations.
</p>

<p align="center">
  <a href="https://aurimasniekis.github.io/go-playhead/">Documentation</a> ·
  <a href="docs/guides/try-locally.md">Try it locally</a> ·
  <a href="docs/guides/install.md">Install</a> ·
  <a href="docs/guides/mcp.md">Connect an assistant</a> ·
  <a href="#known-limits">Known limits</a>
</p>

<img src="site/public/screenshots/statistics.png" alt="Statistics for the last 90 days: totals for listening time, plays, tracks, artists and albums, and a bar chart of listening time per day">

## What it does

PlayHead follows one Spotify account and keeps what it plays, so you can look back at it years later.

- **Tracking.** Polls Spotify's playback state and records every play in SQLite: track, start, end, the time actually
  listened, device, where it was played from, and whether it was skipped. Gaps are filled from Spotify's recently
  played list ([how it works](docs/guides/what-is-playhead.md)).
- **Your whole history.** Import Spotify's extended streaming history export to reach back years. Plays PlayHead also
  saw live are merged, and importing a file twice does nothing ([import](docs/guides/import.md)).
- **Statistics.** Listening time, top tracks, artists, albums and playlists, a timeline, a weekday-by-hour heatmap,
  streaks, discoveries and breakdowns by device and source, in your time zone ([statistics](docs/guides/statistics.md)).
- **Control.** Play, pause, skip, seek, volume, shuffle, repeat, devices, the queue, search, saved tracks and
  playlists, in the web UI and as tools ([web UI](docs/guides/web-ui.md)).
- **MCP server.** Every operation that is not browser-only is an MCP tool, with the same permissions and audit log.
  Assistants connect by signing in or with an API token ([MCP](docs/guides/mcp.md), [tool reference](docs/reference/mcp-tools.md)).
- **Events.** Track started and finished, playback paused, resumed and stopped, device changed, liked songs saved and
  removed, and playlists created, deleted, updated and their items added and removed are published to Pulse (NATS
  JetStream) through a transactional outbox ([Pulse events](docs/guides/pulse.md),
  [event contracts](docs/contracts/events.md)).
- **Yours to run.** One static binary or container, a SQLite file and a key. Sign-in with a password and an
  authenticator app, or OIDC; least-privilege API tokens; an audit log; metrics; online backup and restore
  ([security](docs/guides/security.md), [backup](docs/guides/backup.md)).

One instance tracks one Spotify account. The screenshots are the real web UI on the fake Spotify with an invented
listening history; the phone pictures are a 390 px wide browser window, not an iPhone.

| | |
|---|---|
| <img src="site/public/screenshots/now-playing.png" alt="Now playing with the seek bar, the transport buttons, a volume slider and the device picker"><br>**Now playing, with control** | <img src="site/public/screenshots/statistics-patterns.png" alt="Top music ranked by plays and a weekday-by-hour heatmap"><br>**Top music and when you listen** |
| <img src="site/public/screenshots/history.png" alt="The History page: plays grouped by day with their sources"><br>**History, newest first** | <img src="site/public/screenshots/mcp.png" alt="The MCP screen with the server address and the token snippets"><br>**Connecting an assistant** |

<p align="center">
  <img src="site/public/screenshots/phone-now-playing.png" alt="Now playing in a phone-sized window" width="220">
  <img src="site/public/screenshots/phone-statistics.png" alt="Statistics in a phone-sized window" width="220">
</p>

## Try it without Spotify

[`cmd/fakespotify`](cmd/fakespotify/main.go) is a stand-in for Spotify with a few tracks that play in real time. Needs Go 1.27
and pnpm 11 (Node 24 or newer).

```sh
make build                                         # the web UI and bin/playhead
go run ./cmd/fakespotify -listen 127.0.0.1:9099    # in a second terminal
```

Then start PlayHead against it and connect under **Settings → Spotify**: [Try it locally](docs/guides/try-locally.md) has the
settings. It has no artwork, so covers show a placeholder.

## Run it

Release archives and container images (`ghcr.io/aurimasniekis/playhead`, `docker.io/aurimasniekis/playhead`) are built from
version tags. From source:

```sh
make build                      # builds the web UI and bin/playhead
export PLAYHEAD_HTTP_PUBLIC_URL=http://127.0.0.1:8080
export PLAYHEAD_SPOTIFY_CLIENT_ID=…
export PLAYHEAD_SPOTIFY_CLIENT_SECRET=…
bin/playhead admin bootstrap --username admin    # asks for a password
bin/playhead serve
```

Open the public URL, sign in, and connect Spotify under **Settings → Spotify**. Create the Spotify app and register the
redirect URI `<http.public_url>/api/v1/spotify/callback` first ([Spotify app setup](docs/guides/spotify-app.md)). For
anything beyond a loopback trial, use an HTTPS address behind a reverse proxy ([installation](docs/guides/install.md)).

`playhead config env` lists every setting with its default; [`playhead.example.yaml`](playhead.example.yaml) and
[`.env.example`](.env.example) are the same list as files ([configuration](docs/guides/configuration.md)). Controlling
playback needs Spotify Premium; tracking and statistics do not.

## Documentation

The guides live in [`docs/guides/`](docs/guides/) and are published as a site at
<https://aurimasniekis.github.io/go-playhead/>, together with the generated references (HTTP API, MCP tools, events,
configuration keys). The site is built from [`site/`](site/) with VitePress; `make site` builds it.

<!-- #region known-limits -->
## Known limits

Not verified:

- **Nothing here has run against the real Spotify.** The client was written from Spotify's documentation as of
  December 2026 and is tested against a fake built from the same reading. Two request shapes could not be confirmed
  from the documentation and may need a fix on first contact: saving and removing library items (`/me/library`, sent
  as a `uris` query parameter) and removing playlist items (the body carries both `items` and `tracks`).
- **Publishing to a real Pulse/NATS server has not been run**; the outbox and the event contents are tested.
- **Sign-in from a real MCP client (Claude, Cursor) has not been run.** The OAuth flow is tested end to end with a
  hand-written client, in the test suite and in a browser.
- The installed PWA on iOS has not been tried on a device.
- **Library change events are tested against the fake only.** Changes made in other Spotify apps are found by polling
  (every `library.interval`), so they arrive late and a change undone in between is not seen. They rest on readings of
  Spotify's documentation that are not confirmed: that the liked songs are listed newest first, that a playlist's
  `snapshot_id` changes with every edit of its items or details, and that `/me/library/contains` answers for liked
  tracks. Changes made while the account was disconnected are not published.
- **`clear_queue` is tested against the fake only.** It rests on two readings of Spotify's behaviour that are not
  confirmed: that an add goes after the user's queued items and before the album's or playlist's upcoming ones, and that
  skipping keeps the album or playlist, shuffle and repeat. It checks each skip and the queue afterwards and reports
  `queue_not_cleared` rather than success when either does not hold; a stopped clear can leave the marker (a copy of
  the playing track) queued. The skipped items are heard for a moment each, and whether a paused device starts playing on
  a skip depends on the device.
- **`add_to_queue` with `position: "next"` is tested against the fake only.** It is built on `clear_queue` (clear, add the
  new items, add the old ones again), so it rests on the same two unconfirmed readings of Spotify's behaviour. It is
  refused when 20 or more items are queued (it skipped nothing and added nothing but the marker, a copy of the playing
  track that may still be queued). A failed add never stops the others from being tried; the error names the items
  known not to be back in the queue and, apart, those that may be.
- **The queue check of `add_to_queue` is tested against the fake only.** How late the real Spotify shows a queued item,
  and which drops it reports through `is_playable`, is taken from its documentation; the waits (about 2.5 s in all)
  may need tuning. Two assumptions are untested against it: that Spotify's queue lists only the next 20 items (an add
  behind a longer queue is reported as `accepted_unverified`, not confirmed), and that a track relinked to another
  version carries `linked_from` in the queue (without it PlayHead falls back to a track lookup).

By design or by Spotify's limits:

- One Spotify account per instance.
- After a large history import, the tracks' details (album art, lengths, artists' pictures) fill in slowly: about 480
  tracks a day with the default `spotify.enrich_interval` and `spotify.enrich_per_hour`. Spotify's quota is not
  documented; the defaults are set from one observed refusal and may need tuning
  ([why](docs/DECISIONS.md#spotify-rate-limits-hold-one-lane)).
- Playback is polled (every 5 s while playing), not pushed. A play shorter than the gap between two polls can be
  missed; a seek between polls is estimated. Such plays are marked uncertain.
- While PlayHead is down or Spotify is unreachable, plays are recovered from Spotify's recently-played list: at most
  the last 50, tracks only (no podcast episodes), with no device, and with the listening time estimated from the
  track length.
- Private sessions are not recorded unless `tracker.record_private` is set.
- Statistics are computed from the plays on each request. This is fast for a personal history (tens of thousands of
  plays); it has not been measured at hundreds of thousands.
- Search returns at most 10 results per type, Spotify's current limit.
- `playhead backup` does not include uploaded import files (`imports/` next to the database); the plays imported
  from them are in the database.
- There is no demo data command; use `cmd/fakespotify`.
<!-- #endregion known-limits -->

## Development

```sh
make check      # vet, lint, race tests, typecheck, web tests, web build
make gen        # regenerate the OpenAPI document, the web client types and the example config
make site       # build the documentation site
```

Tests run offline against [`internal/spotifytest`](internal/spotifytest). See [CONTRIBUTING.md](CONTRIBUTING.md) for the
rules, [docs/DECISIONS.md](docs/DECISIONS.md) for the design choices, [CHANGELOG.md](CHANGELOG.md) for what changed and
[SECURITY.md](SECURITY.md) to report a vulnerability.

## License

Apache-2.0, see [LICENSE](LICENSE) and [NOTICE](NOTICE).
