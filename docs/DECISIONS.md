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
