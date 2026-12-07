# Phase 1 — Foundation

**Goal:** a running, empty StayArrwhile. One binary serves the app shell in the D2 design, with auth, settings, jobs and live events working.

**Reference screens:** D2Setup (steps 1, 5 and 6), D2Empty, D2General, the shell parts of D2Overview (sidebar and command bar), D2Phone (bottom tabs).

## Scope
- **Repo and tooling**
  - Repo layout from ARCHITECTURE §3.
  - Makefile targets from CONTRIBUTING.md.
  - golangci-lint, eslint and prettier.
  - CI workflow running lint, tests and build.
  - Dockerfile and docker-compose (volumes `/config` and `/media`, port 6262).
- **Platform**
  - Config (env + yaml).
  - slog logging plus the ring buffer.
  - SQLite + goose migrations + sqlc.
  - The settings and secrets tables.
- **Auth**
  - Local owner account (argon2id), sessions, API keys, roles.
  - Rate-limited login.
  - The `/setup` redirect when no owner exists.
- **Background work**
  - Job queue and worker pools, scheduler, event bus.
  - SSE endpoint.
  - A `system/status` endpoint.
- **API contract:** `openapi.yaml` skeleton, codegen wired both ways.
- **Web foundation**
  - Vite + React + TS strict + TanStack Router/Query.
  - Tailwind with `docs/design/tokens.css`.
  - Self-hosted fonts.
- **Primitives (each with stories)**
  - `Dial` (ticks, brass needle, spring animation, reduced-motion), `SegmentedProgress`, `StatusPill` (symbol + word)
  - `GlassPanel`, `HeroBackdrop`, `PosterCard` (with overlays), `DataTable`, `Switch`, `Stepper`, `Tabs`
  - `WizardRail`, `ConnectionCard`, `TokenChip`
- **App shell**
  - Sidebar (wordmark with brass "Arr", grouped nav, counts, disk meter) and command bar (⌘K placeholder, live readouts).
  - Settings sub-nav.
  - Responsive collapse; phone bottom tabs.
- **Setup wizard:** steps 1 (owner account), 5 (paths and naming: save only) and 6 (ready) working. Steps 2–4 are stubbed with "coming in phase N".
- **General settings:** server, security, API key, scheduler table and interface options, all persisted.
- **Empty library:** the D2Empty state.
- **Seed:** `make seed` loads `docs/design/fixtures.md` data (as JSON fixtures) for dev and stories.

## Checklist
- [x] `make docker && docker compose up` serves the app on :6262. The binary is under 60 MB and idles under 80 MB RAM.
  — Docker Desktop 29.9 (20 Nov 2026): image built from 3b567be (`docker build -f deploy/Dockerfile`, i.e. `make docker`), `docker compose up` → healthy, `/films` → 302 `/setup`. Binary 14.5 MB, image 37 MB, non-root. Idle `memory.current` 15.3 MB fresh, ~18 MB after the full e2e run (the first build idled at 83.5 MB: a startup argon2 hash, fixed in 3b567be). All 5 e2e + axe tests also pass against the container (`E2E_BASE_URL`). Commits: edf2a3d, 3b567be.
- [x] A fresh DB redirects to `/setup`. Creating the owner signs you in and lands on the Empty library.
  — `internal/app` TestFirstRunSetupAndSessions + `web/e2e` "setup: owner, paths, finish". Commit: 4164276, 053a1bc.
- [x] Sessions survive a restart. Logout works. Ten bad logins lock the account for 15 min.
  — TestFirstRunSetupAndSessions (restart on the same DB), TestLockoutAfterTenFailures, auth TestAccountLockout (unlocks after 15 min); also per-IP lockout. Commit: 4164276.
- [x] An API key works via the `X-Api-Key` header. Regenerating it invalidates the old key.
  — TestAPIKeyAndRegenerate (header and `?apikey=`). Commit: 4164276.
- [x] Jobs: a demo job shows segmented progress in the UI over SSE. A restart re-queues running jobs.
  — "Self-test" job on General streams 12 segments over SSE (API test + e2e); jobs TestRestartRequeuesRunningJobs. Commit: 4164276, 053a1bc.
- [x] The scheduler table on General edits intervals and "Run now" queues a job.
  — Steppers over allowed intervals, saved with the page; scheduler tests + e2e (persists across reload). Commit: 4164276, 053a1bc.
- [x] Every primitive has a story with all states. The Dial respects reduced motion.
  — `primitives.test.tsx` fails if a primitive has no story; Dial jumps with reduced motion or "Animate dials" off (unit test; Storybook "Motion" toolbar). Commit: 053a1bc.
- [x] Shell, General, Setup steps 1/5/6 and Empty match the reference screens (tokens, spacing, type) at 1440 px and 390 px.
  — Checked side by side in the browser at 1440 and 375/390 px; deliberate differences listed in docs/DESIGN-DEVIATIONS.md. Commit: 053a1bc.
- [x] axe-core reports no serious or critical issues on these routes. Keyboard-only use works, with a visible brass focus ring.
  — Playwright + axe (WCAG 2.2 AA tags) on setup steps 1/2/5/6, Empty, General, placeholders, sign-in and 390 px; skip link and 2 px brass ring asserted. Commit: 053a1bc.
- [x] Secrets are encrypted in the DB and never appear in logs (a test asserts the redaction).
  — secrets TestStoreEncryptsAtRest (AES-256-GCM, ref-bound); logging TestRedaction across stdout, file and ring buffer; TestAPIKeyAndRegenerate scans real logs for keys and the password. Commit: 0a1f0bf.
- [x] CI is green and the README has run instructions.
  — Local only, by choice (no remote): `make ci` runs the workflow’s steps on Linux in Docker (deploy/ci.Dockerfile): gen-check, golangci-lint 0 issues, `go test -race`, Vitest, build + size check, Playwright + axe (Chromium, 5 passed), Storybook build. Green on 3b567be. README has run instructions. Commits: edf2a3d, 3b567be.
