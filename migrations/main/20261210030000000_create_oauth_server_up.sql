-- The OAuth 2.1 authorization server MCP clients sign in through.

-- Clients: registered dynamically (RFC 7591), or known by the https URL of
-- their client metadata document. All are public clients: none has a secret.
CREATE TABLE oauth_clients (
    id            TEXT PRIMARY KEY,
    client_id     TEXT NOT NULL UNIQUE,                 -- what the client sends: a generated id, or its metadata URL
    kind          TEXT NOT NULL CHECK (kind IN ('dynamic', 'metadata')),
    name          TEXT NOT NULL,
    client_uri    TEXT NOT NULL DEFAULT '',
    redirect_uris TEXT NOT NULL,                        -- JSON array
    created_at    INTEGER NOT NULL,
    fetched_at    INTEGER,                              -- metadata clients: when the document was last read
    last_used_at  INTEGER
) STRICT;

-- One authorization request from /oauth/authorize to the code exchange.
CREATE TABLE oauth_auth_requests (
    id              TEXT PRIMARY KEY,
    handle_hash     TEXT NOT NULL UNIQUE,               -- the req parameter of the consent page
    client_id       TEXT NOT NULL REFERENCES oauth_clients(id) ON DELETE CASCADE,
    redirect_uri    TEXT NOT NULL,
    scope           TEXT NOT NULL DEFAULT '',           -- as requested, space separated
    state           TEXT NOT NULL DEFAULT '',
    code_challenge  TEXT NOT NULL,
    resource        TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'denied', 'used')),
    user_id         TEXT REFERENCES users(id) ON DELETE CASCADE,
    granted_scopes  TEXT NOT NULL DEFAULT '[]',
    code_hash       TEXT UNIQUE,
    code_expires_at INTEGER,
    grant_id        TEXT,                               -- set when the code was exchanged, to revoke on replay
    created_at      INTEGER NOT NULL,
    expires_at      INTEGER NOT NULL
) STRICT;
CREATE INDEX oauth_auth_requests_expires ON oauth_auth_requests(expires_at);

-- A user's approval of a client ("connected app").
CREATE TABLE oauth_grants (
    id           TEXT PRIMARY KEY,
    client_id    TEXT NOT NULL REFERENCES oauth_clients(id) ON DELETE CASCADE,
    user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    scopes       TEXT NOT NULL,                         -- JSON array of permissions
    resource     TEXT NOT NULL,
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    last_used_at INTEGER,
    revoked_at   INTEGER,
    revoked_why  TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX oauth_grants_user ON oauth_grants(user_id);
CREATE INDEX oauth_grants_client ON oauth_grants(client_id);

-- Access and refresh tokens, stored as hashes.
CREATE TABLE oauth_tokens (
    id         TEXT PRIMARY KEY,
    grant_id   TEXT NOT NULL REFERENCES oauth_grants(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('access', 'refresh')),
    token_hash TEXT NOT NULL UNIQUE,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    used_at    INTEGER                                  -- refresh tokens: when it was exchanged
) STRICT;
CREATE INDEX oauth_tokens_grant ON oauth_tokens(grant_id);
CREATE INDEX oauth_tokens_expires ON oauth_tokens(expires_at);

-- Where to send the browser after an SSO sign-in (a local path), so the
-- consent page survives the trip to the identity provider.
ALTER TABLE oidc_flows ADD COLUMN next TEXT NOT NULL DEFAULT '';
