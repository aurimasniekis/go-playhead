# Publishing the site

The site is built from `site/` and deployed to GitHub Pages at <https://aurimasniekis.github.io/go-playhead/> by the `pages`
workflow (`.github/workflows/pages.yaml`).

## Reading it locally

```sh
make site                    # installs the dependencies and builds site/.vitepress/dist (needs Node 24 and pnpm 11)
cd site && pnpm preview      # serves the built site at http://localhost:4173/go-playhead/
make site-dev                # or: a live-reloading development server
```

`make site` runs `pnpm build`, which does three things in order:

1. `scripts/gen-api.mjs` writes the [HTTP API](/reference/api) page from `api/openapi.yaml`.
2. `scripts/check-shots.mjs` fails when a page shows a screenshot that is not in `site/public/screenshots`, when a screenshot has
   no descriptive alt text, or when a file in that directory is not shown anywhere. `make site-check` runs only this step.
3. `vitepress build` renders the pages and fails on a dead link.

## Where the pages come from

Almost no page is written in `site/`. A guide, a contract or a reference page lives once, in `docs/` (or, for the release notes,
in `CHANGELOG.md`), where it is also readable in the repository. The site page is one line: a VitePress include directive, which
is an HTML comment holding `@include:` and the relative path of the source file. `site/guide/mcp.md`, for example, includes
`../../docs/guides/mcp.md` and has no text of its own.

| Site section | Source |
|---|---|
| Guide and Operators | `docs/guides/*.md`. |
| Reference | `docs/reference/mcp-tools.md`, `docs/contracts/events.md`, `playhead.example.yaml` and `.env.example` and, generated at build time, `api/openapi.yaml`. |
| Known limits | The "Known limits" section of `README.md`, between its `#region` markers. |
| Development | `docs/DECISIONS.md` and `CHANGELOG.md`; this page and "Building and testing" are written in `site/development/`. |

Two things in `site/.vitepress/config.mts` make the shared files work in both places:

- **Links.** The files in `docs/` link to each other with relative paths such as `mcp.md` or `../contracts/events.md`.
  `rewriteDocLink` maps each of them to its site page. A link to a file that has no site page (`../../deploy/Dockerfile`) becomes a
  link to the file on GitHub. When you add a page under `docs/`, add it to the tables at the top of that file and to the sidebar.
- **Screenshots.** The guides show screenshots as ordinary images that point into `site/public/screenshots/`, so they render on
  GitHub. On the site each one becomes the `Shot` component.

To change a guide, edit the file in `docs/`. Edit a file in `site/` only for the few pages that are written there.

## Screenshots

The screenshots in `site/public/screenshots/` are captures of the real web UI, 1440 × 900 for the desktop and 390 px wide (taken at
2x) for the phone-sized ones. PlayHead is dark only, so there is one image per shot. They are taken by
`site/scripts/take-shots.mjs`, which starts the fake Spotify (`cmd/fakespotify`) and a PlayHead on a throwaway data directory,
connects them, imports an invented streaming history through the UI and drives Chromium:

```sh
make build            # the binary the script runs
make web-deps         # Playwright comes with the web dependencies
make e2e-install      # Chromium, into your own cache (never --with-deps)
make site-shots       # rewrites site/public/screenshots
```

Nothing in them is real listening data and none shows a token or a secret; keep it that way when you change the script. The
script also checks that the pause and play buttons reach the fake Spotify. Set `SHOTS_BROWSER_ARGS` when Chromium needs flags in
your environment.

## How publication works

```mermaid
flowchart LR
  P["push to main<br/>(site/, docs/, README.md, CHANGELOG.md,<br/>the OpenAPI document, the example files<br/>or the workflow)"] --> B["pages workflow: build job"]
  M["manual run<br/>(workflow_dispatch)"] --> B
  Q["pull request touching the same paths"] --> B
  B -->|"pnpm build"| A["Pages artifact<br/>site/.vitepress/dist"]
  A -->|"main and manual runs only"| D["deploy job<br/>actions/deploy-pages"]
  D --> S["aurimasniekis.github.io/go-playhead"]
```

A pull request builds the site, so a dead link or a missing screenshot fails the check before it is merged, but does not deploy
it. The site is configured for its address (`base: '/go-playhead/'` in `site/.vitepress/config.mts`). A different repository name
or a custom domain needs `base` changed to match.

## Publishing it

1. In the repository's **Settings → Pages**, set **Source** to **GitHub Actions**.
2. Make sure Actions are enabled and the `github-pages` environment allows deployments from `main`.
3. Push a change under `site/` or `docs/` to `main`, or run the **pages** workflow by hand (**Actions → pages → Run workflow**).
4. Check the deployment URL in the workflow run.
