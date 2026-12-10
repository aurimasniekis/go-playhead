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

The [event catalog](../contracts/events.md) has every payload as a JSON Schema with its fields. Payloads carry what was
played (track, artists, album), on which device and from which context, so the bus stores them in plain form; they never
contain tokens or other secrets.

Each event has CloudEvents-style headers: an `id` (a ULID, also the idempotency key, reused on every retry), a `type`,
the configured `source`, the `time` (UTC) and the content type `application/json`. The subject never carries a version;
the type does. Fields are only ever added: a breaking change publishes a new type version next to the old one.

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
