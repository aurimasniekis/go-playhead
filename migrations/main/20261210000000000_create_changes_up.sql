-- Change feed behind GET /watch. owner_id and visibility decide who is told
-- about a change (NULL owner: everyone).
CREATE TABLE changes (
    seq        INTEGER PRIMARY KEY AUTOINCREMENT,
    kind       TEXT NOT NULL CHECK (length(kind) BETWEEN 1 AND 32 AND kind NOT GLOB '*[^a-z_]*'),
    id         TEXT NOT NULL,
    action     TEXT NOT NULL CHECK (action IN ('created', 'updated', 'deleted')),
    at         INTEGER NOT NULL,
    owner_id   TEXT,
    visibility TEXT NOT NULL DEFAULT 'private' CHECK (visibility IN ('private', 'household'))
) STRICT;
CREATE INDEX changes_at ON changes(at);
