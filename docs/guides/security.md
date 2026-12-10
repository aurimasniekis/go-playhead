# Security

PlayHead holds a long-term record of one person's listening, the sealed authorisation for their Spotify account, and
tokens that let assistants control playback. It is built for one person (or a household) running their own instance
behind a reverse proxy with TLS. This page says what it protects and what it does not. To report a vulnerability, see
[SECURITY.md](../../SECURITY.md).

## Sign-in

- **Passwords** are hashed with argon2id. The minimum is `auth.password_min_bytes` (12) bytes and there are no
  composition rules: a long passphrase is best. Unknown users and wrong passwords give the same answer and take the same
  time.
- **Two-factor.** A user can enrol an authenticator app (6-digit TOTP codes, one step of clock skew either way) under
  **Settings → Security**. Each code works once. Enrolling shows 10 recovery codes once; they are stored hashed and
  each works once. `auth.require_totp: true` makes every user enrol before reaching any protected page.
- **Rate limits.** Password and authenticator attempts are limited per account (`auth.sign_in_rate_limit` per
  `auth.sign_in_rate_window`, 5 per 15 minutes by default) and four times as many per client address. A success gives
  its attempt back.
- **Sessions** are stored on the server and checked on every request, so ending a session or disabling a user takes
  effect at once. They end after `auth.session_idle_timeout` of inactivity (30 minutes) or `auth.session_absolute_timeout`
  (12 hours). The cookie is `HttpOnly`, `SameSite=Lax` and, with `auth.cookie_secure` (the default), `Secure` with the
  `__Host-` prefix. Changing your password signs out your other sessions; **Security** lists active sessions and ends any.
- **CSRF.** A browser session must send `X-CSRF-Token` on every state-changing request, and the page's address must match
  `http.public_url`: a change from a page open at another address is refused.
- **Confirming again.** Sensitive actions need a sign-in within `auth.reauth_window` (10 minutes): creating API tokens,
  creating, changing and deleting users, disconnecting Spotify, deleting an import, and changing two-factor or linked
  identities.

### Single sign-on

Set `auth.oidc.enabled`, `auth.oidc.issuer`, `auth.oidc.client_id` and the client secret
(`PLAYHEAD_AUTH_OIDC_CLIENT_SECRET` or `auth.oidc.client_secret_file`), and register
`<http.public_url>/api/v1/auth/oidc/callback` with the provider. The flow is authorization code with PKCE and a nonce.
An identity (issuer and subject) can sign in once it is linked to a user (**Settings → Security**), or at first sight
when `auth.oidc.allow_provisioning` creates a member user for it; by default an unlinked identity is refused. With
`auth.password_login: false` the sign-in page goes straight to the provider.

If the provider is down, `playhead serve --break-glass-admin NAME` re-enables password sign-in for that one
administrator while `auth.password_login` is false. It logs a warning at start; restart without the flag once the
provider is back.

## Roles and permissions

Every API operation declares exactly one permission, and a test fails on an operation without one. There are two built-in
roles. A **member** can listen and browse (`playback.read`, `library.read`, `history.read`, `settings.read`) and manage their
own API tokens (`tokens.manage`). An **admin** has every permission: playback and library control, `history.write`,
`settings.write`, `users.manage` and `audit.read`. There is one Spotify account per instance, so what an admin
connects is what everyone sees. Manage users under **Settings → Users**.

## API tokens

- A token (`ph_<8 characters>_<43 characters>`) is shown once and only its SHA-256 hash is stored.
- Its grants can never exceed its creator's permissions, and at each call its effective permissions are its grants
  intersected with its owner's current role, so demoting the owner narrows the token.
- It can expire (`--expires 90d` on the command line, an expiry in the dialog) and be revoked at once under **Settings → API tokens**.
- **Tokens skip two-factor prompts and act as their owner.** Give each the fewest permissions it needs. State-changing calls are
  audited, but nothing asks for approval first.
- Tokens work on the whole API. Tokens issued by the OAuth server for MCP apps (`pha_…`, `phr_…`) work on `/api/v1/mcp` only,
  can carry only `playback.read`, `playback.control`, `library.read`, `library.write` and `history.read`, and are rotated on every
  refresh ([MCP](mcp.md#connect-by-signing-in)).

## Secrets at rest

The Spotify refresh token is sealed with AES-256-GCM. Each sealed value is bound to its row and purpose, so a ciphertext
cannot be moved to another row. The key comes from `secrets.key` or `secrets.key_file`; without one, a key is generated at
first start in `playhead.secret-key` beside the database (mode 0600). Whoever can read both the database and the key can
read the token, so keep them apart when you can, and back the key up with the database ([Backup and restore](backup.md)).
The database as a whole is not encrypted. Passwords and recovery codes are hashed, not sealed.

Secrets never leave the secret path: not in logs, errors, events, metric labels, audit details, MCP responses or the
command line (passwords and tokens are read from the environment, a file or standard input, never from arguments).

## The network

- **The management listener** (`/metrics`, `/healthz`, `/readyz`) is unauthenticated. It listens on loopback by default
  (`127.0.0.1:9090`); the container image keeps it on loopback too. Do not publish it.
- **Outbound requests.** PlayHead reaches Spotify only at the configured base URLs. The one request made to an address a
  user supplies, the fetch of an OAuth client's metadata document, goes through a policy that is checked on the resolved
  address at connection time (so it also covers redirects and DNS rebinding): public internet addresses only, no
  redirects, a size limit and a timeout.
- **Reverse proxy.** `http.trusted_proxies` names the proxies whose `X-Forwarded-For` is believed; anything else cannot
  forge a client address for rate limits and the audit log.
- **Responses** carry a Content-Security-Policy, `X-Content-Type-Options: nosniff` and `X-Frame-Options: DENY`.

## The audit log

State-changing calls are recorded with who made them, the channel (`http`, `mcp`, `cli` or `system`), the target and an
outcome, in the same transaction as the change. Read it with the `audit.read` permission (the API and the `list_audit` MCP
tool). It never contains token values or other secrets. `playhead_auth_events_total` on `/metrics` counts sign-in events by
kind and outcome.

## What it does not do

- It does not encrypt the database or the backups.
- Events on Pulse carry what you played, in plain form, to everyone who can read the subject.
- No external security review has been done. Dependencies are checked in CI with govulncheck and pnpm audit.
