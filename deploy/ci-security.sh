#!/bin/sh
# The code half of the release's security checks (field notes F27, v0.4.0),
# for deploy/ci.Dockerfile (and `make security`). Each tool writes its JSON
# into $SEC_OUT; tools/secreport judges them against
# deploy/security/allowlist.yaml and writes the report. The image half
# (Trivy on the image, SBOMs, ZAP, the egress test) and gitleaks over the
# commits run at every release: tools/release.ps1 and
# tools/security/image-checks.mjs.
#
#   govulncheck   Go dependencies, reachability-aware (called code fails)
#   OSV-Scanner   go.mod and web/package-lock.json
#   npm audit     the web app's runtime packages; and every package, high and critical
#   Trivy (fs)    the source tree: dependencies, Dockerfiles, secrets
#   hadolint      the Dockerfiles
#   the web app   names no outside host it could load from (tools/security/bundle-urls.mjs)
# (staticcheck runs inside golangci-lint, in make lint.)
#
# The scanners read public vulnerability databases (vuln.go.dev, api.osv.dev,
# the npm registry, Trivy's database); they send package names and versions,
# never anything about a library or its owner.
set -eu
out=${SEC_OUT:-/tmp/security}
mkdir -p "$out"
fail=0
ran() { # tool, file: the tool must have written JSON
  if [ ! -s "$2" ]; then
    echo "✕ $1 wrote nothing to $2"
    fail=1
  fi
}

# The scanners that ask an online database (govulncheck, OSV-Scanner, npm
# audit) are asked again when they can't reach it (deploy/ci-tries.sh), and
# a run that still fails fails here: its JSON may stop part way, or be the
# scanner's error, and read as clean.
. deploy/ci-tries.sh

echo "--> govulncheck"
# In JSON it exits 0 whatever it finds (tools/secreport decides); anything
# else is an error, such as vuln.go.dev not answering.
govuln() { govulncheck -format json ./... > "$out/govulncheck.json"; }
if ! tries 0 govuln; then
  echo "✕ govulncheck couldn't finish (the Go vulnerability database, vuln.go.dev, may not be answering)"
  fail=1
fi
ran govulncheck "$out/govulncheck.json"

echo "--> OSV-Scanner"
# Exit 1 means it found something: tools/secreport decides. Any other code is
# an error. Its other source, as Trivy has one: the offline databases it
# downloads from osv-vulnerabilities.storage.googleapis.com, not api.osv.dev.
osv() { osv-scanner scan source --format json "$@" -L go.mod -L web/package-lock.json > "$out/osv.json"; }
if ! tries "0 1" osv; then
  echo "    OSV-Scanner couldn't ask api.osv.dev; trying its offline databases"
  if ! tries "0 1" osv --offline-vulnerabilities --download-offline-databases; then
    echo "✕ OSV-Scanner couldn't finish from either source"
    fail=1
  fi
fi
ran osv-scanner "$out/osv.json"

echo "--> npm audit"
# npm audit exits 1 when it finds something and when it can't reach the
# registry alike, and prints that error as JSON too ({"message": ...,
# "error": ...}): a run counts once its file is a report, which names its
# auditReportVersion. tools/secreport refuses anything else as well.
npm_audit() { # the file to write, then npm audit's own arguments
  _file=$1
  shift
  (cd web && npm audit "$@" --json > "$_file") || true
  grep -q '"auditReportVersion"' "$_file"
}
if ! tries 0 npm_audit "$out/npm-audit.json" --omit=dev; then
  echo "✕ npm audit couldn't finish (the npm registry's advisories may not be answering)"
  fail=1
fi
if ! tries 0 npm_audit "$out/npm-audit-dev.json"; then
  echo "✕ npm audit (every package) couldn't finish (the npm registry's advisories may not be answering)"
  fail=1
fi
ran "npm audit" "$out/npm-audit.json"
ran "npm audit (all)" "$out/npm-audit-dev.json"

echo "--> Trivy (the source tree)"
trivy_fs() {
  trivy fs --quiet --scanners vuln,misconfig,secret --format json --output "$out/trivy-fs.json" \
    --skip-dirs web/node_modules --skip-dirs .git --skip-dirs testdata "$@" \
    . || true
}
trivy_fs
# Trivy takes its database from mirror.gcr.io, then ghcr.io, but a failure
# part way through the first (4 Dec 2026: a layer answered 404) ends the
# run instead of moving on. Then the second source is asked by name.
if [ ! -s "$out/trivy-fs.json" ]; then
  echo "    Trivy's first database source failed; asking the second (ghcr.io)"
  trivy_fs --db-repository ghcr.io/aquasecurity/trivy-db:2
fi
ran trivy "$out/trivy-fs.json"

echo "--> hadolint"
hadolint --no-fail --format json deploy/Dockerfile deploy/ci.Dockerfile deploy/stress.Dockerfile > "$out/hadolint.json" || true
ran hadolint "$out/hadolint.json"

echo "--> the web bundle names no outside host it could load from"
(cd web && npx vite build --outDir /tmp/sec-webdist --emptyOutDir --logLevel warn)
node tools/security/bundle-urls.mjs /tmp/sec-webdist "$out/checks-web.json"
ran "the web-bundle check" "$out/checks-web.json"

[ "$fail" = 0 ] || exit 1
echo "--> tools/secreport"
go run ./tools/secreport -in "$out" \
  -require govulncheck,osv,npm-audit,npm-audit-dev,trivy-fs,hadolint \
  -commit "$(git rev-parse HEAD 2>/dev/null || echo unknown)" \
  -md "$out/code-report.md" -json "$out/code-report.json"
