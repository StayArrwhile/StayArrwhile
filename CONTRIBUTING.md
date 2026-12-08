# Contributing to StayArrwhile

Thanks for wanting to help. Bug reports, ideas, docs and code are all welcome.

StayArrwhile is a self-hosted, all-in-one replacement for the \*arr media stack: Films instead of Radarr, Series instead of Sonarr, Music instead of Lidarr, Indexers instead of Prowlarr, Subtitles instead of Bazarr, and Requests and users instead of Seerr. It runs as one Go program with the web app embedded, shipped as one Docker image. It **manages** media: it finds, grabs, imports, renames, subtitles and organises it. It doesn't play it: **Play** hands off to Plex or Jellyfin.

## Before you start

- **A bug?** Open an issue with the Bug report form. A clear way to make it happen is worth more than a fix.
- **An idea, or a change bigger than a fix?** Open an issue with the Idea form first, so we can agree on the shape before you build it. The [roadmap](ROADMAP.md) shows what's already planned.
- **A security problem?** Not an issue: see [SECURITY.md](.github/SECURITY.md).
- **A barrier using the app** (keyboard, screen reader, zoom, motion)? It's a bug: see [ACCESSIBILITY.md](docs/ACCESSIBILITY.md).

Everyone taking part follows the [code of conduct](.github/CODE_OF_CONDUCT.md).

## Read first

| Document | What's in it |
|---|---|
| [docs/PRODUCT.md](docs/PRODUCT.md) | What we're building and for whom: scope and non-goals |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | The stack, the folders, the data model, jobs, events and the API |
| [docs/DECISION-ENGINE.md](docs/DECISION-ENGINE.md) | Release parsing, quality profiles, custom formats, and the grab and upgrade logic. The hardest part |
| [docs/DESIGN-SYSTEM.md](docs/DESIGN-SYSTEM.md) | Tokens, type, components and the accessibility rules |
| [docs/DESIGN-DEVIATIONS.md](docs/DESIGN-DEVIATIONS.md) | Where the build differs from the reference screens, and why |
| [docs/phases/](docs/phases/README.md) | The original build plan, one checklist per phase, with notes on how each item was met |
| [docs/design/](docs/design/README.md) | The 21 reference screens and the fixtures they use ([docs/design/fixtures.md](docs/design/fixtures.md)) |
| [docs/privacy.md](docs/privacy.md) | Every outside service the app can talk to |
| [`internal/api/openapi.yaml`](internal/api/openapi.yaml) | The API, the source of truth for the server's types and the web app's client |

## The stack and the repo

| Layer | Built with |
|---|---|
| **Server** | Go 1.26, one static binary. SQLite through `modernc.org/sqlite` (no cgo) in WAL mode, queries through `sqlc`, migrations through `goose`, embedded in the binary |
| **Web app** | React 19 and TypeScript (strict), Vite, TanStack Router and Query, Tailwind on the design tokens, Radix, `cmdk`, Motion |
| **API** | REST and JSON under `/api/v1`, described by `internal/api/openapi.yaml`; the TypeScript client is generated from it. Live updates over Server-Sent Events at `/api/v1/events`. The compatible APIs (Radarr v3, Sonarr v3, Prowlarr, Torznab and Newznab feeds) under `/api/v3`, `/prowlarr` and `/feeds` |
| **Image** | Alpine with ffmpeg, ffprobe and alass ([`deploy/Dockerfile`](deploy/Dockerfile)); `linux/amd64`, and `linux/arm64` with `make docker-multi` |

| Path | What's there |
|---|---|
| [`cmd/stayarrwhile`](cmd/stayarrwhile) | The one binary: `serve`, `seed`, `fakes`, `check-tools`, `reset-owner`, `soak`, `version` and a few more |
| [`internal/`](internal) | The server, one small package per concern: `api` (handlers and the OpenAPI description), `db` (migrations and `sqlc` queries), `parser` and `decision` (release parsing and grab logic), `acquire`, `downloads`, `importer`, `indexers`, `subtitles`, `metadata`, `requests`, `autopilot`, `compat`, `migrate` (the read-only \*arr importer), `testfakes` (every outside service, faked) and more |
| [`indexer-definitions/`](indexer-definitions) | The indexer definitions from Prowlarr/Indexers, under their own licence (GPL-2.0, with its own `LICENSE` and `NOTICE.md`), shipped beside the program rather than built into it |
| [`web/`](web) | The web app (`src/`), its Vitest tests, Storybook stories and the Playwright specs (`e2e/`) |
| [`deploy/`](deploy) | The Dockerfile, the CI image, the Windows bundle (`windows/`), the soak run and `cosign.pub` |
| [`testdata/`](testdata) | The parser corpus (`parser/*.jsonl`), the compat and importer fixtures, Cardigann and TMDB samples |
| [`tools/`](tools) | The release command, the pre-flight, the stress harness, the security report, the corpus tools |

