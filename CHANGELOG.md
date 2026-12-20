# Changelog

All notable changes to PlayHead are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/),
and versions follow [Semantic Versioning](https://semver.org/). Release notes for tagged versions are also
generated from Conventional Commits by the release workflow.

## [Unreleased]

## [0.1.9] - 2026-12-20

### Fixed

- Connecting Spotify no longer fails, or loses the new authorisation, when Spotify refuses the profile read that
  follows the token exchange (a 429, a server error, a timeout). The account is saved at once and its Spotify user
  id and display name are filled in later by a background job. Only a real authorisation failure (401 or 403) fails
  the connect, and then the previous connection, if there was one, is left as it was (it is no longer refreshed with
  the old token, nor dropped).
- Metadata enrichment and the library check now sit idle while no Spotify account is connected, instead of waking
  every few seconds, and resume with the connection.

## [0.1.8] - 2026-12-20

### Fixed

- A 429 on a user or agent action (including the library check's paged reads and MCP bursts) now holds only the
  interactive and background lanes; the tracker's poller is held only by its own 429.
- Saving a rate-limit hold is serialized and writes the current state, so concurrent changes can no longer leave an
  older hold in the database.
- Metadata enrichment no longer counts a lookup that was never sent (no account connected, Spotify not configured,
  reconnect needed) against the hourly budget.

### Added

- `playhead admin spotify clear-hold` forgets the kept Spotify rate-limit holds (run it with PlayHead stopped).

## [0.1.7] - 2026-12-20

### Fixed

- A 429 from Spotify on a background call (metadata enrichment, the library check) now holds only the background
  lane. Before, it held every lane, so after a large history import a quota refusal on track lookups stopped the
  tracker and every user and agent action for as long as Spotify's `Retry-After` (almost a day). A 429 on the
  playback poller or a user action still holds every lane.
- Rate-limit holds survive a restart (kept in the database), so a restarted PlayHead no longer calls Spotify again
  before a hold ends.
- `Retry-After` given as an HTTP date is read too; every 429 is logged with `retry_after_s`.

### Changed

- Metadata enrichment is paced on its own: one lookup per `spotify.enrich_interval` (new, default `30s`) and at most
  `spotify.enrich_per_hour` (new, default `20`) in any hour, instead of one every `spotify.background_interval`
  (2 s). After a quota refusal (`QUOTA_EXCEEDED`) background calls back off on top of `Retry-After`: 15 minutes,
  doubling with each further refusal, up to a day. **A large import is now completed slowly**, about 480 tracks a day
  with the defaults ([upgrading](docs/guides/upgrade.md#paced-enrichment)).
- `GET /api/v1/tracker` reports `rate_limited_until` (the poller is held) and `background_held_until` (background
  calls are held). New metrics `playhead_spotify_hold_until_seconds` (per lane) and
  `playhead_metadata_enrich_backlog` (tracks waiting for metadata).

## [0.1.6] - 2026-12-17

### Fixed

- Library events: a removal of a liked song that was confirmed before a change through PlayHead is confirmed again when
  the check carries on over that change, so a song liked again through PlayHead meanwhile is no longer reported
  removed and then saved by the check.

## [0.1.5] - 2026-12-17

### Added

- Library change events: `playhead.library.track_saved.v1` and `track_removed.v1` for the liked songs, and
  `playhead.playlist.created.v1`, `deleted.v1`, `updated.v1` (name, description, public, collaborative, with the
  previous values), `items_added.v1` and `items_removed.v1` (with a `count` per item, so duplicates are counted) for
  playlists. Changes made through PlayHead are published at once (`detected_by: "playhead"`); changes made in other
  Spotify apps are found by a check every `library.interval` (`detected_by: "poll"`), which compares Spotify's lists
  with a baseline kept in the database, skips playlists whose `snapshot_id` did not change and confirms each removal
  before publishing it. Each change is published once. The first check, and the first after the account is connected
  again, take the baseline silently. The check runs only while Pulse is enabled and uses the background lane, one call
  per `spotify.background_interval`. New settings `library.enabled` (default `true`), `library.interval` (`5m`) and
  `library.playlists` (`owned`, `all` or `off`). A change made through PlayHead is marked in flight until its event is written, so the check can neither publish it twice nor undo it. Not verified against the real Spotify.
- The fake Spotify (`cmd/fakespotify`, tests) gives each liked song its own `added_at`, changes a playlist's
  `snapshot_id` on every edit, and can change the library as another Spotify app would.

## [0.1.4] - 2026-12-17

### Added

- `add_to_queue` (MCP and `POST /api/v1/playback/queue`) takes an optional `position`: `end` (the default, unchanged) or
  `next`, which puts the items in front of what you queued ("play next"). Spotify only appends, so `next` is built on
  `clear_queue`: it clears your queue, adds the new items, adds your old items again in their original order and confirms
  all of them; the result lists the new items, the restored ones and the queue read back. The playing track keeps its
  position, a paused player stays paused and the tracker records nothing extra. A new track that does not exist or cannot
  play in the account's market is refused before anything is changed. It is refused (`queue_not_cleared`, `not_visible`)
  when 20 or more items are queued: it skipped nothing and added nothing but the marker (a copy of the playing track that
  may still be queued), and `details.not_queued` lists the new items, which were NOT queued (so does any clear that stops
  part way). Once the queue is cleared every add is tried, whatever happens to the others, so a refused add never leaves
  the rest of your items out; the error then lists the removed items known not to be queued (`details.not_restored`) apart
  from those that may be (`details.may_be_queued`: check `get_queue`). The items are confirmed by their position in the
  queue read back, also behind a long playlist. A 429 or an expired login on an add stops the remaining adds (the removed items are then reported in `details.not_restored`), and other Spotify clients can interfere while a play next runs. A market refusal has its own error code, `not_playable`, and a local file or an ad playing, `not_clearable`. The web search page has a "Play next" button beside "Add to queue". Not
  verified against the real Spotify.

- `clear_queue` (MCP, and `DELETE /api/v1/playback/queue`) removes the items you queued and reads the queue back.
  Spotify has no clear-queue call, so PlayHead queues the playing track once more as a marker (Spotify puts an add
  after the user's queued items and before the album's or playlist's), reads where it lands to count the queued items,
  skips through them onto the marker, checking each skip against the queue it read, and moves the track back to the
  position it had reached. The album or playlist, its upcoming items, shuffle and repeat stay as they were. Each skipped
  item is heard for a moment; the tracker is held meanwhile (for at most about a minute), so none is recorded as a play.
  A paused player is paused again. It returns `removed` (to add again with `add_to_queue`) and the queue read back,
  `already_empty` when nothing was queued, and fails with `queue_not_cleared` (details `reason`, `removed`,
  `queue`, `marker_may_remain`) when it stopped part way or could not confirm the result (after some skips the message says what plays now and where the track was stopped; `marker_may_remain` means the marker may still be queued), for example behind a queue longer
  than the 20 items Spotify shows. Not verified against the real Spotify.
- The fake Spotify (`cmd/fakespotify`, tests) keeps the user's queue when playback starts, lists a context's upcoming
  items after it in the queue, and can show skips late (`--next-lag`).

### Fixed

- `add_to_queue` (MCP and `POST /api/v1/playback/queue`) no longer reports success for items Spotify accepted but
  did not queue. Spotify answers a queue add with success once it has accepted the request, also when an idle device
  or a track that cannot play in the account's market makes it drop the item; PlayHead used to pass that answer on.
  It now reads the queue back (at most three reads within about 2.5 s) and reports `queued` only when every item is
  there. Otherwise it fails with `queue_not_confirmed` and gives each item's outcome and reason in `details.items`
  (`no_active_device`, `device_restricted`, `other_device`, `not_playable`, `not_seen`, `unverified`,
  `spotify_error`, `not_sent`). Spotify's queue shows only the next 20 items: when it is that long and nothing is
  wrong with the device or the track, the call succeeds with `status: "accepted_unverified"` and each item
  `confirmed: false`, reason `beyond_window`; agents are told not to add those again. A full window is compared
  without its last items, which adding pushes out. A Spotify error part way through a list (a 429, say) keeps its code and now says which
  items were sent before it. Relinked tracks count as queued, with the URI Spotify plays in `seen_as`.

### Changed

- The web toast for an add that was not confirmed names the cause: "not playable in your country" or "check that a
  device is playing". A Spotify call that fails at the network level keeps its wrapping context in the log line, with
  the URL query still removed.
- `POST /api/v1/playback/queue` answers `200` with `{"status": "queued" | "accepted_unverified", "items": [...]}`
  instead of `204`; the input is unchanged. The web UI shows a short message when an add is not confirmed.
- Search asks Spotify for results in the account's market (`market=from_token`): tracks are relinked to the version
  that plays there, and a track or episode carries `playable: false` when Spotify says it cannot be played.

### Added

- Structured logs to trace playback commands: `spotify.call` for every Spotify Web API call (lane, method, path,
  Spotify's status and reason, duration, and the `uri` and `device_id` it was given; never a token), at info for
  commands and failed calls and at debug for reads that work (a failed request's text never includes the URL's
  query, which holds what was searched for); `player.queue` for each queued item (confirmed
  or not, the reason, `seen_as`); and `mcp.tool` for every MCP tool call (tool, operation, outcome, status, duration;
  never the arguments).
- `cmd/fakespotify` flags to reproduce dropped queue adds: `-drop-queue`, `-queue-lag` and `-market-remixes`.

## [0.1.3] - 2026-12-14

### Added

- `stats.min_listened_percent` (environment `PLAYHEAD_STATS_MIN_LISTENED_PERCENT`, default `35`, `0` turns it off): a play
  shows in the history and counts in every statistic only when at least that share of the track was listened to.
  Nothing is skipped or deleted: such plays are still recorded, published to Pulse and imported as before. Plays of
  an unknown track length, plays with an estimated listening time and the play that is still open always count.
  No schema change. The history, the statistics and the track, artist and album details leave short plays out
  by default; `include_all=true` (API and MCP tools) and **Show all plays** (History and Statistics, `?all=1`) bring
  them back, and each play has a `short` field (true for a short listen; not the `counted` of the Pulse events). In the History a short play has a dashed edge and a **Short
  listen** badge.

### Fixed

- Plays imported for a track first seen in the import (a name-only entry with no length) are now subject to
  `stats.min_listened_percent` too: the metadata job fills in the length of a track's plays when it learns the track's
  length, and a migration (`backfill_play_durations`) does it once for plays already stored.
- The "new tracks" and "new artists" figures and the discovery lists were slow with the minimum listened share on (about
  2 s at 400,000 plays); they are computed from the plays in the range now.

### Changed

- Statistics and the History no longer include plays listened to for less than 35 % of the track unless
  `include_all` is set. Set `stats.min_listened_percent` to `0` for the earlier behaviour.

### Security

- Build with Go 1.27.5 instead of 1.27.4. Go 1.27.4 has six standard library vulnerabilities in `net/http`, HTTP/2,
  `mime/multipart` and `encoding/json` (GO-2026-7037, GO-2026-7038, GO-2026-7039, GO-2026-7049, GO-2026-7051,
  GO-2026-7052), and `govulncheck` in CI fails on them.

## [0.1.2] - 2026-12-10

### Added

- Web UI: a filter on Liked songs, on a playlist and on the list of playlists. Match words against the title, artists and
  album (or a playlist's name and owner), narrow by artist, album or owner, see "n of m", and clear it in one click.
  It covers the whole library, not just the loaded page: while a filter is set the UI reads the remaining pages one
  request at a time, 150 ms apart, starting when typing pauses (up to 2,000 entries), with a progress bar; a 429 pauses
  it for the Retry-After. Only the first page stays loaded when you leave, so coming back or removing a track from a
  playlist is one request, not one per page read. Play from a filtered list plays the matching tracks in
  order. The filter lives in the address and `/` focuses it. No server or API change.
- `cmd/fakespotify -library N` likes N extra tracks by five artists and adds a long playlist and 58 more playlists, to
  try long lists by hand.

### Fixed

- Web UI: when the next page of Liked songs, a playlist or the list of playlists fails to load by hand, the list now says
  "Could not load more" next to the button, which turns into "Try again". The whole-list read no longer counts a page you
  load by hand after it failed as one of its own (it was trimmed on leaving), and it starts from zero when a playlist
  screen stays open across another playlist.
- Web UI: a playlist row's accessible name is now its visible text (title, owner and track count). It was
  `Open playlist <name>`, which does not contain what is shown.
- Web UI: the mini player now reads as separate from the page. It has a stronger top edge, a soft shadow and a progress line
  inside the bar, its content lines up with the page column, and the page keeps a clear gap above it at the end of a long
  list on desktop, tablet and phone.

## [0.1.1] - 2026-12-10

### Fixed

- A seek on another device now reaches the change stream, so the mini player's progress follows it within a poll instead
  of drifting until the next track or pause. It adds a `playback` change only; no Pulse event or webhook is sent for a
  seek, so the event contracts are unchanged.

### Web UI

- Liked songs: the saved tracks in the navigation (`g l`), with play controls.
- A mini player at the bottom of every screen except Now playing, above the tab bar on phones.

## [0.1.0] - 2026-12-10

The first release. Nothing in it has run against the real Spotify or a real Pulse server yet; see "Known limits" in
the [README](README.md).

### Tracking

- Polls one Spotify account's playback state (adaptively, every 5 s while playing) and records every play in SQLite:
  track, start, end, time actually listened, device, context and whether it was skipped.
- Fills gaps from Spotify's recently-played list, and imports the extended streaming history export. Imported rows
  that match a recorded play are merged; importing the same file twice does nothing.
- Catalog of artists, albums, tracks, devices and contexts, enriched from Spotify.
- Statistics computed on demand in the configured timezone: listening time, top tracks, artists, albums and
  playlists, a timeline, a weekday-by-hour heatmap, streaks, discoveries and breakdowns by device and source.

### Control and MCP

- Playback control (play, pause, skip, seek, volume, shuffle, repeat), devices, queue, search, saved tracks and
  playlists.
- An MCP server at `/api/v1/mcp` (streamable HTTP) with a tool for every API operation that is not browser-only,
  classed as read, write or destructive ([tool reference](docs/reference/mcp-tools.md)); `playhead mcp stdio` for
  clients that only speak stdio.
- An OAuth 2.1 authorization server for MCP clients (authorization code with PKCE, dynamic client registration,
  client metadata documents, refresh with rotation), a consent page, and **Settings → Connected apps**. Its tokens
  are valid on the MCP endpoint only.

### Events

- Track started and finished, playback paused, resumed and stopped, and device changed, published to Pulse (NATS
  JetStream) through a transactional outbox, delivered at least once ([event contracts](docs/contracts/events.md)).

### Server and accounts

- One static Go binary with an embedded React web UI (installable as a PWA), an OpenAPI 3 description
  (`api/openapi.yaml`) and commands `serve`, `admin`, `mcp`, `config`, `migrate`, `backup`, `restore`,
  `healthcheck`, `openapi` and `version`.
- Sign-in with a password (optionally TOTP) or OIDC single sign-on; API tokens (`ph_`) with per-permission grants;
  an audit log and a change feed.
- The Spotify refresh token is sealed at rest. Health, readiness and Prometheus metrics are on a separate management
  listener.
- Consistent online backups and restore.

### Packaging

- Release archives for Linux, macOS and Windows (amd64 and arm64) with checksums, and a multi-architecture
  container image on `ghcr.io/aurimasniekis/playhead` and `docker.io/aurimasniekis/playhead`.

### Documentation

- A documentation site (VitePress, published to GitHub Pages) built from the guides in `docs/guides`, with the HTTP API
  reference generated from `api/openapi.yaml`, and a rewritten README.
- The release archives include the guides.
- The release workflow pins GoReleaser to an exact version.

[Unreleased]: https://github.com/aurimasniekis/go-playhead/compare/v0.1.9...HEAD
[0.1.9]: https://github.com/aurimasniekis/go-playhead/compare/v0.1.8...v0.1.9
[0.1.8]: https://github.com/aurimasniekis/go-playhead/compare/v0.1.7...v0.1.8
[0.1.7]: https://github.com/aurimasniekis/go-playhead/compare/v0.1.6...v0.1.7
[0.1.6]: https://github.com/aurimasniekis/go-playhead/compare/v0.1.5...v0.1.6
[0.1.5]: https://github.com/aurimasniekis/go-playhead/compare/v0.1.4...v0.1.5
[0.1.4]: https://github.com/aurimasniekis/go-playhead/compare/v0.1.3...v0.1.4
[0.1.3]: https://github.com/aurimasniekis/go-playhead/compare/v0.1.2...v0.1.3
[0.1.2]: https://github.com/aurimasniekis/go-playhead/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/aurimasniekis/go-playhead/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/aurimasniekis/go-playhead/releases/tag/v0.1.0
