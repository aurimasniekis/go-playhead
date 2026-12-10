# AGENTS.md — working in go-playhead

PlayHead tracks one Spotify account for the long term (what played, when, for how long), lets agents read, search
and control Spotify through an MCP server, and publishes play and playback events to Pulse. One Go binary on SQLite
with an embedded React UI.

**Read first:** `README.md` (setup and "Known limits"), `docs/reference/mcp-tools.md` and `docs/contracts/events.md`.
The stack and structure were adapted from `../orbit`; copy patterns from it, do not import it.

## Ground rules
- Ask before every `git commit`. Never `git push` unless told to in that message.
- Local scope is `~/Projects/m/*` only. Never read elsewhere under `~/Projects`.
- **Truthful status.** Do not claim a capability works without a recorded check. What PlayHead does not do, and what
  was never run against the real Spotify, is listed in `README.md` ("Known limits"); keep that list honest.
- **Every mutation** goes through a service: validate → `If-Match` → write → audit → change feed → outbox, in
  one transaction. HTTP handlers only translate; MCP reaches services through the same HTTP operations.
- **Every API operation** is an `api.Op` with one permission and an MCP class (`MCPRead`, `MCPWrite`,
  `MCPDestructive`), or `MCPNone` when it must stay browser-only (auth, uploads, SSE, the OAuth consent and
  connected-app operations). Tests fail on an operation without a permission.
- **Secrets never leave the secret path.** Not in logs, errors, events, metric labels, audit details, MCP
  responses or argv. This covers Spotify tokens, API tokens, OAuth codes and tokens.
- **Outbound requests to user-supplied addresses** go through `internal/platform/netpolicy` (OAuth client metadata
  documents). Spotify is reached only at the configured base URLs.
- **Offline tests.** No network in tests; Spotify is `internal/spotifytest`, Pulse is `internal/pulsetest`.
- **Not an MVP UI.** No unstyled inputs, no hover-only actions, every screen works at 390 px wide and in the
  installed iOS PWA.

## Layout
- `cmd/playhead`: commands (`serve`, `admin`, `mcp`, `config`, `migrate`, `backup`, `restore`, `healthcheck`,
  `openapi`). `cmd/fakespotify`: a stand-in Spotify for running by hand and for `web/e2e`.
- `internal/app`: wiring. Feature slices are the **explicit ordered `features` list in `wire.go`** (`core`, `spotify`,
  `tracker`, `oauth`); each names the slices it `needs`. No `init()` registration. A slice's `wire` function adds its
  services, its operations (`registrars`), its jobs (fixed interval) and runners (long-lived loops); with a nil `App`
  it only registers operations, for OpenAPI generation.
- `internal/api` (operation registry, errors, middleware), `internal/httpapi` (handlers), `internal/mcp` (tools
  generated from the registry; tool arguments are the path and query parameters plus `body`).
- Spotify: `internal/spotify` (typed client; every path in `endpoints.go`; one 429 gate, three lanes),
  `internal/spotifyconn` (the connected account, sealed refresh token).
- Tracking: `internal/tracker` (pure reducer `Step`, the store that commits plays + state + change feed + events in
  one transaction, the adaptive poller, reconcile with recently played), `internal/catalog` (artists, albums, tracks,
  devices, contexts; enrichment), `internal/plays`, `internal/stats` (computed on demand, bucketed in
  `locale.timezone`), `internal/importer` (extended streaming history).
- Control: `internal/player` (playback, queue, search, library, playlists).
- `internal/oauthsrv`: the OAuth 2.1 authorization server MCP clients sign in through. Its tokens (`pha_`, `phr_`)
  are valid on `/api/v1/mcp` only.
- `internal/auth`, `internal/authapi` (users, sessions, TOTP, OIDC, API tokens `ph_`), `internal/audit`,
  `internal/changes` (SSE feed), `internal/events` (outbox, Pulse), `internal/platform` (`clock`, `ids`, `netpolicy`,
  `ratelimit`, `reqmeta`, `secretbox`), `internal/store`, `internal/config`, `internal/obs`, `internal/ops` (backup).
- Tests: `internal/acceptance` (black-box, `apptest.Start`, fake clock), `web/e2e`.
- `web`: the React UI, built into `internal/webui/dist` and embedded.

## Conventions
- Go 1.27, stdlib first; tests with stdlib `testing`, table-driven `t.Run`, `httptest`, fake clock,
  `apptest.Start`. No testify, cobra, ORM or sqlc. Always pass `-timeout` to `go test`.
- Migrations: append-only `migrations/main/<17-digit timestamp>_<snake>_up.sql`, each with a `_down.sql` partner
  (a manual rollback script; PlayHead itself applies only `_up` files). Tables are `STRICT`; timestamps
  are INTEGER unix milliseconds UTC; mutable rows carry `revision`.
- IDs: prefixed ULIDs from `internal/platform/ids` (prefixes are public contract).
- API: huma operations under `/api/v1`, errors `{"error":{code,message,request_id,details}}`, cursor pagination,
  `ETag`/`If-Match`. huma ignores embedded *unexported* structs: embed exported types or inline the fields.
- Generated files, each drift-tested; never hand-edit: `api/openapi.yaml` and `web/src/lib/api/schema.gen.ts`
  (`make gen`), `playhead.example.yaml` and `.env.example` (`make gen-config`), `docs/reference/mcp-tools.md`
  (`go test ./internal/mcp -update`), `docs/contracts/events.md` (`go test ./internal/app -run Catalog -update`).
- A new config key needs a `desc` tag and validation in `internal/config`; a secret is env or `*_file` only.
- UI: hand-owned components on Radix + Tailwind v4, themed only through semantic tokens in
  `web/src/styles/tokens.css`; TanStack Router (file routes) / Query; lucide icons at `strokeWidth={1.75}`; charts
  are hand-drawn SVG, no chart library. The route tree is regenerated by `vite build`.
- Docs: plain, precise English; every command and config key shown must exist.
- Commits: Conventional Commits.
