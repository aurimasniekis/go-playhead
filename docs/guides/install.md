# Installation

PlayHead is one static binary (`CGO_ENABLED=0`, pure-Go SQLite) with the web UI embedded. It needs a data
directory for its SQLite database and a Spotify developer app ([Spotify app setup](spotify-app.md)). Plan one public
HTTPS address for it: Spotify's redirect URI, web push in the installed app and sign-in from a hosted MCP client all
depend on it. Only a loopback trial may use plain http.

## Binary

Release archives for Linux, macOS and Windows (amd64 and arm64) are attached to each
[GitHub release](https://github.com/aurimasniekis/go-playhead/releases), named
`playhead_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows), with a `checksums.txt` (SHA-256). An archive holds the
`playhead` binary, `LICENSE`, `NOTICE`, `README.md`, `CHANGELOG.md`, `SECURITY.md`, the example configuration files
(`playhead.example.yaml`, `.env.example`) and these guides (`docs/guides/`).

```sh
sha256sum --check --ignore-missing checksums.txt
tar -xzf playhead_<version>_linux_amd64.tar.gz
./playhead version
```

### Build from source

You need Go 1.27, Node 24 or newer and pnpm 11:

```sh
make build          # the web UI, then a static bin/playhead
```

`make build-go` builds only the binary, with whatever web UI is already in `internal/webui/dist`.

## First start

Configuration comes from a YAML file, the environment and `--set` flags ([Configuration](configuration.md)).
Set at least the public URL and the Spotify app:

```sh
cp playhead.example.yaml playhead.yaml       # every key is documented; secrets stay in the environment
export PLAYHEAD_HTTP_PUBLIC_URL=https://playhead.example.com
export PLAYHEAD_SPOTIFY_CLIENT_ID=<client id>
export PLAYHEAD_SPOTIFY_CLIENT_SECRET=<client secret>

playhead config check                            # validate the configuration and exit
playhead admin bootstrap --username admin        # create the first administrator; asks for a password
playhead serve
```

`playhead serve` reads `playhead.yaml` in the working directory when it exists (or the file named by `--config` or
`PLAYHEAD_CONFIG`). It applies pending database migrations at start, listens on `http.listen`
(`127.0.0.1:8080` by default) and serves the management endpoints on `http.management_listen`
(`127.0.0.1:9090`). Open the public URL, sign in, and connect Spotify under **Settings → Spotify**.

`admin bootstrap` refuses when a user exists. Create more users under **Settings → Users**, or reset a password
with `playhead admin set-password --username NAME`.

### The data directory

`database.path` (default `data/playhead.db`, relative to the working directory) decides where everything lives.
Beside the database PlayHead keeps:

| File | What |
|---|---|
| `playhead.db`, `-wal`, `-shm` | The SQLite database and its write-ahead log. |
| `playhead.secret-key` | The key that seals the Spotify refresh token, generated at first start (mode 0600) unless `secrets.key` or `secrets.key_file` is set. |
| `imports/` | Uploaded history exports, until they are imported. |
| `playhead.db.pre-<version>.bak` | A copy written before pending migrations are applied to an existing database ([Upgrading](upgrade.md)). |

Back the directory up with `playhead backup` ([Backup and restore](backup.md)); do not copy the database file of
a running server.

## Docker

Images are published for linux/amd64 and linux/arm64 on both registries with each release:

- `ghcr.io/aurimasniekis/playhead`
- `docker.io/aurimasniekis/playhead`

Tags are the version without the leading v (`0.1.0`) and its minor line (`0.1`). Pin a version. The image is
distroless and runs as user 65532; its entrypoint is `playhead` and its default command is `serve`. It keeps the
database in the `/data` volume (`PLAYHEAD_DATABASE_PATH=/data/playhead.db`), listens on `:8080` and keeps the
management listener on loopback inside the container (`127.0.0.1:9090`), where its health check uses it.

```sh
docker volume create playhead-data

# Once: create the first administrator (the password is asked for).
docker run --rm -it -v playhead-data:/data \
  -e PLAYHEAD_HTTP_PUBLIC_URL=https://playhead.example.com \
  ghcr.io/aurimasniekis/playhead:0.1.0 admin bootstrap --username admin

# Run the server; publish the port on loopback and let the reverse proxy reach it.
docker run -d --name playhead --restart unless-stopped \
  -p 127.0.0.1:8080:8080 -v playhead-data:/data \
  -v "$PWD/secrets:/run/secrets:ro" \
  -e PLAYHEAD_HTTP_PUBLIC_URL=https://playhead.example.com \
  -e PLAYHEAD_SPOTIFY_CLIENT_ID=<client id> \
  -e PLAYHEAD_SPOTIFY_CLIENT_SECRET_FILE=/run/secrets/spotify_client_secret \
  ghcr.io/aurimasniekis/playhead:0.1.0
```

A configuration file can be mounted at `/etc/playhead` and named with `PLAYHEAD_CONFIG`. Secrets belong in files
under `/run/secrets` (the `*_file` keys) or in the environment, never in the image. The container runs as user 65532, so the mounted secrets files must be readable by that user. `make docker` builds the image
from `deploy/Dockerfile` as `ghcr.io/aurimasniekis/playhead:dev`.

## Reverse proxy

Put PlayHead behind a reverse proxy that terminates TLS. Two settings must agree with it:

- `http.public_url` is the address people open, for example `https://playhead.example.com`. Cookies, the CSRF
  origin check and the OAuth issuer use it. A page opened at another address is refused with a message that names
  both.
- `http.trusted_proxies` lists the CIDR ranges of proxies whose `X-Forwarded-For` is trusted for client
  addresses (rate limits, audit log). Leave it empty and PlayHead sees the proxy's address.

A Caddy example, with the proxy on the same host:

```caddyfile
playhead.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

with `PLAYHEAD_HTTP_TRUSTED_PROXIES=127.0.0.1/32`. The live-update stream (`/api/v1/watch`, Server-Sent Events) must not
be buffered by the proxy. Do not expose the management listener: `/metrics`, `/healthz` and `/readyz` are
unauthenticated ([Security](security.md)).

## Running it as a service

On Linux, a systemd unit keeps it running. Adjust the paths and the user:

```ini
[Unit]
Description=PlayHead
After=network-online.target

[Service]
User=playhead
WorkingDirectory=/var/lib/playhead
EnvironmentFile=/etc/playhead/playhead.env
ExecStart=/usr/local/bin/playhead serve
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

where `/etc/playhead/playhead.env` holds `PLAYHEAD_*` lines (`playhead config example --env` prints the full list).
`playhead serve` also reads a `.env` file in its working directory, or the one named by `PLAYHEAD_ENV_FILE`, for
variables not already set in the environment.

## Health and metrics

On the management listener: `/healthz` (liveness), `/readyz` (readiness, including the database) and `/metrics`
(Prometheus, metrics named `playhead_*`). `playhead healthcheck [--url URL]` probes `/readyz`
(default `http://127.0.0.1:9090/readyz`) and exits non-zero when the server is not ready.

## Next

- [Spotify app setup](spotify-app.md)
- [Configuration](configuration.md)
- [Security](security.md)
