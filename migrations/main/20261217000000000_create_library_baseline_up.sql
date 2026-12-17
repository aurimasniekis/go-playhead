-- The library baseline: what PlayHead last saw of the liked songs and the
-- playlists, to find what changed since (library change events). It is not a
-- copy of the library for reading: PlayHead reads the library live. Taken
-- silently on the first check and again after the account is connected anew.
CREATE TABLE library_state (
    id                  INTEGER PRIMARY KEY CHECK (id = 1),
    spotify_user_id     TEXT NOT NULL,
    authorized_at       INTEGER NOT NULL,            -- of the connection the baseline was taken under
    liked_ready         INTEGER NOT NULL DEFAULT 0,  -- 1: the liked songs baseline is taken
    liked_total         INTEGER NOT NULL DEFAULT -1, -- the total Spotify reported at the last read (-1: none); it is not always the number of rows
    playlists_ready     INTEGER NOT NULL DEFAULT 0,  -- 1: the list of playlists is taken
    liked_checked_at    INTEGER,
    playlists_checked_at INTEGER,
    created_at          INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL,
    revision            INTEGER NOT NULL DEFAULT 1
) STRICT;

-- One row per liked track. item is the event description (JSON).
CREATE TABLE library_saved_tracks (
    uri      TEXT PRIMARY KEY,
    added_at TEXT NOT NULL DEFAULT '',                -- as Spotify sends it
    item     TEXT NOT NULL
) STRICT;

-- The account's playlists (owned and followed).
CREATE TABLE library_playlists (
    id            TEXT PRIMARY KEY,                    -- Spotify's playlist id
    uri           TEXT NOT NULL,
    name          TEXT NOT NULL DEFAULT '',
    description   TEXT NOT NULL DEFAULT '',
    owner_id      TEXT NOT NULL DEFAULT '',
    owner_name    TEXT NOT NULL DEFAULT '',
    public        INTEGER,                             -- NULL: Spotify did not say
    collaborative INTEGER NOT NULL DEFAULT 0,
    total         INTEGER NOT NULL DEFAULT -1,
    snapshot_id   TEXT NOT NULL DEFAULT '',            -- of the items baseline
    items_ready   INTEGER NOT NULL DEFAULT 0,          -- 1: the items baseline is taken
    updated_at    INTEGER NOT NULL,
    revision      INTEGER NOT NULL DEFAULT 1
) STRICT;

-- A watched playlist's items as a multiset: how many copies of each URI.
CREATE TABLE library_playlist_items (
    playlist_id TEXT NOT NULL REFERENCES library_playlists(id) ON DELETE CASCADE,
    uri         TEXT NOT NULL,
    copies      INTEGER NOT NULL CHECK (copies > 0),
    item        TEXT NOT NULL,
    revision    INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (playlist_id, uri)
) STRICT;
