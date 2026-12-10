# Building and testing

The working rules for the repository (conventions, layout, what a change must keep true) are in `AGENTS.md` at the root of
the source tree, and [CONTRIBUTING.md](https://github.com/aurimasniekis/go-playhead/blob/main/CONTRIBUTING.md) is the short
version. This page is the practical part: what to install and which command checks what.

## Requirements

- Go 1.27
- Node 24 or newer and pnpm 11, for the web UI and for this site
- Docker, only for `make docker`
- The Playwright Chromium browser for the end-to-end tests and the screenshots: `make e2e-install`

## Build

| Command | What it does |
|---|---|
| `make build` | Builds the web UI into `internal/webui/dist`, then a static `bin/playhead` (CGO disabled) that embeds it. |
| `make build-go` | Builds `bin/playhead` with whatever UI is already in `internal/webui/dist`. |
| `make run` | `build-go`, then `bin/playhead serve`. |
| `make docker` | Builds the container image from `deploy/Dockerfile` as `ghcr.io/aurimasniekis/playhead:dev`. |

To try the result without a Spotify account, see [Try it locally](/guide/try-locally).

## Checks

| Command | What it runs |
|---|---|
| `make check` | Everything below except the end-to-end tests: `go vet`, golangci-lint, the gofmt check, the Go tests with the race detector, the web typecheck, lint and unit tests, and a production build of the web UI. |
| `make test` | The Go tests and the web unit tests (`make test-go`, `make test-web`). |
| `make race` | The Go tests with the race detector, uncached. |
| `make lint` | golangci-lint, the web linter and the gofmt check. |
| `make typecheck` | The web UI's TypeScript check. |
| `make e2e` | Builds everything, then runs the Playwright end-to-end tests against a PlayHead started for each spec file. |
| `make site` | Builds this site. The build fails on a dead link or a missing screenshot ([Publishing the site](/development/publishing)). |

Always pass `-timeout` when running `go test` by hand.

## Tests are offline

No test uses the network. Every outside service is replaced by a fake that lives in the repository:

| Integration | Replaced by |
|---|---|
| Spotify | `internal/spotifytest`, a fake of the accounts service and the Web API. `cmd/fakespotify` serves the same fake with a clock, for running PlayHead by hand. |
| Pulse | An embedded NATS JetStream server set up like a Pulse deployment (`internal/pulsetest`). |
| OIDC | A local stub provider. |

Where the tests are:

- Beside the code, in each package under `internal/`.
- `internal/acceptance`: black-box tests that start the whole server in-process (`apptest.Start`, with a fake clock) and use
  the HTTP API.
- `web/src`: unit tests of the web UI. `web/e2e`: the Playwright tests.

## Generated files

These files are generated from the code and committed. A test fails while one is stale. Never edit them by hand.

| File | Regenerate with |
|---|---|
| `playhead.example.yaml`, `.env.example` | `make gen-config` |
| `api/openapi.yaml` | `make gen-api` |
| `web/src/lib/api/schema.gen.ts` | `make gen-web` |
| `docs/reference/mcp-tools.md` | `go test ./internal/mcp -update` |
| `docs/contracts/events.md` | `go test ./internal/app -run Catalog -update` |

`make gen` runs the first three. This site's [HTTP API](/reference/api) page is generated from `api/openapi.yaml` each time
the site is built and is not committed.

## What CI runs

The `ci` workflow runs on every push to `main` and every pull request:

| Job | What |
|---|---|
| `go` | gofmt, `go vet`, golangci-lint, the race tests (which include the generated-file checks), govulncheck and a static build. |
| `web` | The API types drift check, typecheck, lint, unit tests, the production build and a dependency audit. |
| `e2e` | `make e2e` with Playwright, after `go` and `web` pass. |
| `docker` | Builds the image and runs `playhead version` in it. |

The `pages` workflow builds this site on pull requests that touch it and deploys it from `main`. The `release` workflow runs on
`v*` tags and publishes the archives and the images.

## Conventions

- Commits follow [Conventional Commits](https://www.conventionalcommits.org/).
- Database migrations are append-only files in `migrations/main` with a `_down.sql` partner; a shipped migration is never edited.
- A new API operation declares one permission and its MCP class; a test fails on an operation without a permission. The reasons are
  in the [decisions](/development/decisions).
- Documentation is plain, precise English, and every command and configuration key shown must exist.
