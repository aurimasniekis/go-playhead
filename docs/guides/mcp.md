# MCP for assistants

PlayHead is an MCP server. An assistant (Claude, Cursor or any client that speaks MCP) can see what is playing,
control playback, search, manage your library and playlists, and read your history and statistics. It does this
through the same operations and permissions as the web UI, and what it changes is written to the audit log.

![The MCP screen with the server address, the sign-in instructions and the token snippets](../../site/public/screenshots/mcp.png "The MCP screen")

## The endpoint

The MCP server speaks streamable HTTP at `<http.public_url>/api/v1/mcp`. It is on unless `mcp.enabled` is false.
Tools are generated from the API: every operation that is not browser-only is a tool, named after the operation
(`get_playback`, `stats_summary`, `add_to_queue`), classed as **read**, **write** or **destructive** (shown to the
client as tool annotations), and callable only with the permission the operation needs. Arguments are the
operation's path and query parameters plus `body` for the request body. Two resources are readable:
`playhead://now-playing` and `playhead://summary` (a configuration summary without secrets).

The full list, with permissions and descriptions, is the [MCP tool reference](../reference/mcp-tools.md). It is
generated from the code (`playhead mcp tools` prints it), so it always matches the server. Spotify takes a moment to
apply a playback command: the tools say so, and `poll_playback` asks Spotify for the result.

