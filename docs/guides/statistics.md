# Statistics

Statistics are computed on demand from the recorded plays, in the time zone set by `locale.timezone`. Days, weeks
and hours are cut in that zone, so a play at 23:30 local time belongs to that day and to the 23:00 hour, and a daylight
saving change is handled by the time zone rules. Nothing is cached or summarised in advance: the history of one
listener is small enough for this ([Known limits](../../README.md#known-limits) says how far it has been measured).

![The Statistics page: totals, listening over time, and streaks for the last 90 days](../../site/public/screenshots/statistics.png "Statistics, last 90 days, on imported sample data")

## Choosing a period

The period selector on **Statistics** (and the `period` parameter of the API and the MCP tools) offers:

| Period | Covers |
|---|---|
| `7d`, `30d`, `90d`, `365d` | The last 7, 30, 90 or 365 days ending now. `7d` is today and the six days before it. |
| `today` | Since midnight. |
| `this_week` | Since Monday. |
| `this_month`, `this_year` | Since the first of the month or year. |
| `all` | Everything recorded (the default for the API). |

The API also takes explicit `from` and `to` (RFC 3339; `to` is exclusive), which override the period. The page keeps
the period in the address (`/stats?period=90d`), so a view can be shared.

## Which plays count

A play only counts when it was listened to for at least `stats.min_listened_percent` of the track (35 % by default). A
song skipped after 20 s of a 4-minute track is still **recorded**, and still published to Pulse, but it is left out of
the **History** and of every figure on this page: listening time, plays, tracks, artists, albums, the top lists,
the timeline, the heatmap, streaks, the breakdowns and what is new. The track, artist and album details count the same
way. A play counts when `listened × 100 ≥ percent × track length`, so exactly 35 % counts and one millisecond less does not.
A play also counts, whatever its share, when:

- the track's length is not known (the length recorded with the play is 0), as there is nothing to take a share of;
- its listening time is an estimate (marked **Estimated**, as for plays recovered from Spotify's recently played list);
- it is still playing: the open play is not final yet.

Imported plays use Spotify's own listening time, so the rule applies to them once the track's length is known. An
imported track starts as a name-only entry with no length, so its plays count at first; when the metadata job
(`metadata.enrich`) fills in the track, it also fills in the length of every play of it, and the rule applies from then
on. The same is done once, when upgrading, for plays already stored. Only a track Spotify no longer has keeps a
length of 0, so its imported plays always count.

**Show all plays** on **History** and on **Statistics** (`?all=1` in the address) turns the rule off for that view;
short plays then show in the history with a dashed edge and a **Short listen** badge. The API and the MCP tools take
`include_all=true` on `list_plays`, `get_track`, `get_artist`, `get_album` and every `stats_*` tool, and each play
carries `short` (true for a short listen; not the `counted` of the Pulse events, which is about `tracker.min_play`). Setting `stats.min_listened_percent` to `0` turns the rule off everywhere.

Both this rule and `tracker.min_play` apply: among the plays that count, **Plays** and the counts of different
tracks still need `tracker.min_play` of listening, as described below.

## What it shows

**Totals** for the period:

- **Listening time** adds up every play, short ones included. **Plays** counts those listened to for at least
  `tracker.min_play` (30 s by default).
- **Tracks**, **Artists** and **Albums** count the different ones played, counting only plays of at least `tracker.min_play`.
- **Skip rate** is the plays cut short by another track divided by all plays that were started, however short.
- **Active days** are days with at least one play; **Daily average** is the listening time per day of the period.
- **New tracks** and **New artists** were heard for the first time in the period.

**Listening over time** has one bar per day, week, month or year, whichever gives a readable number of steps (the API
accepts `bucket`). Weeks start on Monday. Hover or tap a bar to read it; the chart also works with the arrow keys and
has a table version for screen readers.

**Streaks** are runs of consecutive days with a play: the current streak (ending today or yesterday), the longest one
with its dates, and the busiest day.

**Top music** ranks tracks, artists, albums or contexts (the playlists, albums and artists playback was started
from), by plays, listening time or skips. A play counts for every artist credited on the track.

**When you listen** is a weekday-by-hour heatmap: Monday to Sunday, 00:00 to 23:00, by the hour each play started in.

**Where you listen** shows the share of listening time by device and by what playback was started from (playlist,
album, artist, show or nothing).

**New this period** lists the artists and tracks heard for the first time, with their plays since.

The API and the MCP tools offer more splits than the page: `stats_breakdown` groups by device, device type, context
type, item kind (track or episode), source (`live`, `recent`, `import`) or platform.

## From the API and MCP

Each of these is a read-only operation that needs the `history.read` permission and is also an MCP tool:

| Operation | MCP tool |
|---|---|
| `GET /api/v1/stats/summary` | `stats_summary` |
| `GET /api/v1/stats/timeline` | `stats_timeline` |
| `GET /api/v1/stats/top` | `stats_top` |
| `GET /api/v1/stats/heatmap` | `stats_heatmap` |
| `GET /api/v1/stats/streaks` | `stats_streaks` |
| `GET /api/v1/stats/breakdown` | `stats_breakdown` |
| `GET /api/v1/stats/discovery` | `stats_discovery` |

An assistant can also look at single plays, tracks, artists and albums (`list_plays`, `get_play`, `get_track`,
`get_artist`, `get_album`). The [HTTP API reference](../../api/openapi.yaml) lists every operation; the
[MCP tool reference](../reference/mcp-tools.md) describes every tool.

## What affects the numbers

- **Private sessions** are not recorded unless `tracker.record_private` is set, so they are absent.
- **Recovered plays** (filled in from Spotify's recently played list after downtime) have no device and an
  estimated listening time. **Uncertain** plays are estimates too.
- **Imported plays** use Spotify's own listening time and carry the platform and country of the export, but no
  device or context.
- **Deleting a play** (**History**, open a play, **Delete play**) removes it from the history and the statistics. It
  cannot be undone, and needs the `history.write` permission.
