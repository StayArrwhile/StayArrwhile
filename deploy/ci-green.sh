#!/bin/sh
# The parts of deploy/ci.Dockerfile's green target beyond Full, one at a
# time: its stages run them, and so does the Nightly on GitHub's runners
# (tools/ci/full-part.mjs), so both run the same thing.
#
#   sh deploy/ci-green.sh lint      generated code is current; make lint
#                                   (golangci-lint, eslint, tsc, prettier)
#   sh deploy/ci-green.sh long      long runs, without the race detector,
#                                   side by side: the parser fuzz's full
#                                   million titles, and two simulated days of
#                                   every schedule on the fake clock, with no
#                                   goroutine or heap growth
#   sh deploy/ci-green.sh web       vitest, then the Storybook build
#   sh deploy/ci-green.sh budgets   the 10k budgets, timed: the Films page in
#                                   300 ms and every hot API's p95 under 150 ms
#                                   on a 10k-item library (STAYARR_BUDGETS=1,
#                                   the one place they're asserted)
set -u

case "${1:-}" in
  lint)
    make gen-check && make lint
    ;;
  long)
    go test -count=1 -run TestFuzzNoPanic ./internal/parser > /tmp/fuzz.log 2>&1 &
    fuzz=$!
    STAYARR_SOAK_DAYS=2 go test -count=1 -timeout 30m -run TestSoakAccelerated -v ./internal/app > /tmp/soak.log 2>&1 &
    soak=$!
    wait "$fuzz"
    f=$?
    wait "$soak"
    s=$?
    cat /tmp/fuzz.log /tmp/soak.log
    test "$f" = 0 && test "$s" = 0
    ;;
  web)
    make test-web && npm --prefix web run build-storybook -- -o storybook-static --quiet
    ;;
  budgets)
    STAYARR_BUDGETS=1 go test -count=1 -run 'TestTenThousand|TestBulkTenThousand' -v ./internal/app
    ;;
  *)
    echo "ci-green: lint, long, web or budgets (got '${1:-}')"
    exit 2
    ;;
esac
