# The web UI

The web UI is part of the binary: open `http.public_url` in a browser and sign in. It is a React app with one dark
theme. It works at phone width (390 px and up) and installs as an app on a phone or desktop.

![The History page: plays grouped by day, each with its source and listening time](../../site/public/screenshots/history.png "History, with imported plays")

## Screens

The sidebar (a tab bar on a phone, with the rest under **More**) has these screens. A screen is hidden when your
role lacks the permission it needs.

| Screen | What it does |
|---|---|
| **Now playing** | The track playing now with artwork, a seek bar, previous, play or pause, next, shuffle and repeat, a volume slider and a device picker. **Next up** shows the queue and **Recently played** the latest plays, without the short listens (as in the History; turn on **Show all plays** there to see them). Controls need the `playback.control` permission, and Spotify Premium. |
| **History** | Every play, newest first, grouped by day, with the time and how long it was listened to. Search by track, artist or album, and filter by source (live, recovered or imported). Plays listened to for less than `stats.min_listened_percent` of the track (35 % by default) are hidden until you turn on **Show all plays**. Open a play to see the device, where it was played from, how it started and ended, pauses and seeks, and to delete it (`history.write`). |
| **Statistics** | Totals, a timeline, streaks, top tracks, artists, albums and playlists, a weekday-by-hour heatmap, devices and new music, for a period you choose ([Statistics](statistics.md)). Its links to the History keep **Show all plays**. |
| **Search** | Search Spotify for tracks, albums, artists and playlists, with Spotify's filters such as `artist:"Nina Simone"`. Play a result, add a track to the queue or save it to your library. Spotify returns at most 10 results per type. |
| **Playlists** | The playlists of the connected account and their tracks. Create a playlist, play it or one of its tracks, and remove tracks from it (`library.write`). Renaming a playlist and adding tracks are available through the API and MCP. [Filter](#filtering-liked-songs-and-playlists) the list by name or owner, and a playlist's tracks by words, artist and album. |
| **Liked songs** | The tracks you saved in Spotify, newest first. Play them all or start from any track: Spotify has no playlist-style context for saved tracks, so PlayHead sends the loaded tracks as a list, at most 100 from the one you chose. [Filter](#filtering-liked-songs-and-playlists) them by words, artist and album. Needs `library.read` (and `playback.control` to play). |
| **MCP** | Connect an assistant: the server address, ready-made snippets, a token dialog with presets, the tools and what assistants changed ([MCP](mcp.md)). |
| **Settings** | **Profile** (your account, this device, install), **Security** (password, authenticator, sessions, single sign-on), **Spotify** ([Spotify app setup](spotify-app.md)), **Import** ([Import your history](import.md)), **API tokens**, **Connected apps** ([MCP](mcp.md)) and **Users** (administrators). |

![Liked songs: the saved tracks with a play button on each, and the mini player along the bottom](../../site/public/screenshots/liked-songs.png "Liked songs, with the mini player")

### Filtering Liked songs and playlists

Liked songs, a playlist and the list of playlists have a filter box above the list. It narrows the list as you type:

- **Liked songs and a playlist** match every word you type against the title, the artists and the album, ignoring case and accents (`beyonce` finds Beyoncé). The **Artist** and **Album** selects narrow it further; each lists what is left with a count, and the album list only shows the chosen artist's albums. Choosing another artist clears the album.
- **Playlists** match the words against the name and the owner, and an **Owner** select appears when the playlists have more than one.
- A line under the filter says how many are left, for example "2 of 130 tracks". **Clear filters** resets the box and the selects.
- **Play** from a filtered list plays the tracks that are left, in order and at most 100 from the one you chose, and the button at the top reads **Play filtered tracks**. A playlist is played as a list while it is filtered, because Spotify cannot play part of a playlist as its context.
- The filter is kept in the address (`?q=`, `artist=`, `album=`, `owner=`), so a reload, the back button and a bookmarked link keep it. Press `/` on these screens to focus the box.

Spotify serves 50 items at a time and cannot search a library, so the filter covers the *whole* list by reading the
pages you have not opened yet, one request after another, while a filter is set. The reading starts when you pause
typing (not on the first key) and leaves about 150 ms between two requests, so a long read does not crowd the
tracker's own calls to Spotify. A progress bar shows how far it is, the count line announces the result once when it is
over, and Play waits until then. Pages already read stay loaded for the rest of your visit, so a second filter on the
same screen is instant; when you leave, or remove a track from a playlist, only the first page is kept, so coming back
reads one page, and a filter that is still set reads the rest again, paced. The reading stops after 2,000 entries (40
requests), and the screen then says that only the first part is searched. When Spotify says it is rate limiting
PlayHead, the reading waits for the time it asks for and goes on by itself; if a page still fails, or fails for another
reason, the filter shows what it has and offers **Try again**. On a phone the date is left out of a track row, and
below 360 px the duration too, so the title and artist stay readable.

### The mini player

On every screen except Now playing, a compact bar shows what is playing: the cover, title and artist, previous, play or pause and next, and a thin progress line along its top edge. Tap the cover or title to open Now playing. On a phone the bar sits directly above the tab bar; on a wider screen it sits at the bottom of the page, next to the sidebar. It shares the live playback state with Now playing, and it is hidden when nothing is playing, when Spotify is not connected, and without the `playback.read` permission. The transport buttons need `playback.control`.

![Liked songs on a phone, with the mini player above the tab bar](../../site/public/screenshots/phone-liked-songs.png "The mini player above the tab bar")

![Search results for a track, with play, add to queue and save buttons](../../site/public/screenshots/search.png "Search, with a result's actions")

![The Spotify settings page with the connection and the tracker's health](../../site/public/screenshots/settings-spotify.png "Settings → Spotify")

## Keyboard

Press `?` for the list. Sequences are typed one key after the other:

| Keys | Goes to |
|---|---|
| `g` `n` | Now playing |
| `g` `h` | History |
| `g` `t` | Statistics |
| `/` | Search; on Liked songs, Playlists and a playlist it focuses the filter box instead |
| `g` `p` | Playlists |
| `g` `l` | Liked songs |
| `g` `s` | Settings |
| `[` | Collapses or expands the sidebar (desktop) |

## On a phone, and as an installed app

Every screen works at 390 px wide. The sidebar becomes a tab bar with Now playing, History, Statistics, Search and
**More**.

<img src="../../site/public/screenshots/phone-now-playing.png" alt="Now playing in a phone-sized window with the tab bar below" title="Now playing at phone width" width="260">

PlayHead can be installed from the browser's "Install app" menu, or on an iPhone by adding it to the home screen
from Safari. **Settings → Profile** shows whether it is installed. The installed app opens full screen and, when the
network is gone, still opens its shell; the data (playback, history, statistics) always comes from the server, and
nothing under `/api` is cached. When a new version is available the app asks before it updates. The installed app
on iOS has not been tried on a device ([Known limits](../../README.md#known-limits)).

## Live updates

While the app is open it keeps one connection to `/api/v1/watch` (Server-Sent Events) and refreshes what changed,
for example a new play or an import that finished. The status at the bottom of the sidebar shows whether it is
connected. Behind a reverse proxy the stream must not be buffered ([Installation](install.md#reverse-proxy)).
