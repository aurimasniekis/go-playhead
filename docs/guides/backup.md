# Backup and restore

Everything PlayHead keeps is in one SQLite database, plus the key that seals the Spotify refresh token. `playhead backup`
takes a consistent snapshot while the server runs, and `playhead restore` puts one back.

## Back up

```sh
playhead backup /backups/playhead-2026-12-10.db
```

The command uses the same configuration as the server (`--config`, `PLAYHEAD_*`, `--set`), so it finds the database at
`database.path`. It writes:

| File | What |
|---|---|
| `<file>` | A snapshot of the database (SQLite `VACUUM INTO`), consistent while the server is running. The file must not exist yet. |
| `<file>.json` | A manifest: the format, the time, the server version, the schema version, the size and the SHA-256 of the snapshot. |
| `<file>.secret-key` | A copy of the generated key (`playhead.secret-key` beside the database). Left out when the key comes from `secrets.key` or `secrets.key_file`: then the command says so, and you back that key up where it lives. |

It prints the checksum and what it did with the key. Keep the three files together, and as private as the database: the key
and the database together can read the Spotify token ([Security](security.md#secrets-at-rest)). Backups are not encrypted.
Without the key a restored database still holds every play and statistic; only the Spotify connection must be made again
(**Settings → Spotify → Connect Spotify**).

What a backup does not contain: history exports uploaded but not yet imported (`imports/` beside the database; the plays
already imported are in the database), and the configuration file and environment, which you keep yourself.

In Docker, run it in a container that mounts the same volume and a folder for the output. The container runs as user
65532, so that folder must be writable by it:

```sh
docker run --rm -v playhead-data:/data -v "$PWD/backups:/backups" \
  ghcr.io/aurimasniekis/playhead:0.1.0 backup /backups/playhead.db
```

A cron job or timer that calls `playhead backup` with a dated file name, and a step that deletes old files, is the whole
scheduler.

## Restore

Stop the server first: restore refuses to replace a database another process has open.

```sh
playhead restore /backups/playhead-2026-12-10.db
```

Restore verifies the snapshot (the checksum against its manifest, then SQLite's integrity check), moves the current database
and its write-ahead log aside as `<database>.replaced-<timestamp>`, and installs the backup. When the backup carries a
generated key it also installs that beside the database, moving the current key aside the same way. **Nothing is deleted.**
It prints what it moved and any notes, for example that the backed-up server took its key from `secrets.key` and you must
configure the same key. Then start the server: pending migrations from a newer version are applied at start
([Upgrading](upgrade.md)).

## Rehearse it

A backup you have never restored is a guess. On another machine or in another directory, restore a copy and start PlayHead
on it, with `--set database.path=…` and a different `--listen`, and look at **History**.