`add_to_queue` checks its own result. Spotify answers a queue add with success once it has accepted the request,
also when the device then drops it (an idle or sleeping device, a track that cannot play in the account's market). So
PlayHead reads the queue back, three times at most within about 2.5 s, and the tool reports `queued` only when
every item was seen there: `{"status": "queued", "items": [{"uri": …, "confirmed": true}]}`, with `seen_as` when Spotify relinked a
track to the version that plays in the account's market. Otherwise it fails with `queue_not_confirmed` (or with
Spotify's own error, such as `spotify_rate_limited`), and `details.items` gives each item's outcome and `reason`:

| Reason | Meaning |
|---|---|
| `no_active_device` | No device is playing; start playback or transfer it to a device. |
| `device_restricted` | The active device accepts no commands from apps. |
| `other_device` | `device_id` named a device other than the one playing. |
| `not_playable` | The track cannot play in the account's market; pick another version (search results carry `playable`). |
| `not_seen` | Spotify accepted the add but the item did not show up: usually an idle device, sometimes only late. |
| `beyond_window` | Not an error: see below. The queue is longer than the 20 items Spotify shows, so the item cannot be seen. |
| `unverified` | The queue could not be read to check (for example while Spotify rate limits PlayHead). |
| `spotify_error`, `not_sent` | Spotify refused this add, or it was not sent because an earlier one failed. |

`add_to_queue` takes an optional `position`: `end` (the default, as above) or `next`, which puts the items in front of
what you queued. Spotify can only append, so `next` clears your queue the way `clear_queue` does (the playing track
stays at its position, a paused player stays paused, the tracker records nothing extra), adds the new items, adds your
old items again in their original order and confirms all of them. The result has `items` (the new ones), `restored`
(the old ones) and `queue`, the queue read back, so the final order is visible. It is refused with
`queue_not_cleared` (`reason` `not_visible`) when you have queued 20 or more items: it skipped nothing and added nothing but
the marker (a copy of the playing track that may still be queued), and `details.not_queued` lists the new items, which were
NOT queued. Any other `queue_not_cleared` (a skip that failed or was not seen, …) also means the new items were NOT queued.
A new track that does not exist or cannot play in the account's market is refused before anything is changed. Once the queue
is cleared every add is tried, whatever happens to the others, so a refused add never leaves the rest out. If one fails the
call fails (`queue_not_confirmed`, or the Spotify error) and `details.not_restored` lists the old items known NOT to be
queued, so add them again, while `details.may_be_queued` lists those that were added but not seen: check `get_queue` first. A 429 or an expired login on an add stops the remaining adds (the queue is then reported in `details.not_restored`), and other Spotify clients can change the queue while a play next runs, so check `get_queue` afterwards. Each skipped item is heard for a moment; see
[Known limits](../../README.md#known-limits).

An item that is not confirmed may still appear later: call `get_queue` before adding it again, so it is not queued
twice.

Spotify's queue shows only the next 20 items, so an add behind a longer queue cannot be seen. When that is all there
is (the device is active and the track can play) the call succeeds with `"status": "accepted_unverified"`: the items
come back with `"confirmed": false` and `"reason": "beyond_window"`. They are probably queued; **do not add them
again**. The window is compared with the last items left out, because adding to a full window pushes them out.

An operation is browser-only when it must not be reachable by an agent: signing in and the second factor, sessions,
tokens, users, connecting or disconnecting Spotify, uploading and deleting history imports, pausing the tracker,
settings, and the OAuth consent. An assistant cannot create tokens, widen its own permissions or reach any of these.

## Connect by signing in

Clients such as Claude and Cursor need only the address:

1. Add a remote MCP server in the client and paste `<http.public_url>/api/v1/mcp`. Nothing else is needed.
2. The client finds the authorization server, registers itself and opens PlayHead in your browser. Sign in if asked.
3. PlayHead shows the app's name and the permissions it asks for. Check them and choose **Allow**.

The app can be given `playback.read`, `playback.control`, `library.read`, `library.write` and `history.read`, never
anything that administers PlayHead, deletes history or needs a recent sign-in. The name the app shows is its own
claim and is marked unverified. Approved apps are listed under **Settings → Connected apps**, where each can be
disconnected at any time.

Under the hood this is OAuth 2.1: authorization code with PKCE (S256 only) for public clients, refresh tokens that
rotate on every use, dynamic client registration (RFC 7591) and client ID metadata documents (an https URL as the
client id), with the metadata documents of RFC 8414 and RFC 9728 at `/.well-known/oauth-authorization-server` and
`/.well-known/oauth-protected-resource`. Its tokens (`pha_…` access, `phr_…` refresh) work on `/api/v1/mcp` only,
never on the rest of the API. Defaults: an access token lives 1 hour, an unused refresh token 30 days, and a connected
app keeps access for 180 days before you must approve it again (`mcp.oauth.*`, see [Configuration](configuration.md)).
`mcp.oauth.enabled: false` leaves only API tokens; `mcp.oauth.dynamic_registration: false` refuses clients that
register themselves and keeps those identified by a client metadata document. The client metadata document is
fetched through a policy that allows public internet addresses only ([Security](security.md)).

**A hosted client** (one that runs on someone else's servers, such as claude.ai) can only reach PlayHead if the public
URL is reachable from the internet over HTTPS. A client on your own machine can use a loopback address. Signing in
from a real MCP client has not been run against PlayHead; the flow is tested end to end with a hand-written client
([Known limits](../../README.md#known-limits)).

## Connect with an API token

For clients that cannot sign in, scripts and headless setups. Create a token under **Settings → API tokens** (or on the
**MCP** screen, **Create token for an assistant**, with the presets *Full access* and *Read only*), choose its
permissions and an optional expiry, and copy it: it is shown once. Send it as a bearer token:

```sh
claude mcp add --transport http playhead https://playhead.example.com/api/v1/mcp \
  --header "Authorization: Bearer ph_<your-token>"
```

The **MCP** screen prints this snippet for Claude Code, a JSON configuration for other clients and the stdio setup,
with the right address filled in. A token never has more permissions than its owner, and acts as its owner, limited
to its grants; a token's effective permissions are its grants intersected with its owner's role at the time of
each call. API tokens (`ph_…`) are not limited to MCP: they work on the whole API.

Without the web UI, create one on the host:

```sh
playhead admin token create --username admin --name "my assistant" --grants playback.read,library.read,history.read --expires 90d
```

The token is printed once on standard output (the details go to standard error). `--root` instead of `--grants` creates
a root token that holds every permission. The owner must be an administrator.

### stdio

For a local agent that starts a command, `playhead mcp stdio` serves MCP on standard input and output and forwards
tool calls to a running PlayHead with the token. The token goes in the environment or a file, never in arguments:

```sh
export PLAYHEAD_ENDPOINT=https://playhead.example.com      # default http://127.0.0.1:8080
export PLAYHEAD_TOKEN=ph_<your-token>                      # or PLAYHEAD_TOKEN_FILE=/path/to/file
playhead mcp stdio
```

## Permissions

| Permission | Lets a token or app |
|---|---|
| `playback.read` | Read the playback state, queue and devices, and read the tracker's health. |
| `playback.control` | Play, pause, skip, seek, set volume, shuffle and repeat, move playback to another device and queue tracks. |
| `library.read` | Read saved tracks and playlists, and search Spotify. |
| `library.write` | Save and remove tracks, create and change playlists. |
| `history.read` | Read plays, statistics and the catalogue of tracks, artists and albums. |
| `history.write` | Import history and delete plays. Not available to connected apps. |
| `audit.read` | Read the audit log. Not available to connected apps. |

`settings.*`, `tokens.manage` and `users.manage` also exist as API-token grants but have no MCP tool. Give each assistant
the fewest permissions it needs: **state-changing calls are audited, but nothing asks for approval first.** An assistant
with `playback.control` can start playing at full volume, and one with `library.write` can remove tracks from your library.
The **destructive** tools (`delete_play`, `remove_from_library`, `remove_playlist_items`) cannot be undone.

## What assistants did

The **MCP** screen lists the changes assistants made, newest first (reads are not logged), and every token that can reach
the server, with a button to revoke it. Revoking works at once. The audit log records every state-changing call with
the channel it came through (`http`, `mcp`, `cli` or `system`); it never contains token values or other secrets.
