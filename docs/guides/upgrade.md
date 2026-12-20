# Upgrading

PlayHead is one binary (or one image) and one database. An upgrade replaces the binary and lets the new version migrate the
database when it starts.

## Steps

1. Read the [changelog](../../CHANGELOG.md) for the version you are going to.
2. [Back up](backup.md). The migrations step below also writes a copy, but a backup you took is the one you know about.
3. Stop PlayHead, replace the binary (or pull the new image tag) and start it:

   ```sh
   playhead version                    # the binary you are about to run
   playhead migrate                    # optional: apply pending migrations now and exit
   playhead serve
   ```

   With Docker, pull the new tag, remove the old container and start a new one on the same volume
   ([Installation](install.md#docker)).
4. Check that it is up: `playhead healthcheck` (it probes `/readyz` on the management listener), the sign-in page, and
   **Settings → Spotify**, where the tracker should say it is recording.

The tracker records nothing while PlayHead is stopped. Plays made meanwhile are recovered from Spotify's recently played list
when it starts, within what that list holds ([Known limits](../../README.md#known-limits)).

## What happens to the database

- Migrations are append-only, numbered SQL files built into the binary. `playhead serve` and `playhead migrate` apply the
  pending ones in order, each once. `playhead migrate` prints the schema version it ends at.
- Before applying migrations to an **existing** database, with `database.backup_before_migrate` on (the default), PlayHead
  writes `<database>.pre-<version>.bak`, where the version is the first migration about to run. PlayHead does not delete
  these files; remove old ones yourself.
- A binary **refuses to run against a newer schema** than it knows ("database has migration … unknown to this binary"), so an
  older version cannot damage data written by a newer one.

## Rolling back

Stop PlayHead, put the previous binary or image back, and restore the database from before the upgrade: the
`.pre-<version>.bak` file, or your own backup ([Backup and restore](backup.md)). The repository's `migrations/main` directory
also has a `_down.sql` partner for each migration as a manual rollback script; PlayHead itself never runs them.

## Notes for particular versions

### Paced enrichment

From the release after 0.1.6, the metadata of tracks known only by name (after a history import) is looked up at most
once per `spotify.enrich_interval` (default `30s`) and `spotify.enrich_per_hour` (default `20`) times an hour, so a
large import is completed slowly: about 480 tracks a day, the most played first. Imported plays are listed and counted
from the start; only their album art, artists' pictures and track lengths fill in over the days. `/metrics` shows
how many tracks wait (`playhead_metadata_enrich_backlog`). Raise the two settings only if you know your Spotify app's
quota allows it: going faster is what made Spotify refuse calls for a day ([Decisions](../DECISIONS.md#spotify-rate-limits-hold-one-lane)).

### Rate-limit holds

A rate-limit hold from Spotify now survives a restart, so a restarted PlayHead does not call Spotify before it ends.
If a long hold is no longer wanted, stop PlayHead, run `playhead admin spotify clear-hold` and start it again. A 429 on
a user or agent action holds only the interactive and background lanes; tracking carries on.

## Versions

Versions follow Semantic Versioning, and the changelog lists what changed in each. The API lives under `/api/v1` and event types carry a version: event fields are only added, and a breaking change to an
event publishes a new type version next to the old one ([event catalog](../contracts/events.md)).
