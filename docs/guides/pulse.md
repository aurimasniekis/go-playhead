# Pulse events

PlayHead publishes what it sees to Pulse, an event bus on NATS JetStream,
so other systems can react: a lights scene when a track starts, a log of what played, a scrobbler. It only
publishes; it subscribes to nothing. Events are off until you enable them.

## Turn it on

| Key | Meaning |
|---|---|
| `events.pulse.enabled` | Publish events. Default `false`. |
| `events.pulse.url` | The Pulse NATS address: `tls://host:port`, or `nats://` for local testing. |
| `events.pulse.creds_file` | A NATS `.creds` file allowed to publish `evt.playhead.>`. Required. |
| `events.pulse.ca_file` | An optional CA bundle for the TLS connection. |
| `events.pulse.source` | The CloudEvents source attribute. Default `playhead`. |
| `events.pulse.poll_interval` | How often the outbox is checked. Default `2s`. |
| `events.pulse.max_attempts` | Attempts before an event is marked failed. Default `20`. |
| `events.pulse.retention` | How long published outbox rows are kept. Default `168h` (7 days). |

The credentials are a file; they never go in the configuration file or the environment as text and are not logged.
PlayHead connects when the first event is due and reconnects by itself after a network failure.

## The events

| Type | Subject | Sent when |
|---|---|---|
| `playhead.track.started.v1` | `evt.playhead.track.started.<play id>` | The tracker sees a track or episode start playing. |
| `playhead.track.finished.v1` | `evt.playhead.track.finished.<play id>` | A play ends: the track ran out, another started, the player stopped, a pause outlasted `tracker.pause_grace`, or the tracker lost sight of the player. |
| `playhead.playback.paused.v1` | `evt.playhead.playback.paused.<play id>` | Playback is paused. |
| `playhead.playback.resumed.v1` | `evt.playhead.playback.resumed.<play id>` | Playback continues after a pause, also when the pause was long enough to finish the play. |
| `playhead.playback.stopped.v1` | `evt.playhead.playback.stopped.<play id>` | The player goes idle: nothing is loaded any more. The `<play id>` part is left out when there was no last play. |
| `playhead.device.changed.v1` | `evt.playhead.device.changed.<device id>` | Playback moves to another Spotify device. |
| `playhead.library.track_saved.v1` | `evt.playhead.library.track_saved.<track id>` | A track is added to the liked songs. |
| `playhead.library.track_removed.v1` | `evt.playhead.library.track_removed.<track id>` | A track is removed from the liked songs. |
| `playhead.playlist.created.v1` | `evt.playhead.playlist.created.<playlist id>` | A playlist appears in the account's playlists: created, or followed (`owned` tells which). |
| `playhead.playlist.deleted.v1` | `evt.playhead.playlist.deleted.<playlist id>` | A playlist leaves the account's playlists: deleted or unfollowed. |
| `playhead.playlist.updated.v1` | `evt.playhead.playlist.updated.<playlist id>` | A playlist's name, description, public or collaborative flag changes; `changed` names the fields, `previous` has the old values. |
| `playhead.playlist.items_added.v1` | `evt.playhead.playlist.items_added.<playlist id>` | Tracks or episodes are added to a watched playlist. |
| `playhead.playlist.items_removed.v1` | `evt.playhead.playlist.items_removed.<playlist id>` | Tracks or episodes are removed from a watched playlist. |

Track and playlist ids in subjects are Spotify's ids in lowercase (Pulse subjects are lowercase); Spotify ids are case
sensitive, so identify the object by the `uri` in the payload.

The [event catalog](../contracts/events.md) has every payload as a JSON Schema with its fields. Payloads carry what was
played (track, artists, album), on which device and from which context, so the bus stores them in plain form; they never
contain tokens or other secrets.

Each event has CloudEvents-style headers: an `id` (a ULID, also the idempotency key, reused on every retry), a `type`,
the configured `source`, the `time` (UTC) and the content type `application/json`. The subject never carries a version;
the type does. Fields are only ever added: a breaking change publishes a new type version next to the old one.

## Library events

Spotify sends no notifications, so PlayHead keeps a baseline of the liked songs and the playlists (what it last saw)
in its database and compares Spotify's lists with it. Set `library.enabled: false` to turn this off; it never runs
while `events.pulse.enabled` is false.

- **Changes made through PlayHead** (the web UI, the API, MCP tools such as `save_to_library` or `add_playlist_items`)
  are published at once with `detected_by: "playhead"`. They update the baseline in the same transaction, so the
  check never publishes them again. When PlayHead cannot describe one at once (a read back failed, or the playlist moved
  meanwhile), it starts a check, which publishes it with `detected_by: "poll"`.
- **Changes made elsewhere** are found by a check that starts every `library.interval` (default 5 minutes) and are
  published with `detected_by: "poll"`. `detected_at` is when PlayHead found the change, which can be up to the
  interval (plus the time a check takes) after it happened. `added_at` is Spotify's own time for an added track or
  item. A removal has no time at Spotify; `detected_at` is the only time there is.
- **No flood.** The first check publishes nothing: it only takes the baseline. The same happens after the account is
  connected again (or another account is connected): changes made while it was disconnected are not published.
  A playlist that appears is published as `playlist.created`, but the items it already has are not sent as
  `items_added`.
- **Playlists.** `library.playlists` says whose playlists' items are compared: `owned` (default: owned by the
  account, or collaborative), `all` (also followed playlists, whose owners may change them often), or `off`. Created,
  deleted and updated events cover every playlist in the account's list unless it is `off`. A playlist's items are
  read only when its `snapshot_id` changed. Items are compared as a multiset: a playlist can hold the same track
  more than once, and each entry's `count` says how many copies were added or removed. Moving items publishes
  nothing. Removing an item through PlayHead removes every copy, as Spotify does.
- **Not reported:** a change undone before the next check, the order of the liked songs (re-liking a liked track),
  cover images (Spotify's generated covers change with the first tracks), and saved albums, shows and episodes.
- **Budget.** The check makes at most one call per `spotify.background_interval` (default 2 s) on the background
  lane: it waits for two seconds after each user action and while Spotify is rate limiting, and never delays
  playback polling or user actions. A check with nothing changed costs one call for the liked songs plus one per 50
  playlists. When the liked songs' count does not add up, the whole list is read, 50 tracks per call, and each track
  that seems to be gone is confirmed (40 per call) before it is published as removed. A changed playlist is read
  whole, 50 items per call, with one more call to confirm its snapshot when it spans several pages.

## What gets published, and when

- **Transactional outbox.** An event is written in the same database transaction as the play or state change it
  describes, and published after the commit by a background publisher. No event exists for a change that was rolled
  back, and none is lost if PlayHead stops between the commit and the publish.
- **In order, at least once.** Events are published in commit order. While the oldest unpublished event waits to be
  retried, later ones wait for it; an event that exhausts `events.pulse.max_attempts` is marked failed and skipped. A retry
  reuses the event id, so the bus stores a repeated id once within its de-duplication window. A consumer should still be
  idempotent on the id.
- **Only what was seen live.** Imported history and plays recovered from Spotify's recently played list publish nothing.
  Private sessions are not recorded and publish nothing unless `tracker.record_private` is set.
- **Watching it.** `/metrics` has `playhead_events_published_total` (by outcome), `playhead_events_pending` and
  `playhead_events_failed`; alert on pending that keeps growing and on failed above zero.

Publishing to a real Pulse server has not been run; the outbox and the event contents are tested
([Known limits](../../README.md#known-limits)).
