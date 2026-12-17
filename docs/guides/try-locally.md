# Try it locally

You can run PlayHead without a Spotify account. `cmd/fakespotify` is a stand-in for Spotify's accounts service and
Web API: it has eight short tracks that play in real time, two devices, and approves the connection at once. It
keeps everything in memory and has no cover art, so covers show a placeholder. These steps build PlayHead from the
source tree.

## Requirements

- Go 1.27
- Node 24 or newer and pnpm 11, to build the web UI

## 1. Build

```sh
make build          # builds the web UI, then bin/playhead
```

## 2. Start the fake Spotify

In a second terminal:

```sh
go run ./cmd/fakespotify -listen 127.0.0.1:9099
```

`-listen` defaults to `127.0.0.1:9099`. Add `-free` to act as a free account: control commands then answer
`PREMIUM_REQUIRED`, as Spotify does without Premium. Add `-library 130` to like that many extra tracks by five artists
and to fill the account with 59 playlists (one of 130 tracks), which is enough to try the filters on lists longer than one page of 50.

Three flags reproduce queue adds that Spotify accepts without queueing anything, to see how `add_to_queue` reports
them: `-drop-queue` answers every queue add with success and drops it, as Spotify does for an idle or sleeping device;
`-queue-lag 2` shows queued items only from the third read of the queue on, as Spotify shows them late; and
`-market-remixes` adds "Harbour Lights (Night Remix)" (`spotify:track:X01`), which cannot play in the account's
market, and "Slow Tide (Club Remix)" (`spotify:track:X02`), which Spotify relinks to another version.

## 3. Create an administrator and start PlayHead

These settings point PlayHead at the fake. They use a throwaway data directory and a plain-http loopback address, so
the session cookie must not be marked Secure:

```sh
export PLAYHEAD_SPOTIFY_CLIENT_ID=fake-client-id
export PLAYHEAD_SPOTIFY_CLIENT_SECRET=fake-client-secret
export PLAYHEAD_SPOTIFY_ACCOUNTS_BASE_URL=http://127.0.0.1:9099
export PLAYHEAD_SPOTIFY_API_BASE_URL=http://127.0.0.1:9099/v1
export PLAYHEAD_HTTP_PUBLIC_URL=http://127.0.0.1:8080
export PLAYHEAD_AUTH_COOKIE_SECURE=false
export PLAYHEAD_DATABASE_PATH=.data-demo/playhead.db

bin/playhead admin bootstrap --username admin    # asks for a password twice
bin/playhead serve
```

`admin bootstrap` creates the first administrator and refuses when a user exists. The password can also come from
`PLAYHEAD_ADMIN_PASSWORD` or standard input. The fake's client id and secret are public values: they are not
Spotify credentials.

## 4. Sign in and connect

Open <http://127.0.0.1:8080>, sign in as `admin`, then open **Settings → Spotify** and choose **Connect Spotify**.
The fake approves at once and sends you back. PlayHead now records what the fake plays.

![The Spotify settings page: the connected account, its permissions and the tracker's health](../../site/public/screenshots/settings-spotify.png "Settings → Spotify, connected to the fake")

## 5. Look around

- **Now playing** shows the track, with play and pause, previous and next, shuffle, repeat, a seek bar, a volume
  slider and a device picker (the fake offers *Living room* and *Phone*). The control buttons act on the fake.
- **History** lists each play as the tracker closes it. Tracks are short, so plays accumulate within minutes.
- **Statistics** is sparse at first. To fill it, [import a streaming history](import.md): the fake has no export of
  its own, but any file in Spotify's format works, and rows are imported with the names they carry.
- Open **MCP** to create a token and point an assistant at `http://127.0.0.1:8080/api/v1/mcp` ([MCP](mcp.md)).

Stop PlayHead and the fake with Ctrl-C. Delete `.data-demo/` to start again. Keep this setup on a loopback address
and use it only for trying PlayHead out: the fake's identity is public and it never talks to Spotify.

## Next

- [Installation](install.md) sets up an instance for real data.
- [Spotify app setup](spotify-app.md) registers the app a real account connects through.
