#!/bin/sh
# What a job of the Release workflow (.github/workflows/release.yml) may
# run, and where, before it builds anything:
#
#   candidate  on main, at the release commit
#   assets     on the tag vX.Y.Z itself, which Images published
#   rehearsal  on any branch, with a version that ends in -rehearsal, so
#              nothing it makes can pass for the release
#
# A release (candidate, assets) needs the green Nightly's run, whose code
# scans go into its security report. Reads VERSION, STAGE, REF and
# NIGHTLY_RUN from the environment; $1 is the job (candidate or assets).
#
#   sh tools/release/where.sh candidate
set -eu

job=${1:-}
fail() {
  echo "::error::$1"
  exit 1
}

# The whole value, not a line of it: grep reads lines, so one with a newline
# in it could pass on its first line alone.
nl='
'
case "$VERSION" in
  *"$nl"*) fail "The version is one line, like v0.4.5." ;;
esac
printf '%s\n' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z][0-9A-Za-z.-]*)?$' ||
  fail "\"$VERSION\" isn't a version like v0.4.5."
previous=${PREVIOUS:-}
case "$previous" in
  '') ;;
  *"$nl"*) fail "previous is one line, like v0.4.4." ;;
  *)
    printf '%s\n' "$previous" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z][0-9A-Za-z.-]*)?$' ||
      fail "previous is a release's tag, like v0.4.4, not \"$previous\"."
    ;;
esac
case "$NIGHTLY_RUN" in
  '') ;;
  *[!0-9]*) fail "nightly_run is a run's number (Actions, Nightly, the run's link), not \"$NIGHTLY_RUN\"." ;;
esac

case "$STAGE" in
  rehearsal)
    case "$VERSION" in
      *-rehearsal) ;;
      *) fail "A rehearsal's version ends in -rehearsal ($VERSION-rehearsal), so nothing it makes can pass for the release." ;;
    esac
    ;;
  candidate | assets)
    [ "$STAGE" = "$job" ] || fail "The $job job doesn't run for the $STAGE."
    case "$VERSION" in
      *-rehearsal) fail "$VERSION is a rehearsal's version: choose the rehearsal stage." ;;
    esac
    if [ "$STAGE" = candidate ] && [ "$REF" != refs/heads/main ]; then
      fail "A release's candidate runs on main, at the release commit, not on $REF (a rehearsal runs anywhere)."
    fi
    if [ "$STAGE" = assets ] && [ "$REF" != "refs/tags/$VERSION" ]; then
      fail "A release's assets run on its tag, refs/tags/$VERSION, once Images has published it; not on $REF."
    fi
    [ -n "$NIGHTLY_RUN" ] ||
      fail "A release needs the green Nightly on its commit for its security report: give its run (nightly_run). tools\\release.ps1 does."
    ;;
  *) fail "Unknown stage \"$STAGE\": candidate, assets or rehearsal." ;;
esac

echo "Release $VERSION, the $STAGE ($job), on $REF${NIGHTLY_RUN:+, with the code scans of Nightly run $NIGHTLY_RUN}."
