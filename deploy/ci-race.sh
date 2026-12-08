#!/bin/sh
# The whole Go suite under the race detector, for deploy/ci.Dockerfile
# (v0.4.0, field notes item 66). Nothing is left out; it only runs at once
# what used to run one after the other.
#
#   sh deploy/ci-race.sh          the suite, but internal/app's 10k-library tests
#   sh deploy/ci-race.sh tenk     internal/app's 10k-library tests (TestTenThousand*)
#
# internal/app boots a full server per test and spends most of its time
# waiting (timers, polls, shutdowns), not computing: on its own it took 22
# of a 45-minute CI. Its tests are split into $RACE_SHARDS processes, each
# with its own -shuffle order, which run beside the rest of the suite and
# the second, twice-over pass over the packages where things run at the
# same time. Its two 10k-library tests run as a part of their own, one
# process each. Under the race detector they seed a tenth of their library
# (raceShrink, item 79): at the full 17,000 items they took about 9.5
# minutes, and the browser lanes wait for them. The full size is seeded and
# timed without the detector, in the budgets stage. Every test still runs in a process
# of its own package's binary, as before; a shard's output names its tests.
#
# A failing shard prints its seed (-shuffle=<seed>) and its test list, so
#   go test -race -count=1 -shuffle=<seed> -run '<list>' ./internal/app
# repeats it.
#
# RACE_ONLY="rest twice app0 …" runs only those parts of the main suite:
# CI's Full on GitHub's runners (FULL_RUNNER=hosted) spreads the parts over
# several machines of four cores each, which together run them all
# (.github/workflows/ci.yml, tools/ci/full-part.mjs). Unset, every part runs.
set -eu

part=${1:-main}
shards=${RACE_SHARDS:-8}
out=${RACE_OUT:-/tmp/race-$part}
only=${RACE_ONLY:-}
mkdir -p "$out"
tenk='^TestTenThousand'

pids=""
names=""
start() { # name, command…
  name=$1
  shift
  # set +e: the subshell inherits -e, which would end it on a failing test
  # before it writes the code, and the failure's log would never be shown.
  ( set +e; "$@" > "$out/$name.log" 2>&1; echo $? > "$out/$name.code" ) &
  pids="$pids $!"
  names="$names $name"
}
wanted() { # name: in RACE_ONLY, or RACE_ONLY unset
  [ -z "$only" ] && return 0
  case " $only " in *" $1 "*) return 0 ;; esac
  return 1
}
# Unset, rest and twice run whole: their halves only when asked for by name.
wanted_half() { [ -n "$only" ] && wanted "$1"; }
half() { # h, packages…: every other package, from the h-th
  h=$1
  shift
  printf '%s\n' "$@" | awk -v h="$h" 'NR % 2 == h' | paste -sd ' ' -
}

if [ -n "$only" ]; then
  [ "$part" = main ] || { echo "race: RACE_ONLY is for the main suite, not $part"; exit 2; }
  for p in $only; do
    case "$p" in
      rest | twice | rest[01] | twice[01]) ;;
      app[0-9] | app[0-9][0-9])
        [ "${p#app}" -lt "$shards" ] || { echo "race: RACE_ONLY names $p, but there are $shards shards (app0 to app$((shards - 1)))"; exit 2; } ;;
      *) echo "race: RACE_ONLY names $p: the parts are rest, twice, rest0, rest1, twice0, twice1 and app0 to app$((shards - 1))"; exit 2 ;;
    esac
  done
fi

# internal/app's test list (it builds the package under the race detector),
# when an app part runs.
case " ${only:-app} " in
  *" app"*) go test -race -list '.*' ./internal/app | grep -E '^(Test|Example|Fuzz)' > "$out/app-tests" ;;
  *) : > "$out/app-tests" ;;
esac

if [ "$part" = tenk ]; then
  grep -E "$tenk" "$out/app-tests" > "$out/tenk-tests"
  echo "race (tenk): $(wc -l < "$out/tenk-tests") 10k-library tests of internal/app, one process each"
  for t in $(cat "$out/tenk-tests"); do
    start "$t" go test -race -count=1 -timeout 30m -run "^$t\$" ./internal/app
  done
else
  # The second pass, twice over and in another order: the poller, the job
  # queue, the importer, the bus and its subscribers. The long hunt is on
  # demand: make stress.
  twice="./internal/acquire/... ./internal/downloads/... ./internal/events/... ./internal/importer/...
./internal/jobs/... ./internal/mediaserver/... ./internal/metadata/... ./internal/notify/...
./internal/requests/... ./internal/scheduler/..."
  rest=$(go list ./... | grep -v '/internal/app$')
  grep -vE "$tenk" "$out/app-tests" > "$out/main-tests" || true
  if [ -n "$only" ]; then
    echo "race: the parts $only of the main suite (internal/app's tests in $shards shards; the 10k tests run apart)"
  else
    echo "race: internal/app's $(wc -l < "$out/main-tests") tests in $shards shards, beside the rest of the suite and the second pass (the 10k tests run apart)"
  fi
  if wanted rest; then
    # shellcheck disable=SC2086 # word splitting is wanted: package lists
    start rest go test -race -count=1 -shuffle=on -timeout 30m $rest
  fi
  if wanted twice; then
    # shellcheck disable=SC2086
    start twice go test -race -count=2 -shuffle=on -timeout 20m $twice
  fi
  # rest0 and rest1, twice0 and twice1: each half of its package list
  # (every other package), for runners that take one half each.
  for h in 0 1; do
    if wanted_half "rest$h"; then
      # shellcheck disable=SC2086
      start "rest$h" go test -race -count=1 -shuffle=on -timeout 30m $(half "$h" $rest)
    fi
    if wanted_half "twice$h"; then
      # shellcheck disable=SC2086
      start "twice$h" go test -race -count=2 -shuffle=on -timeout 20m $(half "$h" $twice)
    fi
  done
  i=0
  while [ "$i" -lt "$shards" ]; do
    # Every shards-th test from the i-th: an even mix of fast and slow.
    list=$(awk -v n="$shards" -v i="$i" 'NR % n == i' "$out/main-tests" | paste -sd '|' -)
    if [ -n "$list" ] && wanted "app$i"; then
      start "app$i" go test -race -count=1 -shuffle=on -timeout 30m -run "^($list)\$" ./internal/app
    fi
    i=$((i + 1))
  done
fi
[ -n "$names" ] || { echo "race ($part): no part to run"; exit 2; }

# shellcheck disable=SC2086
wait $pids
failed=""
for name in $names; do
  code=$(cat "$out/$name.code")
  tail_lines=$(grep -E '^(ok|FAIL|---|panic|-test.shuffle)' "$out/$name.log" | tail -40 || true)
  if [ "$code" = 0 ]; then
    echo "● passed  $name"
    echo "$tail_lines" | grep -E '^ok' | sed 's/^/          /' || true
  else
    failed="$failed $name"
    echo "✕ failed  $name (exit $code):"
    cat "$out/$name.log"
  fi
done
if [ -n "$failed" ]; then
  echo "race ($part): failed:$failed"
  exit 1
fi
echo "race ($part): every shard passed"
