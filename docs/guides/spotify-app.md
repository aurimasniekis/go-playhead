# Spotify app setup

PlayHead reads and controls Spotify through a Spotify developer app that you create. It acts as the one account that
signs in through that app. Nothing about the app is shared with anyone else.

## Create the app

1. Open the [Spotify developer dashboard](https://developer.spotify.com/dashboard) and create an app. Choose the
   **Web API**.
2. Add the redirect URI `<http.public_url>/api/v1/spotify/callback`, for example
   `https://playhead.example.com/api/v1/spotify/callback`. **Settings → Spotify** shows the exact address with a
   copy button while no app is configured.
3. Copy the client id and the client secret.

Spotify accepts an `https://` redirect URI, or `http://` on a loopback IP literal (`127.0.0.1` or `[::1]`). It does
not accept `http://localhost`. PlayHead checks this at start: with a Spotify app configured and a plain-http
`http.public_url` on any other host, it refuses to start and says why.

## Give PlayHead the app

| Key | Environment variable | |
|---|---|---|
| `spotify.client_id` | `PLAYHEAD_SPOTIFY_CLIENT_ID` | The client id. Empty disables Spotify. |
| `spotify.client_secret` | `PLAYHEAD_SPOTIFY_CLIENT_SECRET` | The client secret. Environment only. |
| `spotify.client_secret_file` | `PLAYHEAD_SPOTIFY_CLIENT_SECRET_FILE` | A file holding the secret, for Docker and systemd secrets. |

The id and the secret go together: setting only one is a configuration error. The secret is never written to the
configuration file, the logs or the database. Restart PlayHead after changing them. `spotify.accounts_base_url` and
`spotify.api_base_url` default to Spotify's own addresses and exist so that [the fake Spotify](try-locally.md) can
stand in; PlayHead reaches Spotify only there.

## Connect the account

Sign in to PlayHead as an administrator, open **Settings → Spotify** and choose **Connect Spotify**. Connecting
needs the `settings.write` permission and a browser session; an API token cannot do it. Spotify asks you to approve
these permissions (its scope names):

| Scope | Used for |
|---|---|
| `user-read-playback-state`, `user-read-currently-playing` | Tracking and the Now playing screen. |
| `user-read-recently-played` | Filling gaps in the history. |
| `user-modify-playback-state` | Play, pause, skip, seek, volume, shuffle, repeat, queue and devices. |
| `user-library-read`, `user-library-modify` | Saved tracks. |
| `playlist-read-private`, `playlist-read-collaborative`, `playlist-modify-private`, `playlist-modify-public` | Playlists. |

PlayHead stores the refresh token sealed with AES-256-GCM, under a key that is not in the database
([Security](security.md#secrets-at-rest)). **Settings → Spotify** shows the account, when it was connected, the
permissions Spotify granted, and the tracker's health: plays recorded, the last check, the last successful check
and failed checks in a row. **Pause tracking** stops recording until you choose **Resume tracking**; PlayHead still
controls playback while tracking is paused.

## Premium, and the 180 days

- **Spotify Premium.** Spotify allows playback control only for Premium accounts. Tracking, statistics and
  everything that only reads work without it. A control command from a free account fails with Spotify's
  `PREMIUM_REQUIRED` answer.
- **180 days.** Spotify stops accepting the saved authorisation 180 days after it was given. The settings page
  shows the date as **Authorisation ends**. When Spotify refuses the saved authorisation, PlayHead shows
  **Reconnect required** and stops polling until you choose **Reconnect Spotify**. Reconnect before the date to avoid
  a gap: gaps are filled from Spotify's recently played list only as far back as its last 50 tracks.
- **Disconnect** forgets the saved authorisation and stops recording. Plays and statistics already recorded are
  kept, and you can connect again at any time. It asks you to confirm your identity again.

## If it does not connect

- Open PlayHead at `http.public_url`. A change made from a page open at another address is refused, and the
  message names both addresses.
- If Spotify reports a problem with the redirect URI, the one in the dashboard differs from
  `<http.public_url>/api/v1/spotify/callback`, even by one character.
- **Settings → Spotify** shows why the tracker is not polling under "Tracking has a problem".
