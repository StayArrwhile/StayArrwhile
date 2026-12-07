# Local CI: the same checks as .github/workflows/ci.yml, run on Linux in
# Docker, with no cloud service involved. A successful build means CI is green.
#   make ci      (or: docker build -f deploy/ci.Dockerfile --progress=plain .)
# The Docker image itself is checked separately by `make docker` + smoke test.
#
# F35 (CI in tiers) builds parts of it by --target:
#   quick   the Quick tier when GitHub's hosted runners can't take it (the
#           build PC's fallback): gen-check, lint, Go unit tests, vitest, the
#           hooks' tests, the toolchain versions
#   full    the Full tier, after Quick: the race suite, the browser lanes,
#           the security checks
#   green   (the default, last stage) everything: Full plus the 10k-library
#           tests, the long runs and the timed budgets, and lint and the web
#           again (make ci builds it). The Nightly runs the same checks on
#           GitHub's runners, in parts (.github/workflows/nightly.yml).
#
# v0.4.0 (field notes item 66): the checks are stages of their own, which
# BuildKit runs side by side, and the Go build cache, golangci-lint's cache
# and npm's cache are kept between runs (cache mounts), so a run only
# compiles what changed. Every check still runs on every build: the last
# stage copies each stage's "passed" mark, and CI is green only with all.

FROM golang:1.26-bookworm@sha256:ea47ee45f1284d60f9cc09cb2c3bb4f508c256b640bd8bb30342ff13d1adcb52 AS go

# alass, built as for the runtime image (a static musl binary).
FROM rust:1.100-alpine@sha256:18f976945a72e7862f00f6aa3b3c96e4abb0db4316dbb098498b0eb1b936c915 AS alass
RUN apk add --no-cache musl-dev
RUN cargo install alass-cli --version 2.0.0 --locked --root /out

# The security scanners' official images, pinned by digest (field notes F27).
FROM aquasec/trivy:0.77.0@sha256:6c905f47039ccead7e05e9c452b9a880e02d5a410d7eb6b70fa71fd9f7f54a36 AS trivy
FROM hadolint/hadolint:v2.15.1@sha256:32dac94127fd60b7b7e3fbfc65e1383b9b5e25c9bfd7b8536de7a539fe68a12d AS hadolint

# Built from a linked git worktree, .git is a file naming the worktree's
# folder inside the main checkout's .git: a host path the build can't see,
# and every git command failed on it. make ci and tools/ci/full-part.mjs
# (through tools/ci/git-context.mjs) then pass the main checkout's .git as
# the build context "gitcommon", and the base stage points the worktree at
# it. Otherwise it is this stage, which holds only a note: not empty,
# because BuildKit reused an earlier build's copy of the passed .git for an
# empty stage, so a plain docker build from a worktree read stale git.
FROM go AS nogit
RUN mkdir /nogit && echo 'No gitcommon build context was passed (tools/ci/git-context.mjs).' > /nogit/NO-GIT-CONTEXT
FROM scratch AS gitcommon
COPY --from=nogit /nogit/ /

