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

echo "--> govulncheck"
govulncheck -format json ./... > "$out/govulncheck.json" || true
ran govulncheck "$out/govulncheck.json"

echo "--> OSV-Scanner"
# Exit 1 means it found something: tools/secreport decides.
osv-scanner scan source --format json -L go.mod -L web/package-lock.json > "$out/osv.json" || true
ran osv-scanner "$out/osv.json"

echo "--> npm audit"
(cd web && npm audit --omit=dev --json > "$out/npm-audit.json") || true
(cd web && npm audit --json > "$out/npm-audit-dev.json") || true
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