## Set up, build and run

You'll need Go 1.26 or later, Node 26 and `make`, and Docker for the image and the full CI run. On Windows, use WSL2 or Git Bash with `make`, or run the Makefile's commands directly (for example `go test ./...` and `cd web && npm test`).

```sh
git clone https://github.com/StayArrwhile/StayArrwhile.git
cd StayArrwhile
make tools        # sqlc, oapi-codegen, golangci-lint and air
make web-deps     # the web app's packages (npm ci in web/)
make hooks        # the git hooks: the commit standard, and a privacy check before a push
make dev          # the API with live reload on :6262, and the web app on http://localhost:5173 (open this one)
```

| Command | What it does |
|---|---|
| `make dev` | The Go API with live reload, and the Vite dev server proxying `/api` (it runs `make hooks` first) |
| `make seed` | Loads the sample library ([docs/design/fixtures.md](docs/design/fixtures.md), as `testdata/fixtures/fixtures.json`) into the dev database in `.dev/`. `SEED_OWNER_PASSWORD` creates the owner account `owner` |
| `make gen` | `sqlc` and the OpenAPI generators: the Go server types and the TypeScript client. Commit what it writes |
| `make build` | The web app, embedded into one binary: `bin/stayarrwhile` |
| `make docker` | The image, `stayarrwhile:<version>` (`make docker-multi` builds amd64 and arm64; nothing is pushed) |
| `cd web && npm run storybook` | One story per design primitive, with an accessibility panel |
| `make help` | Every target |

Dev data lives in `.dev/`, which git ignores. To start the clock on the fixtures' date, set `STAYARR_FAKE_NOW=2026-11-20T10:58:00Z` together with `STAYARR_DEV=1`.

**Every outside service, faked, on your machine.** `go run ./cmd/stayarrwhile fakes` serves a fake TMDB, a Torznab and a Newznab indexer, qBittorrent and SABnzbd, OpenSubtitles.com, MusicBrainz and the Cover Art Archive on 127.0.0.1, and prints how to point the app at them (`STAYARR_TMDB_URL`, `STAYARR_OPENSUBTITLES_URL`, `STAYARR_MUSICBRAINZ_URL` and the rest). `--tools DIR` installs fake ffprobe, ffmpeg and alass for machines without the real ones. The browser tests start the fakes themselves. Nothing in development or the tests talks to a real service.

## Run the tests

```sh
make test         # go test ./..., the web app's tests (Vitest), and the git hooks' and CI scripts' tests
make lint         # golangci-lint, ESLint, tsc --noEmit, prettier --check, and the docs' links, anchors and alt text
make gen-check    # fails if generated code is out of date
make e2e          # the browser tests (Playwright): every page, axe-core, the phone layout
make preflight    # minutes: gen-check, lint, unit tests and the browser tests for what you changed
make ci           # the whole CI pipeline, locally, in Docker
```

`node tools/preflight.mjs` runs the pre-flight on Windows. Run it before you push.

- **Tests never touch real services or real media.** Download clients, media servers, indexers and the \*arr apps are fakes (`httptest` and `internal/testfakes`); files live in temporary folders. The \*arr importer is read-only against the old apps.
- **A flaky test is fixed at its cause:** never re-run, retried or given a longer sleep.
- **Files don't grow without limit.** `tools/ci/size-ratchet.mjs` stops a hand-written file from growing past its size, and a new one stays under 800 lines: split it, or put what you added in a file of its own.

## Pull requests

1. Fork, and make a branch from `main` for one change. Small pull requests are reviewed fastest.
2. Write the test first where you can, then the change.
3. Run the checks: `make gen` if you changed `openapi.yaml` or a query (commit what it generates), then `make lint` and `make test`, or `make preflight` for all of it.
4. Open the pull request, saying what it changes and why, and linking its issue.

