# Configuration

PlayHead needs almost no configuration to try out and a short list of settings for a real instance. This page
explains where values come from and the groups of keys. The complete list, with every default and description, is
generated from the code: see [Configuration keys](../../playhead.example.yaml) (the example files) or run
`playhead config env`.

## Where values come from

From highest precedence to lowest:

1. `--set key=value` flags (repeatable) and the shortcuts `--listen`, `--log-level` and `--log-format`.
2. Environment variables named `PLAYHEAD_<UPPER_PATH>` with dots replaced by underscores:
   `http.listen` is `PLAYHEAD_HTTP_LISTEN`, `auth.oidc.client_id` is `PLAYHEAD_AUTH_OIDC_CLIENT_ID`.
3. The YAML file: `--config FILE`, else `PLAYHEAD_CONFIG`, else `playhead.yaml` in the working directory if it
   exists.
4. The built-in defaults.

A `.env` file in the working directory (or the file named by `PLAYHEAD_ENV_FILE`) is read first and sets variables
that are not already in the environment; values are never expanded. `playhead config example` prints the YAML file
and `playhead config example --env` the `.env` file; the same two files are committed as `playhead.example.yaml` and
`.env.example` and checked by a test, so they cannot drift from the code.

```sh
playhead config check      # validate and exit; status 78 when the configuration is invalid
playhead config env        # every variable, its default and its description
```

`config check` reports every problem at once and exits with status 78 when the configuration is invalid. A value
that cannot be right is refused at start, not at first use, for example a `http.public_url` that Spotify would
reject, a session that expires before its idle timeout, or OIDC enabled without an issuer.

## Secrets

A secret is never a YAML key. Give it as an environment variable, or as a file named by the matching `*_file` key:

| Secret | Environment variable | File key |
|---|---|---|
| Spotify client secret | `PLAYHEAD_SPOTIFY_CLIENT_SECRET` | `spotify.client_secret_file` |
| OIDC client secret | `PLAYHEAD_AUTH_OIDC_CLIENT_SECRET` | `auth.oidc.client_secret_file` |
| Key sealing stored secrets | `PLAYHEAD_SECRETS_KEY` | `secrets.key_file` |

The Pulse credentials are a file too (`events.pulse.creds_file`). Secrets never appear in logs, errors, events or
the audit log.

## The keys that matter

### Server

| Key | Default | |
|---|---|---|
| `http.listen` | `127.0.0.1:8080` | The API and web UI. |
| `http.management_listen` | `127.0.0.1:9090` | Unauthenticated `/metrics`, `/healthz`, `/readyz`. Keep it on loopback. Empty serves them on the main listener. |
| `http.public_url` | `http://127.0.0.1:8080` | The address people open. Used for cookies, CSRF origin checks, the Spotify redirect URI and the OAuth issuer. |
| `http.trusted_proxies` | none | CIDR ranges of reverse proxies whose `X-Forwarded-For` is trusted. |
| `database.path` | `data/playhead.db` | The SQLite file; the secret key and uploaded imports live beside it. |
| `locale.timezone` | `Europe/Vilnius` | The IANA time zone that defines days, weekdays and hours in [statistics](statistics.md). **Set it.** |
| `log.level`, `log.format` | `info`, `json` | `debug`, `info`, `warn`, `error`; `json` or `text`. |

### Spotify and tracking

