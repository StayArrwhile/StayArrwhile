#!/bin/sh
# The parts of deploy/ci.Dockerfile's green target beyond Full, one at a
# time: its stages run them, and so does the Nightly on GitHub's runners
# (tools/ci/full-part.mjs), so both run the same thing.
#
#   sh deploy/ci-green.sh lint      generated code is current; make lint
#                                   (golangci-lint, eslint, tsc, prettier)
#   sh deploy/ci-green.sh fuzz      the parser fuzz's full million titles,
#                                   without the race detector
#   sh deploy/ci-green.sh soak      two simulated days of every schedule on
#                                   the fake clock, with no goroutine or heap
#                                   growth (a regression guard; the real soak
#                                   runs 7 days in Docker)
#   sh deploy/ci-green.sh long      fuzz and soak side by side (the green
#                                   target's long stage, on a machine with
#                                   CPUs to spare; the Nightly runs them as
#                                   parts of their own)
#   sh deploy/ci-green.sh web       vitest, then the Storybook build
#   sh deploy/ci-green.sh budgets   the 10k budgets, timed: the Films page in
#                                   300 ms and every hot API's p95 under 150 ms
#                                   on a 10k-item library (STAYARR_BUDGETS=1,
#                                   the one place they're asserted)
#
# The fuzz and the soak have no time budget of their own: they use every
# CPU they get. Their -timeout only stops a hang, so it is generous: on a
# four-CPU runner, beside the soak, the fuzz ran past go test's default 10
# minutes. vitest takes about a minute; timeout(1) stops a run that hangs
# at 8, and vitest then names what was still running (web/src/test/
# stillRunning.ts), as in Quick. vitest is timeout's own child, so it is
# waited for (and killed 30 s later if it can't stop): under make, make's
# shell died on the signal and vitest was left running.
set -u

case "${1:-}" in
  lint)
    make gen-check && make lint
    ;;
  fuzz)
    go test -count=1 -timeout 30m -run TestFuzzNoPanic ./internal/parser
    ;;
  soak)
    STAYARR_SOAK_DAYS=2 go test -count=1 -timeout 30m -run TestSoakAccelerated -v ./internal/app
    ;;
  long)
    sh "$0" fuzz > /tmp/fuzz.log 2>&1 &
    fuzz=$!
    sh "$0" soak > /tmp/soak.log 2>&1 &
    soak=$!
    wait "$fuzz"
    f=$?
    wait "$soak"
    s=$?
    cat /tmp/fuzz.log /tmp/soak.log
    test "$f" = 0 && test "$s" = 0
    ;;
  web)
    (cd web && timeout -k 30s 8m ./node_modules/.bin/vitest run) && npm --prefix web run build-storybook -- -o storybook-static --quiet
    ;;
  budgets)
    STAYARR_BUDGETS=1 go test -count=1 -run 'TestTenThousand|TestBulkTenThousand' -v ./internal/app
    ;;
  *)
    echo "ci-green: lint, fuzz, soak, long, web or budgets (got '${1:-}')"
    exit 2
    ;;
esac
