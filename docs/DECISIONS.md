# Decisions

The choices that shape PlayHead, and why. They are written down so that a change that goes against one is made on
purpose. The rules for working in the code are in [CONTRIBUTING.md](../CONTRIBUTING.md).

## One binary, one SQLite file

PlayHead tracks one listener. A single static Go binary (no CGO, pure-Go SQLite) with the web UI embedded, and one database
file, is enough for that and easy to run, back up and move. There is no separate queue, cache or search service.
[Backup and restore](guides/backup.md) is a snapshot of one file plus one key.

## One Spotify account per instance

The connected account belongs to the instance, not to a user. Several people can sign in, with a role each, and see and control
the same account. Tracking several accounts would need separate histories, tokens and event streams; it is not built.

## The tracker polls

Spotify's Web API is request and response, so PlayHead asks what is playing: every 5 s while playing, less often while paused or
idle, with the poll before a track ends brought forward. The decision logic is a pure function of the previous state and one poll
(`tracker.Step`), tested without Spotify or a clock; a store commits the plays, the state, the change feed and the events in
one transaction. The cost is that a play shorter than the gap between two polls can be missed and a seek between polls is
estimated; such plays are marked uncertain. Gaps are filled from Spotify's recently played list ([Known limits](../README.md#known-limits)).

## Statistics are computed on demand

Statistics are queries over the plays, bucketed in the configured time zone in Go so that daylight saving changes are right, with
no summary tables to keep in step. That is fast for a personal history of tens of thousands of plays and is simple to keep correct. It has not been
measured at hundreds of thousands.

## Every mutation goes through a service

A write is validate, check `If-Match`, write, audit, change feed and outbox in one transaction. HTTP handlers only translate, and
MCP reaches services through the same HTTP operations. So the web UI, an API token and an assistant get the same validation,
permissions and audit trail, and nothing can change data without leaving a record.

## Every operation has one permission and an MCP class

Each API operation is declared once with one permission and an MCP class (read, write, destructive, or none for browser-only).
Tools are generated from that declaration, and a test fails on an operation without a permission. Auth, uploads, the live
stream, the OAuth consent and connected-app management stay browser-only on purpose: an agent must not be able to widen its own
access.

## Events go through a transactional outbox

An event is written in the same transaction as the change it describes and published after the commit, in order, at least once,
with a stable id. A crash between commit and publish loses nothing, and a rolled-back change publishes nothing. Imported and
recovered plays publish nothing: only what the tracker saw live, so a consumer never sees history replayed as news
([Pulse events](guides/pulse.md)).

## Library changes are found by comparing with a baseline

Spotify has no webhooks, so liked songs and playlist changes made in other Spotify apps can only be found by asking.
PlayHead keeps a baseline in SQLite (the liked songs, the account's playlists and the items of watched playlists, each
with the details an event needs) and compares Spotify's lists with it every `library.interval` (default 5 minutes).

- **Names.** `playhead.library.track_saved.v1` and `track_removed.v1` (one event per track, keyed by the track id),
  `playhead.playlist.created.v1`, `deleted.v1`, `updated.v1` and `items_added.v1`, `items_removed.v1` (keyed by
  the playlist id; one items event per change made through PlayHead, or per playlist and check). `created` also covers
  a followed playlist and `deleted` an unfollowed one, because Spotify's list of playlists does not tell them apart;
  `owned` in the payload does. `updated` lists the `changed` fields with the `previous` values. Subject keys are
  lowercased because Pulse subjects must be; the payload carries the exact URI.
- **Exactly once across both paths.** A change made through PlayHead is published in the transaction that audits it and
  updates the baseline at the same time, so the check finds nothing new. Such a change is marked in flight per list from
  before the write is sent to Spotify until its event is written (or it failed): while it is, the check commits nothing
  for that list (it ends and starts again after), and a read that started before or during it is thrown away and done
  again (a generation counter per list, moved at both ends). So the check never compares Spotify's lists with a baseline
  the change has not reached, and the writer's `+n copies` cannot be added on top of a copy the check already counted.
  Liked songs work the same, so `detected_by` is right too. A playlist created through PlayHead is given its items
  baseline in the same transaction (read back once; its snapshot id is left empty so the next check reads it again),
  so edits made right after are published.
- **No flood.** The baseline is taken silently on the first check and again whenever the connection changes (another
  account, or the same one connected anew, which changes `authorized_at`). Changes made while disconnected are lost on
  purpose: after weeks away they would arrive as a burst of stale news. A playlist's items at the time it appears are
  not sent as `items_added`.
