-- The catalogue of everything that was ever played, and the plays themselves.
-- Catalogue rows are created from what Spotify sends with the playback state
-- (metadata_state 'full') or from names in an imported history ('stub', to be
-- enriched later). 'gone' marks rows Spotify no longer knows.

CREATE TABLE artists (
    id                TEXT PRIMARY KEY,
    spotify_uri       TEXT NOT NULL UNIQUE,
    spotify_id        TEXT NOT NULL DEFAULT '',
    name              TEXT NOT NULL,
    image_url         TEXT NOT NULL DEFAULT '',
    genres            TEXT NOT NULL DEFAULT '[]',        -- JSON array
    first_played_at   INTEGER,
    metadata_state    TEXT NOT NULL DEFAULT 'stub' CHECK (metadata_state IN ('full', 'stub', 'gone')),
    metadata_at       INTEGER,
    metadata_attempts INTEGER NOT NULL DEFAULT 0,
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL
) STRICT;
CREATE INDEX artists_metadata ON artists(metadata_state, metadata_attempts);
CREATE INDEX artists_name ON artists(name COLLATE NOCASE);

-- Albums, and podcast shows (kind 'show').
CREATE TABLE albums (
    id                TEXT PRIMARY KEY,
    spotify_uri       TEXT NOT NULL UNIQUE,
    spotify_id        TEXT NOT NULL DEFAULT '',
    kind              TEXT NOT NULL DEFAULT 'album' CHECK (kind IN ('album', 'single', 'compilation', 'show')),
    name              TEXT NOT NULL,
    artist_names      TEXT NOT NULL DEFAULT '',          -- denormalised for lists
    release_date      TEXT NOT NULL DEFAULT '',
    image_url         TEXT NOT NULL DEFAULT '',
    image_url_small   TEXT NOT NULL DEFAULT '',
    total_tracks      INTEGER NOT NULL DEFAULT 0,
    metadata_state    TEXT NOT NULL DEFAULT 'stub' CHECK (metadata_state IN ('full', 'stub', 'gone')),
    metadata_at       INTEGER,
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL
) STRICT;
CREATE INDEX albums_name ON albums(name COLLATE NOCASE);

-- Tracks, podcast episodes and local files.
CREATE TABLE tracks (
    id                TEXT PRIMARY KEY,
    spotify_uri       TEXT NOT NULL UNIQUE,
    spotify_id        TEXT NOT NULL DEFAULT '',
    kind              TEXT NOT NULL DEFAULT 'track' CHECK (kind IN ('track', 'episode', 'local')),
    name              TEXT NOT NULL,
    album_id          TEXT REFERENCES albums(id) ON DELETE SET NULL,
    artist_names      TEXT NOT NULL DEFAULT '',          -- denormalised for lists
    duration_ms       INTEGER NOT NULL DEFAULT 0,
    explicit          INTEGER NOT NULL DEFAULT 0,
    disc_number       INTEGER NOT NULL DEFAULT 0,
    track_number      INTEGER NOT NULL DEFAULT 0,
    isrc              TEXT NOT NULL DEFAULT '',
    first_played_at   INTEGER,
    metadata_state    TEXT NOT NULL DEFAULT 'stub' CHECK (metadata_state IN ('full', 'stub', 'gone')),
    metadata_at       INTEGER,
    metadata_attempts INTEGER NOT NULL DEFAULT 0,
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL
) STRICT;
CREATE INDEX tracks_album ON tracks(album_id);
CREATE INDEX tracks_metadata ON tracks(metadata_state, metadata_attempts);
CREATE INDEX tracks_name ON tracks(name COLLATE NOCASE);

CREATE TABLE track_artists (
    track_id  TEXT NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    artist_id TEXT NOT NULL REFERENCES artists(id) ON DELETE CASCADE,
    position  INTEGER NOT NULL,
    PRIMARY KEY (track_id, position)
) STRICT, WITHOUT ROWID;
CREATE INDEX track_artists_artist ON track_artists(artist_id, track_id);

CREATE TABLE album_artists (
    album_id  TEXT NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
    artist_id TEXT NOT NULL REFERENCES artists(id) ON DELETE CASCADE,
    position  INTEGER NOT NULL,
    PRIMARY KEY (album_id, position)
) STRICT, WITHOUT ROWID;
CREATE INDEX album_artists_artist ON album_artists(artist_id);

