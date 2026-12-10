# Contributing to PlayHead

- Read [`docs/DECISIONS.md`](docs/DECISIONS.md) first. It has the choices that shape the code and why.
- Commits follow [Conventional Commits 1.0.0](https://www.conventionalcommits.org/). Add a
  [`CHANGELOG.md`](CHANGELOG.md) entry under **Unreleased** for a change that users notice.
- `make check` must pass. It runs `go vet`, golangci-lint, the gofmt check, the Go tests with the race detector,
  and the web typecheck, lint, unit tests and build. Run `make e2e` when the web UI changes.
- Tests are offline: no network, only fakes (`internal/spotifytest`, `internal/pulsetest`) and fixtures.

> License: Apache-2.0 (see [LICENSE](LICENSE) and [NOTICE](NOTICE)). Contributions are accepted under the same
> license.

## Setup

- Go 1.27.
- Node 24 with pnpm 11, for the web UI (`web/`).
- `make e2e-install` installs the Playwright Chromium browser for the end-to-end tests.

## Everyday commands

| Command | What it does |
|---|---|
| `make build` | The web UI, then a static `bin/playhead`. |
| `make build-go` | Only the binary, with the UI already in `internal/webui/dist`. |
| `make check` | The Go and web checks from CI's `go` and `web` jobs. CI also runs govulncheck, `pnpm audit`, the API-types drift check, the end-to-end tests and the docker build. |
| `make test` | Go tests and web unit tests. |
| `make e2e` | Playwright end-to-end tests. |
| `make gen` | Regenerate the config examples, `api/openapi.yaml` and the web API types. |

## Rules

- **Every mutation goes through a service**, in one transaction: validate, check `If-Match`, write, audit, change
  feed, outbox. HTTP handlers only translate.
- **Every API operation** has exactly one permission and an MCP class. A test fails on an operation without a
  permission.
- **Secrets never leave the secret path**: not in logs, errors, events, metric labels, audit details, MCP
  responses or argv.
- **Outbound requests to user-supplied addresses** go through `internal/platform/netpolicy`.
- **Generated files are never edited by hand**: `api/openapi.yaml`, `web/src/lib/api/schema.gen.ts`,
  `playhead.example.yaml`, `.env.example`, `docs/reference/mcp-tools.md` and `docs/contracts/events.md`.
  Regenerate them with `make gen`, `make gen-config`, `go test ./internal/mcp -update` and
  `go test ./internal/app -run Catalog -update`.
- **Migrations are append-only.** Never edit a shipped one; each `_up.sql` has a `_down.sql` partner.
- **Documentation**: plain, precise English. Every command and configuration key shown must exist.

## Reporting security issues

See [SECURITY.md](SECURITY.md). Report privately; do not open public issues.