- **Cheap when nothing changed.** The liked songs are listed newest first, so additions are found by reading from the
  top until a known track; if Spotify's total then equals the total it reported at the last full read plus the new
  tracks, nothing was removed (the total is kept, not derived from the rows: Spotify's total can count entries it does
  not list; a read that moved, or went on over a change through PlayHead, keeps no total, so the next check reads the
  whole list). Otherwise the whole list is read, and every track that seems gone is confirmed with Spotify's "contains"
  call before it is published, so a list that moved while it was paged through cannot produce a false removal; a
  `contains` answer shorter than the question is an error (the check ends and tries again later), never a removal.
  A read that is restarted by changes through PlayHead is restarted at most three times, and the silent baseline never
  (it would not finish under a stream of likes): what a read writes is idempotent (a track already inserted or deleted
  is no event) and every removal is confirmed. A read carried on like this may still hold a track that was liked and
  unliked through PlayHead meanwhile (its set of known tracks is older than the baseline), so before it is committed the
  tracks it would add to the baseline are confirmed with `contains` too, and the ones not liked are left out; a change
  during that confirmation confirms again, up to a cap, after which the check ends and the next one tries again. Playlists are skipped while their `snapshot_id` is unchanged; a
  changed one is read whole and, when it spans several pages, its snapshot is checked again so a mixed read is redone.
- **Rate budget.** The check shares the client's background lane: one call per `spotify.background_interval`, held
  for two seconds after each user action and while Spotify is rate limiting. It is a step machine that keeps its progress in memory: a restart
  begins a new check, and the baseline only ever changes from a complete read.
- **Duplicates.** Playlist items are a multiset of URIs; events give a `count` per item. Reordering is no change.
  Spotify removes every copy of a removed item, and the event says how many that were.
- **Times.** `detected_at` is when PlayHead made or found the change; `added_at` is Spotify's time for additions.
  Removals and detail changes have no time at Spotify, which the contract says.
- **Playlists off.** `library.playlists: off` publishes no playlist events, also not for changes made through PlayHead, and
  forgets the playlists baseline: switching it back on takes a new one silently. The same goes for a playlist that stops
  being watched (`owned` after `all`, or no longer owned): its items baseline is dropped.
- **Unreadable playlists.** With `library.playlists: all` a followed playlist can answer its items with 403 or 404. One
  that has no items baseline yet is remembered (in memory) and not asked for again until its snapshot id changes or a
  day passes; one that was readable is asked again at the next check.
- **Subject keys.** Keys are the lowercased ids, so two ids that differ only in case would share a key. Spotify ids are
  base62 and the chance is negligible; the payload carries the exact URI, which consumers should use as the identity.
- **Scopes.** Without `user-library-read` the liked songs are not checked, and without `playlist-read-private` the
  playlists are not; granting a scope means connecting again, which takes a new baseline.
- **Only with events.** The check exists to publish events; it does not run while Pulse is off, and `library.enabled`
  turns it off on its own. Reading the library in the UI and through MCP stays a live call to Spotify.

## Assistants sign in through a narrow OAuth server

MCP clients can connect with an API token, or by signing in to an OAuth 2.1 authorization server inside PlayHead (PKCE, rotating
refresh tokens, dynamic registration, client metadata documents). Its tokens work on the MCP endpoint only and can carry only
playback, library and history-read permissions, never anything that administers PlayHead. Dynamic registration can be turned off
([MCP](guides/mcp.md)).

## Secrets never leave the secret path

The Spotify refresh token is sealed with AES-256-GCM under a key that is not in the database; the Spotify client secret, OIDC
secret and Pulse credentials come from the environment or files. Secrets do not appear in logs, errors, events, metric labels,
audit details, MCP responses or command lines. The one outbound request to an address a user supplies (an OAuth client's metadata
document) goes through one policy ([Security](guides/security.md)).

## Tests are offline

No test uses the network. Spotify is a fake (`internal/spotifytest`, also served by `cmd/fakespotify` for trying PlayHead by hand)
and Pulse is an embedded server (`internal/pulsetest`). What has never run against the real Spotify or a real Pulse is listed
in the README's Known limits and kept honest.

## Generated files are checked, not trusted

The OpenAPI document, the web client's types, the example configuration files, the MCP tool reference and the event catalog are
generated from the code and committed, and a test fails while one is stale. This site's HTTP API page is generated from the
OpenAPI document at build time.