-- Spotify Connect devices seen playing. Spotify's device ids are not always
-- present, so a device without one is recognised by name and type.
CREATE TABLE devices (
    id                TEXT PRIMARY KEY,
    spotify_device_id TEXT,
    name              TEXT NOT NULL,
    type              TEXT NOT NULL DEFAULT '',
    supports_volume   INTEGER NOT NULL DEFAULT 0,
    first_seen_at     INTEGER NOT NULL,
    last_seen_at      INTEGER NOT NULL
) STRICT;
CREATE UNIQUE INDEX devices_spotify_id ON devices(spotify_device_id) WHERE spotify_device_id IS NOT NULL;
CREATE INDEX devices_name ON devices(name, type);

-- What playback started from: a playlist, album, artist, show or the library.
CREATE TABLE contexts (
    id             TEXT PRIMARY KEY,
    uri            TEXT NOT NULL UNIQUE,
    type           TEXT NOT NULL DEFAULT 'other' CHECK (type IN ('playlist', 'album', 'artist', 'show', 'collection', 'other')),
    name           TEXT NOT NULL DEFAULT '',
    image_url      TEXT NOT NULL DEFAULT '',
    metadata_state TEXT NOT NULL DEFAULT 'stub' CHECK (metadata_state IN ('full', 'stub', 'gone')),
    metadata_attempts INTEGER NOT NULL DEFAULT 0,
    first_seen_at  INTEGER NOT NULL,
    last_seen_at   INTEGER NOT NULL
) STRICT;

-- History imports (uploaded Spotify "Extended streaming history" exports).
CREATE TABLE import_batches (
    id             TEXT PRIMARY KEY,
    filename       TEXT NOT NULL,
    sha256         TEXT NOT NULL UNIQUE,
    size_bytes     INTEGER NOT NULL,
    status         TEXT NOT NULL CHECK (status IN ('queued', 'running', 'done', 'failed', 'cancelled')),
    rows_total     INTEGER NOT NULL DEFAULT 0,
    rows_done      INTEGER NOT NULL DEFAULT 0,          -- resume cursor: rows already handled
    rows_inserted  INTEGER NOT NULL DEFAULT 0,
    rows_merged    INTEGER NOT NULL DEFAULT 0,
    rows_duplicate INTEGER NOT NULL DEFAULT 0,
    rows_skipped   INTEGER NOT NULL DEFAULT 0,
    first_ts       INTEGER,
    last_ts        INTEGER,
    error          TEXT NOT NULL DEFAULT '',
    created_by     TEXT REFERENCES users(id) ON DELETE SET NULL,
    created_at     INTEGER NOT NULL,
    started_at     INTEGER,
    finished_at    INTEGER,
    revision       INTEGER NOT NULL DEFAULT 1
) STRICT;

