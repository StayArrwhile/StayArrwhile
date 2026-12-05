#!/bin/sh
# The Go unit tests (-short) for CI's Quick tier (field notes F35): on
# GitHub's hosted runners and in deploy/ci.Dockerfile's quick target.
# internal/app boots a server per test and mostly waits, so its tests run in
# $UNIT_SHARDS processes beside the rest of the suite (as tools/preflight.mjs
# and deploy/ci-race.sh do); alone it took 4.5 of Quick's minutes.
#   sh deploy/ci-unit.sh
set -eu

shards=${UNIT_SHARDS:-4}
out=$(mktemp -d)

go test -short -list '.*' ./internal/app | grep -E '^(Test|Example|Fuzz)' > "$out/app-tests"
rest=$(go list ./... | grep -v '/internal/app$')

names=""
start() { # name, command...
  name=$1
  shift
  # set +e: a failing test must still let the subshell write its code.
  ( set +e; "$@" > "$out/$name.log" 2>&1; echo $? > "$out/$name.code" ) &
  names="$names $name"
}

# shellcheck disable=SC2086 # the package list splits on purpose
start rest go test -short $rest
i=0
while [ "$i" -lt "$shards" ]; do
  list=$(awk -v n="$shards" -v i="$i" 'NR % n == i' "$out/app-tests" | paste -sd '|' -)
  if [ -n "$list" ]; then
    start "app$((i + 1))" go test -short -run "^($list)\$" ./internal/app
  fi
  i=$((i + 1))
done
wait

fail=0
for n in $names; do
  if [ "$(cat "$out/$n.code")" = 0 ]; then
    echo "● $n: $(grep -c '^ok' "$out/$n.log") package(s) passed"
  else
    fail=1
    echo "✕ $n failed:"
    cat "$out/$n.log"
  fi
done
echo "Go unit tests: internal/app in $shards shards ($(wc -l < "$out/app-tests") tests) beside the other packages"
rm -rf "$out"
exit "$fail"
