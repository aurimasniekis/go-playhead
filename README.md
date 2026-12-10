# PlayHead

PlayHead keeps a long-term record of what one Spotify account plays, lets you and your AI assistants see, search and
control Spotify, and publishes what happens as events.

- **Tracking.** Polls Spotify's playback state and records every play in SQLite: track, start, end, time actually
  listened, device, context, whether it was skipped. Fills gaps from Spotify's recently-played list and imports the
  extended streaming history export.
- **Statistics.** Listening time, top tracks, artists, albums and playlists, a timeline, a weekday-by-hour heatmap,
  streaks, discoveries, breakdowns by device and source.
- **Control.** Play, pause, skip, seek, volume, shuffle, repeat, devices, queue, search, saved tracks, playlists.
- **MCP server.** Every one of those is an MCP tool (`docs/reference/mcp-tools.md`). Agents connect with an API
  token, or by signing in (OAuth 2.1) and being approved in the browser.
- **Events.** Track started and finished, playback paused, resumed and stopped, device changed, published to Pulse
  (NATS JetStream) through a transactional outbox (`docs/contracts/events.md`).
- **Web UI.** Now playing with controls, history, statistics, search, playlists, settings; installable as a PWA.

One Go binary, one SQLite file. One Spotify account per instance; users sign in with a password (optionally with
TOTP) or through OIDC single sign-on.

## Run it

```sh
make build                      # builds the web UI and bin/playhead
export PLAYHEAD_HTTP_PUBLIC_URL=http://127.0.0.1:8080
export PLAYHEAD_SPOTIFY_CLIENT_ID=…
export PLAYHEAD_SPOTIFY_CLIENT_SECRET=…
bin/playhead admin bootstrap --username admin    # asks for a password
bin/playhead serve
```

Open the public URL, sign in, and connect Spotify under **Settings → Spotify**.

`playhead config env` lists every setting with its default; `playhead.example.yaml` and `.env.example` are the same
list as files. Settings come from a YAML file (`--config`), the environment (`PLAYHEAD_…`) and `--set key=value`.
Secrets are read from the environment or from a `*_file` setting only.

### The Spotify app

Create an app at <https://developer.spotify.com/dashboard> with the Web API, and register the redirect URI
`<http.public_url>/api/v1/spotify/callback`. Spotify accepts `https://…` or `http://127.0.0.1:<port>` there, not
`http://localhost`; PlayHead refuses to start with a public URL Spotify would reject. Controlling playback needs
Spotify Premium; tracking and statistics do not.

Spotify ends an authorisation 180 days after it was given. PlayHead then shows "Reconnect" under Settings → Spotify
and stops polling until you do.

### Without a Spotify account

`cmd/fakespotify` is a stand-in for Spotify with a few tracks that play in real time:

```sh
go run ./cmd/fakespotify -listen 127.0.0.1:9099
PLAYHEAD_SPOTIFY_CLIENT_ID=fake-client-id PLAYHEAD_SPOTIFY_CLIENT_SECRET=fake-client-secret \
PLAYHEAD_SPOTIFY_ACCOUNTS_BASE_URL=http://127.0.0.1:9099 PLAYHEAD_SPOTIFY_API_BASE_URL=http://127.0.0.1:9099/v1 \
PLAYHEAD_HTTP_PUBLIC_URL=http://127.0.0.1:8080 PLAYHEAD_AUTH_COOKIE_SECURE=false bin/playhead serve
```

It has no artwork: covers show the placeholder.

### Single sign-on

Set `auth.oidc.enabled`, `auth.oidc.issuer`, `auth.oidc.client_id` and `PLAYHEAD_AUTH_OIDC_CLIENT_SECRET`, and register
`<http.public_url>/api/v1/auth/oidc/callback` with the provider. An identity signs in once it is linked to a user
(Settings → Security), or at first sight with `auth.oidc.allow_provisioning`. With `auth.password_login: false` the
sign-in page goes straight to the provider.

### Events

Set `events.pulse.enabled`, `events.pulse.url` and `events.pulse.creds_file` (a NATS `.creds` file allowed to publish
`evt.playhead.>`). Events are written in the same transaction as the play they describe and delivered at least once.
Imported and reconciled plays publish nothing: only what the tracker saw live does.

## Connect an AI assistant

The MCP endpoint is `<http.public_url>/api/v1/mcp` (streamable HTTP).

- **By signing in.** Give the client only that address. It discovers the authorization server, opens your browser,
  and you approve the permissions it may have. Approved apps are listed, and can be disconnected, under
  **Settings → Connected apps**. An app can be given `playback.read`, `playback.control`, `library.read`,
  `library.write` and `history.read`, never anything that administers PlayHead. A hosted client (one that runs on
  someone else's server) can only reach PlayHead if the public URL is reachable from there over HTTPS.
- **With an API token.** Create one under **Settings → API tokens** and send it as `Authorization: Bearer ph_…`.
  For clients that only speak stdio: `PLAYHEAD_TOKEN=ph_… playhead mcp stdio --endpoint <http.public_url>`
  (see `playhead mcp --help`).

`mcp.oauth.enabled: false` leaves only tokens. `mcp.oauth.dynamic_registration: false` refuses clients that register
themselves and leaves those identified by a client metadata document.

## Import your history

Request the **extended streaming history** from Spotify's privacy page (it takes days to weeks to arrive) and upload
the zip, or its `Streaming_History_Audio_*.json` files, under **Settings → Import**. Rows that match a play PlayHead
recorded itself (same track, start within a minute) are merged, not duplicated; importing the same file twice does
nothing. IP addresses and user names in the export are never read into the database. The short "account data" export
does not carry enough to import and is refused with a message.

## Operations

- `playhead backup <file>` writes a consistent snapshot while the server runs; `playhead restore <file>` puts it back
  (server stopped). The key that seals the Spotify refresh token is written next to the backup as
  `<file>.secret-key` unless `secrets.key` is set; without it a restored database must reconnect Spotify.
- `/healthz`, `/readyz` and `/metrics` (Prometheus, `playhead_*`) are on `http.management_listen`.
- `deploy/Dockerfile` builds a container that keeps its data in `/data`.

## Development

```sh
make check      # vet, lint, race tests, typecheck, web tests
make gen        # regenerate the OpenAPI document, the web client types and the example config
```

Tests run offline against `internal/spotifytest`. See `AGENTS.md` for the layout and the rules.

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

By design or by Spotify's limits:

- One Spotify account per instance.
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