# Playwright's image ships Node and the browsers that match @playwright/test.
# ffmpeg (with ffprobe) and alass run the real-tool subtitle test.
# deps holds every tool and dependency, and nothing of the checkout but the
# files that name them: GitHub's runners keep its layers between runs
# (tools/ci/full-part.mjs base --cache-from/--cache-to, keyed on those files),
# so a run whose dependencies didn't change builds only the stage below it.
FROM mcr.microsoft.com/playwright:v1.65.2-noble@sha256:d25b33f3d4d72b7cdc149823ebe8ced8df5d9cd2ceb543cfc92e1bfac071d2e5 AS deps
RUN apt-get update \
 && apt-get install -y --no-install-recommends make gcc libc6-dev git ffmpeg \
 && rm -rf /var/lib/apt/lists/*
COPY --from=go /usr/local/go /usr/local/go
COPY --from=alass /out/bin/alass-cli /usr/local/bin/alass
ENV PATH=/usr/local/go/bin:/root/go/bin:$PATH \
    CI=1 \
    STAYARR_REQUIRE_TOOLS=1 \
    GOFLAGS=-buildvcs=false \
    GOCACHE=/root/.cache/go-build
WORKDIR /src

# Tools and dependencies first, so code changes reuse these layers.
# The Go downloads get up to three tries: the go command gives up on the
# first dropped connection to the module proxy (apt, npm, cargo and image
# pulls each retry on their own), and a try keeps what the one before it
# fetched and compiled, so it only fetches what failed.
COPY Makefile go.mod go.sum ./
RUN --mount=type=cache,id=stayarr-ci-gobuild,target=/root/.cache/go-build \
    for try in 1 2 3; do \
      if make tools security-tools && go mod download; then exit 0; fi; \
      echo "The Go downloads failed (try $try of 3)"; \
      test "$try" = 3 || sleep $((try * 20)); \
    done; \
    exit 1
COPY --from=trivy /usr/local/bin/trivy /usr/local/bin/trivy
COPY --from=hadolint /bin/hadolint /usr/local/bin/hadolint
COPY web/package.json web/package-lock.json web/
RUN --mount=type=cache,id=stayarr-ci-npm,target=/root/.npm \
    make web-deps

# The checkout, on the dependencies: the image every check runs in.
FROM deps AS base
COPY . .
COPY --from=gitcommon / /git-common/
RUN if [ -f .git ]; then \
      name=$(sed -n 's|^gitdir: .*/worktrees/\([^/]*\)/*$|\1|p' .git); \
      if [ -z "$name" ] || [ ! -f "/git-common/worktrees/$name/HEAD" ]; then \
        echo "This is a linked git worktree, and its git folder isn't in the build. Build it with make ci, or node tools/ci/git-context.mjs <docker build arguments>."; \
        exit 1; \
      fi; \
      printf 'gitdir: /git-common/worktrees/%s\n' "$name" > .git; \
    fi \
 && git config --global --add safe.directory /src \
 && git config --global --add safe.directory /git-common \
 && git rev-parse HEAD

# --- the checks, side by side -------------------------------------------------

# Generated code is current; make lint: golangci-lint, eslint, tsc and
# (v0.2.6) prettier --check.
FROM base AS lint
RUN --mount=type=cache,id=stayarr-ci-gobuild,target=/root/.cache/go-build \
    --mount=type=cache,id=stayarr-ci-golangci,target=/root/.cache/golangci-lint \
    sh deploy/ci-green.sh lint \
 && touch /passed

# The whole Go suite under the race detector, then a second pass, twice
# over, for the packages where things run at the same time (deploy/ci-race.sh
# runs them side by side, internal/app in shards: it waits far more than it
# computes, and alone took 22 of CI's 45 minutes).
# -shuffle=on (v0.2.3): a new test order every run, so a test that leans on
# another one running first shows up here, with the seed printed, not at a
# release. The seed repeats it: go test -shuffle=<seed>.
FROM base AS race
RUN --mount=type=cache,id=stayarr-ci-gobuild,target=/root/.cache/go-build \
    sh deploy/ci-race.sh \
 && touch /passed

# Long runs, without the race detector, side by side: the parser fuzz's
# full million titles, and two simulated days of every schedule on the fake
# clock, with no goroutine or heap growth (a regression guard; the real
# soak runs 7 days in Docker). deploy/ci-green.sh, as the Nightly runs it.
FROM base AS long
RUN --mount=type=cache,id=stayarr-ci-gobuild,target=/root/.cache/go-build \
    sh deploy/ci-green.sh long \
 && touch /passed

# The web: vitest, then the Storybook build.
FROM base AS web
RUN sh deploy/ci-green.sh web \
 && touch /passed

# The binary (under 60 MiB), then the browser suite in parallel lanes
# (web/e2e/lanes.ts). Both suites lean on timing, so the browser lanes wait
# for the race suite rather than share the CPU with it: side by side, every
# lane's first steps took twice as long and phase2 ran out of time in all six.
# That goes for the 10k tests too, which therefore run after the lanes
# (race-tenk waits for this stage).
FROM base AS e2e
COPY --from=race /passed /after/race
RUN --mount=type=cache,id=stayarr-ci-gobuild,target=/root/.cache/go-build \
    make build \
 && size=$(stat -c %s bin/stayarrwhile) \
 && echo "binary: $size bytes" \
 && test "$size" -lt 62914560 \
 && npm --prefix web run e2e \
 && touch /passed

# internal/app's two 10k-library tests under the race detector, one process
# each. Under the detector they seed a tenth of the library (item 79); the
# full 10k and their budgets are in the budgets stage, without it.
# F35: after the browser lanes, not beside them (their start-up searches on a
# library that size keep many CPUs busy, and beside them v013 failed in a
# lane), so the Full tier's lanes need only the race suite before them.
FROM base AS race-tenk
COPY --from=e2e /passed /after/e2e
RUN --mount=type=cache,id=stayarr-ci-gobuild,target=/root/.cache/go-build \
    sh deploy/ci-race.sh tenk \
 && touch /passed

# The 10k budgets, timed (the Films page in 300 ms and every hot API's p95
# under 150 ms on a 10k-item library, phase 9): last, once everything else
# has finished, so they have the machine to themselves.
FROM base AS budgets
COPY --from=race /passed /after/race
COPY --from=race-tenk /passed /after/race-tenk
COPY --from=e2e /passed /after/e2e
COPY --from=long /passed /after/long
COPY --from=web /passed /after/web
COPY --from=lint /passed /after/lint
# STAYARR_BUDGETS=1: the one place the budgets are asserted; elsewhere they
# only log their times (internal/app/budgets_test.go, field notes item 146).
RUN --mount=type=cache,id=stayarr-ci-gobuild,target=/root/.cache/go-build \
    sh deploy/ci-green.sh budgets \
 && touch /passed

# The code half of the security checks (field notes F27,
# deploy/ci-security.sh): govulncheck, OSV-Scanner, npm audit, Trivy on the
# source tree, hadolint and the web-bundle check, judged by tools/secreport
# against deploy/security/allowlist.yaml. Their JSON and report stay in the
# image as /security (the Nightly keeps them as its security-<commit>
# artifact, which each release's report reads: tools/release.ps1).
FROM base AS security
RUN --mount=type=cache,id=stayarr-ci-gobuild,target=/root/.cache/go-build \
    --mount=type=cache,id=stayarr-ci-trivy,target=/root/.cache/trivy \
    SEC_OUT=/security sh deploy/ci-security.sh \
 && touch /passed

# --- the tiers (F35): --target quick, --target full --------------------------

# The toolchains agree: go.mod, the golang images, web/package.json's
# engines and the Node here (deploy/ci-versions.sh).
FROM base AS versions
RUN sh deploy/ci-versions.sh \
 && touch /passed

# The Go unit tests, as the hosted Quick tier runs them (-short: the race
# suite runs them all again in Full).
FROM base AS unit
RUN --mount=type=cache,id=stayarr-ci-gobuild,target=/root/.cache/go-build \
    sh deploy/ci-unit.sh \
 && touch /passed

# vitest alone (the web stage also builds Storybook), stopped at 8 minutes
# if it hangs, as in Quick (it takes about one); timeout's own child, so it
# is waited for.
FROM base AS vitest
WORKDIR /src/web
RUN timeout -k 30s 8m ./node_modules/.bin/vitest run \
 && touch /passed

# Quick, on the build PC: when GitHub's hosted runners can't take it
# (.github/workflows/ci.yml's quick-pc job). The commit-standard check over
# the pushed range runs in this image afterwards, with the push's range.
FROM base AS quick
COPY --from=versions /passed /passed/versions
COPY --from=lint /passed /passed/lint
COPY --from=unit /passed /passed/unit
COPY --from=vitest /passed /passed/vitest
RUN node --test --test-timeout=60000 tools/githooks tools/ci \
 && ls /passed

# Full, after Quick: the race suite, then the browser lanes, beside the
# security checks. /ci-green says which commit passed (a Full image is kept
# as stayarrwhile-ci-full:<sha>; only the green stage below may be reused by a
# release).
FROM base AS full
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
COPY --from=versions /passed /passed/versions
COPY --from=security /security /security
COPY --from=security /passed /passed/security
COPY --from=race /passed /passed/race
COPY --from=e2e /passed /passed/e2e
RUN ls /passed \
 && git status --porcelain | head -20 \
 && printf '%s%s\n' "$(git rev-parse HEAD)" "$(test -z "$(git status --porcelain)" || echo ' + local changes')" > /ci-green \
 && echo "Full green: $(cat /ci-green)"

# --- green ----------------------------------------------------------------------

FROM base AS green
# A pipe below: fail on any part of it (hadolint DL4006).
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
COPY --from=security /security /security
COPY --from=security /passed /passed/security
COPY --from=versions /passed /passed/versions
COPY --from=lint /passed /passed/lint
COPY --from=race /passed /passed/race
COPY --from=race-tenk /passed /passed/race-tenk
COPY --from=long /passed /passed/long
COPY --from=web /passed /passed/web
COPY --from=e2e /passed /passed/e2e
COPY --from=budgets /passed /passed/budgets
RUN ls /passed && echo "CI green: $(git rev-parse --short HEAD)$(git diff --quiet || echo ' + local changes')"
# What this green run was built from: the full commit, and nothing after it
# unless the checkout had uncommitted changes.
RUN git status --porcelain | head -20 \
 && printf '%s%s\n' "$(git rev-parse HEAD)" "$(test -z "$(git status --porcelain)" || echo ' + local changes')" > /ci-green \
 && cat /ci-green