CI runs the same checks on GitHub's runners, on the pull request: every push to it runs the quick checks (Quick), a draft's too, and the full ones (Full: the race suite, the browser tests, the security checks) run once it is ready for review, so open it as a draft while you work. A push to a branch with no pull request runs nothing. A change that is only documentation (Markdown, `docs/`, the README's pictures, but not `docs/brand/` or anything else a build or a test reads: [`tools/ci/changes.mjs`](tools/ci/changes.mjs)) skips Full's long tests, and Full's check says so. A first-time contributor's run waits for a maintainer to approve it.

## The commit standard

The subject line is `area: what changed`: a lowercase area (such as `import`, `ci`, `web/discover` or `v0.4.6`), a colon and a space, then what changed in plain words, 72 characters at most.

```
indexers: a 429 rests the indexer for the time it asks

The indexer's Retry-After was read but not kept, so the next search
asked again at once. Fixes #123.
```

The second line is blank. The body says why, and names the issue it serves (`#123`). Merges, reverts and `fixup!` or `squash!` commits keep the subjects git gives them. No `Co-Authored-By` or other attribution lines. `make hooks` installs a hook that checks each message, and CI checks every pushed commit again.

Older code comments and commit bodies sometimes cite items, F-numbers or field notes ("item 152", "F26"): those point to the project's planning notes from before the code was public, which aren't published. New work cites public issues instead.

## What every change keeps true

- **The release parser and the decision engine are test-first.** Every change to how a release name is read comes with corpus lines in `testdata/parser/*.jsonl`. The corpus only grows. When a corpus line fails, fix the engine, not the line.
- **Migrations are forward-only.** A schema change is a new migration (`goose`, in `internal/db`); an old one is never edited.
- **Errors are in plain words, with a next step,** for people as well as in the API's `detail` and `fix`.
- **Logs have context and no secrets.** API keys, passwords and tokens are stored encrypted at rest, never logged, and redacted in exported settings and logs.
- **No telemetry.** Nothing about anyone's library leaves their server, except calls to the metadata providers, indexers, download clients and media servers they set up. [docs/privacy.md](docs/privacy.md) lists them.
- **Be a good neighbour.** Upstream services are rate-limited: MusicBrainz at one request a second with a proper User-Agent, indexers at their limits, with back-off on 429.
- **Nothing personal in the code, tests, logs or pictures.** Examples use `192.0.2.x` addresses, `//nas/share/Media` and `C:\Users\you`; test data is invented.

## Conventions

- **Go:** Go 1.26 or later. Wrap errors with `fmt.Errorf("…: %w", err)`, pass `context.Context` first, log with `log/slog` (structured JSON in production). Keep packages small, avoid global state, and write table-driven tests.
- **SQL:** SQLite through `modernc.org/sqlite` (no cgo), WAL mode. Queries go through `sqlc`, migrations through `goose`, both embedded in the binary.
- **API:** REST and JSON under `/api/v1`, described by `internal/api/openapi.yaml`, the source of truth; the TypeScript client is generated from it (`make gen`). Live updates go over Server-Sent Events (`/api/v1/events`). The compatible APIs live under `/api/v3` (Radarr and Sonarr shapes) and the Prowlarr paths.
- **Web:** React and TypeScript (strict), Vite, TanStack Router and TanStack Query. Tailwind with the token theme, Radix primitives for accessible widgets, `cmdk` for ⌘K, Motion for dials and transitions. One story per primitive.
- **Naming:** the product is "StayArrwhile". In the wordmark, "Arr" is brass (`--brass`).

## Screens

The interface follows [docs/DESIGN-SYSTEM.md](docs/DESIGN-SYSTEM.md), "an instrument panel over a cinema screen" (D2 · Barometer Cinematic):

- **Tokens, not colours.** Use the design tokens (CSS variables and the Tailwind theme), never a raw hex.
- **Status is never colour alone.** Every status has a symbol and a word: ● ◐ ○ ▲ ✕.
- **Accessibility is part of done:** real buttons, links and labels; visible focus; 4.5:1 contrast; 40 px targets (44 px on a phone); `prefers-reduced-motion` respected. The browser tests run axe-core on every page.
- **Loading, empty and error states** for every screen, and it works with the keyboard alone.
- **Build from the primitives** in DESIGN-SYSTEM.md §7, matching the reference screen's layout, hierarchy, tokens and behaviour.

**Reading the reference screens.** Each `docs/design/reference/D2<Screen>.dc.html` is a self-contained mock-up: the markup is inside `<x-dc>`, with inline styles, and the data and behaviour are in the `<script type="text/x-dc">` block's `renderVals()`. The `{{hole}}` placeholders and the `<sc-for>` and `<sc-if>` tags are a template syntax, not React. They load a `support.js` runtime that isn't included, so read them as source, or see them rendered with `node tools/design-viewer/serve.mjs` (then open `/view/D2<Screen>`). Rebuild a screen from the primitives; never paste the mock-up's markup. The artwork in the mock-ups is CSS geometry; the app uses TMDB, Plex or Jellyfin, and Cover Art Archive images.

## Definition of done

- Unit and integration tests pass, the lint is clean, and generated code is committed.
- The screen matches its reference for layout, tokens, states (loading, empty, error) and keyboard use.
- Errors are shown in plain words, with a next step.
- Logs have useful context and no secrets.

## Licence

By contributing, you agree that your contribution is licensed under the [GNU General Public License v3.0 or later](LICENSE), like the rest of StayArrwhile. [NOTICE.md](NOTICE.md) credits the work StayArrwhile builds on.
