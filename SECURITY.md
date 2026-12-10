# Security policy

PlayHead holds a long-term record of one person's listening, the sealed Spotify authorisation for their account,
and API tokens for assistants that can control playback. Please report vulnerabilities privately.

## Reporting

- Use GitHub's private vulnerability reporting: "Report a vulnerability" on the repository's
  [Security tab](https://github.com/aurimasniekis/go-playhead/security/advisories/new).
- Do not open public issues for suspected vulnerabilities.
- Include the affected version or commit, the configuration, reproduction steps and the impact. Never include real
  tokens, passwords, Spotify credentials or personal data.

## Supported versions

Fixes go to the `main` branch and into the next release; only the latest release is supported.

## Security model in short

PlayHead is built for one person running their own instance behind a reverse proxy with TLS.

- **An API token acts as its owner**, limited to its grants. An assistant with `playback.control` can control
  playback and one with `library.write` can change your library and playlists; state-changing calls are audited, but
  nothing asks for approval first. Apps that sign in with OAuth can be granted `playback.read`, `playback.control`,
  `library.read`, `library.write` and `history.read` only, and their tokens work on the MCP endpoint only.
- **Secrets** (the Spotify refresh token) are sealed with a key that lives beside the database unless you supply
  one with `secrets.key`; whoever can read both can read the token. The database as a whole is not encrypted.
- **Outbound requests to user-supplied addresses** (OAuth client metadata documents) go through one policy in
  `internal/platform/netpolicy`. Spotify is reached only at the configured base URLs.
- **The management listener** (`/metrics`, `/healthz`, `/readyz`) is unauthenticated. Keep it on loopback, as the
  container image does.
- **Dependencies** are checked in CI with `govulncheck` and `pnpm audit`.

## Review

No external security review has been done.
