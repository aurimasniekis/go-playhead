-- Rate-limit holds per Spotify client lane, kept so that a restart does not
-- call Spotify again before a hold Spotify asked for has ended.
CREATE TABLE spotify_holds (
    lane       TEXT PRIMARY KEY CHECK (lane IN ('poller', 'interactive', 'background')),
    until_at   INTEGER NOT NULL,
    strikes    INTEGER NOT NULL DEFAULT 0,
    revision   INTEGER NOT NULL DEFAULT 1,
    updated_at INTEGER NOT NULL
) STRICT;
