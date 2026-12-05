#!/bin/sh
# The toolchains agree (field notes F35): CI's Quick tier runs on GitHub's
# hosted runners with setup-go and setup-node, the other tiers in
# deploy/ci.Dockerfile, so both must build with the same Go and Node.
#   - Go: go.mod's "go X.Y" is the golang:X.Y image in ci.Dockerfile and
#     stress.Dockerfile, and the go on PATH (when there is one).
#   - Node: web/package.json's engines.node ("26.x") is the node on PATH,
#     which in ci.Dockerfile is the Playwright image's.
# Run from the repository root: sh deploy/ci-versions.sh
set -eu

fail=0
say() { echo "ci-versions: $*"; }

gomod=$(sed -n 's/^go \([0-9][0-9]*\.[0-9][0-9]*\).*/\1/p' go.mod)
[ -n "$gomod" ] || { say "go.mod has no go line"; exit 1; }
for f in deploy/ci.Dockerfile deploy/stress.Dockerfile; do
  img=$(sed -n 's/^FROM golang:\([0-9][0-9]*\.[0-9][0-9]*\)-.*/\1/p' "$f" | head -n 1)
  if [ "$img" != "$gomod" ]; then
    say "$f builds with golang:$img, but go.mod says go $gomod"
    fail=1
  fi
done
if command -v go >/dev/null 2>&1; then
  have=$(go env GOVERSION | sed 's/^go\([0-9][0-9]*\.[0-9][0-9]*\).*/\1/')
  if [ "$have" != "$gomod" ]; then
    say "go on PATH is $(go env GOVERSION), but go.mod says go $gomod"
    fail=1
  fi
fi

engines=$(sed -n 's/^ *"node": "\([0-9][0-9]*\)\.x".*/\1/p' web/package.json | head -n 1)
[ -n "$engines" ] || { say 'web/package.json has no engines.node of the form "NN.x"'; exit 1; }
if command -v node >/dev/null 2>&1; then
  have=$(node -p 'process.versions.node.split(".")[0]')
  if [ "$have" != "$engines" ]; then
    say "node on PATH is $(node --version), but web/package.json's engines say $engines.x"
    fail=1
  fi
fi

[ "$fail" = 0 ] && say "Go $gomod and Node $engines.x everywhere"
exit "$fail"