Spotify's rate-limit holds are kept in the database across restarts. To end a hold early, stop PlayHead and run
`playhead admin spotify clear-hold` ([Decisions](../DECISIONS.md#spotify-rate-limits-hold-one-lane)).

| Key | Default | |
|---|---|---|
| `spotify.client_id` and the secret | empty | The Spotify app ([Spotify app setup](spotify-app.md)). Empty disables Spotify. |
| `spotify.background_interval` | `2s` | Shortest time between background Spotify calls (the library check, metadata lookups), `100ms` to `1m`. Playback polling and user actions are not slowed by it. |
| `spotify.enrich_interval` | `30s` | Shortest time between two metadata lookups (tracks, artists and playlists known only by name, such as after a history import), `1s` to `1h`. |
| `spotify.enrich_per_hour` | `20` | Most metadata lookups in any hour (`1` to `3600`). With `enrich_interval` it keeps enrichment well below Spotify's quota, so a large import is completed slowly: about 480 tracks a day. See [Decisions](../DECISIONS.md#spotify-rate-limits-hold-one-lane). |
| `tracker.enabled` | `true` | Poll Spotify and record plays. Off: PlayHead still controls playback and serves what it recorded. |
| `tracker.playing_interval` | `5s` | Poll interval while something plays. |
| `tracker.paused_interval` | `15s` | Poll interval while paused. |
| `tracker.idle_interval` | `30s` | Poll interval while nothing is active; twice as long after ten idle minutes. |
| `tracker.pause_grace` | `15m` | How long a track may stay paused before its play is closed. Resuming later continues the same play. |
| `tracker.min_play` | `30s` | Listening time from which a play counts in play counts. Listening time itself always adds up every play. |
| `stats.min_listened_percent` | `35` | A play shows in the history and counts in every [statistic](statistics.md) only when at least this percentage of the track was listened to. `0` counts every play; the largest value is `100`. Shorter plays are still recorded, published and imported as before, and can be shown with **Show all plays** (`include_all` in the API and MCP). Environment variable `PLAYHEAD_STATS_MIN_LISTENED_PERCENT`. |
| `tracker.record_private` | `false` | Record plays made in a Spotify private session, and incognito rows of an imported history. |
| `tracker.reconcile_interval` | `10m` | How often Spotify's recently played list is compared with the recorded plays to fill gaps. |
| `tracker.observation_retention` | `336h` | How long the log of playback state transitions is kept. The plays themselves are kept forever. |
| `import.max_upload_bytes` | `536870912` | Largest uploaded history export (512 MiB). |
| `library.enabled` | `true` | Watch the liked songs and playlists and publish their changes as [events](pulse.md#library-events). Runs only while `events.pulse.enabled` is true. `false` turns it off: no library calls to Spotify, no library events. |
| `library.interval` | `5m` | How often a check for changes made in other Spotify apps starts (`1m` to `24h`). Changes made through PlayHead are published at once. |
| `library.playlists` | `owned` | Whose playlists' items are compared: `owned` (owned by the account, or collaborative), `all` (also followed playlists), or `off` (no playlist events at all, also for changes made through PlayHead; switching it back on takes a new baseline silently). A followed playlist whose items Spotify refuses (403 or 404) is asked for again only when it changes or after a day. |

### Sign-in

| Key | Default | |
|---|---|---|
| `auth.password_min_bytes` | `12` | Minimum password length in bytes; no composition rules. |
| `auth.password_login` | `true` | Allow password sign-in. When false, OIDC must be enabled and the sign-in page goes straight to the provider. |
| `auth.require_totp` | `false` | Every user must enrol an authenticator app. |
| `auth.session_idle_timeout`, `auth.session_absolute_timeout` | `30m`, `12h` | Inactivity and maximum session lifetime. |
| `auth.reauth_window` | `10m` | How recent a sign-in must be for sensitive actions. |
| `auth.cookie_secure` | `true` | Mark the session cookie Secure. Turn off only for plain-http loopback development. |
| `auth.sign_in_rate_limit`, `auth.sign_in_rate_window` | `5`, `15m` | Password and authenticator attempts per account per window; four times as many per client address. |
| `auth.oidc.*` | disabled | Single sign-on: `enabled`, `issuer`, `client_id`, the secret, `scopes`, `display_name`, `allow_provisioning`. See [Security](security.md#single-sign-on). |

### MCP

| Key | Default | |
|---|---|---|
| `mcp.enabled` | `true` | Serve MCP over streamable HTTP at `/api/v1/mcp`. |
| `mcp.oauth.enabled` | `true` | Let MCP clients connect by signing in, besides API tokens. |
| `mcp.oauth.dynamic_registration` | `true` | Accept client registrations without authentication. Off: only clients that publish a client metadata document can connect. |
| `mcp.oauth.metadata_documents` | `true` | Accept an https URL as a client id and fetch the client's metadata document from it. |
| `mcp.oauth.access_token_ttl`, `refresh_token_ttl`, `grant_ttl` | `1h`, `720h`, `4320h` | Token lifetimes; the grant is how long a connected app keeps access before you must approve it again. |
| `mcp.oauth.max_clients` | `500` | Registered OAuth clients kept; registration is refused beyond it. |

See [MCP](mcp.md).

### Events and secrets

| Key | Default | |
|---|---|---|
| `events.pulse.enabled` | `false` | Publish events to Pulse. Needs `url` (`tls://`, or `nats://` for local testing) and `creds_file`. |
| `events.pulse.source` | `playhead` | The CloudEvents source attribute. |
| `events.pulse.poll_interval`, `max_attempts`, `retention` | `2s`, `20`, `168h` | How often the outbox is checked, attempts before an event is marked failed, how long published rows are kept. |
| `secrets.key` / `secrets.key_file` | generated | A 32-byte key (base64 or hex) that seals the Spotify refresh token. Empty: a key is generated at first start in `playhead.secret-key` beside the database. |

See [Pulse events](pulse.md) and [Security](security.md#secrets-at-rest).