-- One row per listen. A play is opened when the poller first sees an item,
-- extended while it keeps playing and closed when something else plays, the
-- player stops or a pause outlasts tracker.pause_grace. Plays also come from
-- Spotify's recently played list (source 'recent') and from imported history
-- (source 'import'); sources is the set of origins that contributed to the
-- row: 1 live, 2 recent, 4 import.
CREATE TABLE plays (
    id                TEXT PRIMARY KEY,
    track_id          TEXT NOT NULL REFERENCES tracks(id) ON DELETE CASCADE,
    started_at        INTEGER NOT NULL,
    ended_at          INTEGER,                           -- NULL while open
    last_seen_at      INTEGER NOT NULL,
    listened_ms       INTEGER NOT NULL DEFAULT 0,
    duration_ms       INTEGER NOT NULL DEFAULT 0,        -- the track's duration when played
    start_progress_ms INTEGER NOT NULL DEFAULT 0,
    last_progress_ms  INTEGER NOT NULL DEFAULT 0,
    max_progress_ms   INTEGER NOT NULL DEFAULT 0,
    paused            INTEGER NOT NULL DEFAULT 0,        -- open plays: currently paused
    paused_at         INTEGER,
    pauses            INTEGER NOT NULL DEFAULT 0,
    seeks             INTEGER NOT NULL DEFAULT 0,
    segment           INTEGER NOT NULL DEFAULT 1,        -- 2 and up: reopened after a long pause
    device_id         TEXT REFERENCES devices(id) ON DELETE SET NULL,
    context_id        TEXT REFERENCES contexts(id) ON DELETE SET NULL,
    shuffle           INTEGER,
    repeat_mode       TEXT NOT NULL DEFAULT '',
    reason_start      TEXT NOT NULL DEFAULT '',
    end_reason        TEXT NOT NULL DEFAULT '',
    completed         INTEGER NOT NULL DEFAULT 0,
    skipped           INTEGER NOT NULL DEFAULT 0,
    uncertain         INTEGER NOT NULL DEFAULT 0,        -- timing or listened_ms is an estimate
    source            TEXT NOT NULL CHECK (source IN ('live', 'recent', 'import')),
    sources           INTEGER NOT NULL,
    recent_played_at  INTEGER,                           -- played_at from recently played
    import_batch_id   TEXT REFERENCES import_batches(id) ON DELETE SET NULL,
    import_key        TEXT,                              -- hash of the imported row, for idempotent re-imports
    platform          TEXT NOT NULL DEFAULT '',          -- import only
    conn_country      TEXT NOT NULL DEFAULT '',          -- import only
    offline           INTEGER,                           -- import only
    incognito         INTEGER,                           -- import only
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL,
    revision          INTEGER NOT NULL DEFAULT 1
) STRICT;
CREATE INDEX plays_started ON plays(started_at DESC, id);
CREATE INDEX plays_track ON plays(track_id, started_at);
CREATE INDEX plays_stats ON plays(started_at, track_id, listened_ms);
CREATE INDEX plays_device ON plays(device_id, started_at);
CREATE INDEX plays_context ON plays(context_id, started_at);
CREATE INDEX plays_import_batch ON plays(import_batch_id);
CREATE UNIQUE INDEX plays_import_key ON plays(import_key) WHERE import_key IS NOT NULL;
CREATE UNIQUE INDEX plays_recent ON plays(track_id, recent_played_at) WHERE recent_played_at IS NOT NULL;
-- At most one play is open, and only the poller opens plays.
CREATE UNIQUE INDEX plays_open ON plays(source) WHERE ended_at IS NULL;

-- The last playback state the poller saw (one row).
CREATE TABLE playback_state (
    id             INTEGER PRIMARY KEY CHECK (id = 1),
    observed_at    INTEGER NOT NULL,
    status         TEXT NOT NULL CHECK (status IN ('playing', 'paused', 'idle', 'private', 'disconnected')),
    track_id       TEXT REFERENCES tracks(id) ON DELETE SET NULL,
    play_id        TEXT REFERENCES plays(id) ON DELETE SET NULL,
    progress_ms    INTEGER NOT NULL DEFAULT 0,
    device_id      TEXT REFERENCES devices(id) ON DELETE SET NULL,
    context_id     TEXT REFERENCES contexts(id) ON DELETE SET NULL,
    shuffle        INTEGER NOT NULL DEFAULT 0,
    repeat_mode    TEXT NOT NULL DEFAULT 'off',
    volume_percent INTEGER,
    disallows      TEXT NOT NULL DEFAULT '[]',          -- JSON array of actions Spotify refuses right now
    idle_polls     INTEGER NOT NULL DEFAULT 0,          -- consecutive polls without an item
    idle_since     INTEGER,
    seq            INTEGER NOT NULL DEFAULT 0,          -- bumped on every status, track or device transition
    revision       INTEGER NOT NULL DEFAULT 1
) STRICT;

-- The poller's health (one row).
CREATE TABLE poller_state (
    id                 INTEGER PRIMARY KEY CHECK (id = 1),
    paused             INTEGER NOT NULL DEFAULT 0,      -- paused by an administrator
    last_poll_at       INTEGER,
    last_ok_at         INTEGER,
    last_error         TEXT NOT NULL DEFAULT '',
    last_error_at      INTEGER,
    consecutive_errors INTEGER NOT NULL DEFAULT 0,
    recent_cursor_ms   INTEGER NOT NULL DEFAULT 0,      -- newest played_at taken from recently played
    gap_suspected_at   INTEGER,                         -- recently played could not cover an outage
    updated_at         INTEGER NOT NULL
) STRICT;

-- A short log of playback transitions, for diagnosing the tracker.
CREATE TABLE playback_observations (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    at      INTEGER NOT NULL,
    kind    TEXT NOT NULL,
    summary TEXT NOT NULL DEFAULT '{}'
) STRICT;
CREATE INDEX playback_observations_at ON playback_observations(at);
