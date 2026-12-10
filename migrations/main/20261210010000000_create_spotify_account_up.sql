-- The one Spotify account PlayHead tracks and controls. The refresh token is
-- sealed with the server's secret key (secretbox) and never leaves the server.
CREATE TABLE spotify_account (
    id                TEXT PRIMARY KEY CHECK (id = 'spotify'),
    spotify_user_id   TEXT NOT NULL DEFAULT '',
    display_name      TEXT NOT NULL DEFAULT '',
    scopes            TEXT NOT NULL DEFAULT '',          -- space separated, as granted
    refresh_token_enc TEXT NOT NULL DEFAULT '',
    status            TEXT NOT NULL CHECK (status IN ('connected', 'reauth_required', 'disconnected')),
    connected_by      TEXT REFERENCES users(id) ON DELETE SET NULL,
    authorized_at     INTEGER,                           -- when the user approved; the refresh token dies 180 days later
    last_error        TEXT NOT NULL DEFAULT '',
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL,
    revision          INTEGER NOT NULL DEFAULT 1
) STRICT;

-- Pending "connect Spotify" requests. The state is stored hashed and bound to
-- the browser session that started the flow. Rows are single use and expire
-- after 10 minutes.
CREATE TABLE spotify_oauth_states (
    state_hash TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    session_id TEXT NOT NULL,
    expires_at INTEGER NOT NULL,
    created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX spotify_oauth_states_expires ON spotify_oauth_states(expires_at);
