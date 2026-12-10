# Import your history

PlayHead can only record what it sees while it runs. Spotify's **extended streaming history** goes back years, and
importing it makes the statistics reach back before PlayHead started.

![The Import page: how to request the export, the upload area and an import that finished](../../site/public/screenshots/settings-import.png "Settings → Import after an upload")

## Get the export

1. On Spotify's website, open **Account**, then **Privacy settings**.
2. Under **Download your data**, tick **Extended streaming history** and request it. Spotify can take days to weeks
   to send it.
3. Download the zip from Spotify's email.

The shorter "account data" export does not carry track identifiers and cannot be imported: PlayHead refuses it and
says which export to request instead.

## Upload it

Open **Settings → Import**, then drop the zip on the page or choose it. The zip need not be unpacked. A single
`Streaming_History_Audio_*.json` file works too (the older `endsong*.json` files as well). Uploading needs the
`history.write` permission. It is a browser route, not an MCP tool, because the body is a large binary stream.

The file is read once to check its format and count its rows, then queued. PlayHead imports in the background in
chunks, and a restart continues where it stopped. The page shows the progress and, when the import is done, how many
plays were added. The size limit is `import.max_upload_bytes` (512 MiB by default).

## What is imported

Each row of the export is one stream. A row becomes a play when it names a Spotify track or episode, was played for
at least one second, and was not made in a private session. Rows that do not qualify are counted as skipped.

| Outcome | When |
|---|---|
| **Added** | A new play: it starts at the row's end time minus the time played. |
| **Merged** | The row matches a play PlayHead recorded itself: the same track, within a minute. The play keeps its details and takes Spotify's own count of the listening time, and its sources now include *imported*. |
| **Duplicate** | The row was imported before. Uploading the same file twice is refused; overlapping files do not double-count. |
| **Skipped** | No track or episode, shorter than a second, or a private session (unless `tracker.record_private` is set). |

What is kept: the time, the time played, the track, the reason the play started and ended, shuffle, whether it was
skipped, the platform and the connection country. **IP addresses and user names in the export are never read into the
database.** Tracks PlayHead has not seen get a placeholder with the names from the export; the enrichment job
completes them from Spotify later. Imported plays produce no [events](pulse.md).

## Manage imports

**Settings → Import** lists every import with its status (queued, running, done, failed or cancelled), the date range
it covers and its counts. A queued or running import can be **cancelled**: the plays it already added stay. **Delete**
removes the import and the plays that came only from it; plays PlayHead also recorded itself are kept and lose the
import's details. Deleting asks you to confirm your identity again.

The uploaded file is removed when the import ends. `playhead backup` does not include files waiting in `imports/`;
the plays already imported are in the database ([Backup and restore](backup.md)).
