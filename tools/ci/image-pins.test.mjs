// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { test } from 'node:test'
import { dockerfilePins, dockerfileUnpinned, fixed, isDockerfile, main, pinsIn, ROOT, trackedFiles, verdict } from './image-pins.mjs'

const A = 'a'.repeat(64)
const B = 'b'.repeat(64)
const read = (paths) => Object.fromEntries(paths.map((p) => [p, readFileSync(join(ROOT, p), 'utf8')]))

test("this repo's scripts pin their images as deploy/*Dockerfile does", () => {
  const out = []
  assert.equal(main([], { log: (s) => out.push(s) }), 0, out.join('\n'))
})

test('the tools the release and publishing run are all checked', () => {
  const { dockerfiles, scripts } = trackedFiles()
  assert.ok(dockerfiles.includes('deploy/tool-images.Dockerfile'))
  for (const s of ['tools/ci/publish-images.mjs', 'tools/security/image-checks.mjs', 'tools/security/signing.ps1', 'tools/release/checks.ps1', 'tools/release/build.ps1']) {
    assert.ok(scripts.includes(s), s)
    assert.ok(pinsIn(readFileSync(join(ROOT, s), 'utf8')).length > 0, `${s} pins images`)
  }
  assert.ok(!scripts.some((s) => /\.test\./.test(s)), 'tests may hold invented digests')
})

test('pins and Dockerfile FROM lines are read', () => {
  assert.deepEqual(
    pinsIn(`x = 'ghcr.io/sigstore/cosign/cosign:v3.1.6@sha256:${A}' and registry:2@sha256:${B}`).map((p) => [p.name, p.tag]),
    [
      ['ghcr.io/sigstore/cosign/cosign', 'v3.1.6'],
      ['registry', '2'],
    ],
  )
  assert.equal(pinsIn('alpine:3.22 with no digest').length, 0)
  const df = `# FROM old/thing:1@sha256:${A} in a comment\nFROM aquasec/trivy:0.76.2@sha256:${B} AS trivy\nRUN echo x@sha256:${A}\n`
  assert.deepEqual(dockerfilePins(df).map((p) => p.ref), [`aquasec/trivy:0.76.2@sha256:${B}`])
  assert.ok(isDockerfile('deploy/Dockerfile') && isDockerfile('deploy/ci.Dockerfile') && !isDockerfile('deploy/ci.Dockerfile.dockerignore'))
})

test('a differing pin, an image no Dockerfile names, and a tag pinned to two digests are each named', () => {
  const dockerfiles = { 'deploy/a.Dockerfile': `FROM x/tool:1@sha256:${A} AS t\n`, 'deploy/b.Dockerfile': `FROM y/other:2@sha256:${A}\nFROM y/other:2@sha256:${B}\n` }
  const scripts = { 'tools/s.mjs': `const T = 'x/tool:1@sha256:${B}'\nconst Z = 'z/lone:1@sha256:${A}'\n` }
  const { problems } = verdict(dockerfiles, scripts)
  assert.equal(problems.length, 3, problems.join('\n'))
  assert.match(problems.join('\n'), /y\/other:2 is pinned twice/)
  assert.match(problems.join('\n'), /tools\/s\.mjs pins x\/tool:1@sha256:bbbbbbbbbbbb…, but deploy\/a\.Dockerfile has x\/tool:1@sha256:aaaaaaaaaaaa…: run node tools\/ci\/image-pins\.mjs --fix/)
  assert.match(problems.join('\n'), /z\/lone, which no deploy\/\*Dockerfile names/)
})

test('one image pinned under several tags, one per use: each script follows its own', () => {
  // As deploy/Dockerfile builds on node:26-alpine and golang:1.26-alpine
  // while the egress test runs node:22-alpine and CI builds on golang:1.26-bookworm.
  const C = 'c'.repeat(64)
  const D = 'd'.repeat(64)
  const dockerfiles = {
    'deploy/Dockerfile': `FROM node:26-alpine@sha256:${A} AS web\nFROM golang:1.26-alpine@sha256:${B} AS go\n`,
    'deploy/ci.Dockerfile': `FROM golang:1.26-bookworm@sha256:${C}\n`,
    'deploy/stress.Dockerfile': `FROM golang:1.26-bookworm@sha256:${C}\n`,
    'deploy/tool-images.Dockerfile': `FROM node:22-alpine@sha256:${D} AS node\n`,
  }
  const uses = `x = 'node:22-alpine@sha256:${D}'\ny = 'node:26-alpine@sha256:${A}'\n`
  const { problems, want } = verdict(dockerfiles, { 'tools/s.mjs': uses })
  assert.deepEqual(problems, [], 'different tags of one image, each pinned once, are not "pinned twice"')
  assert.deepEqual(want.get('golang').map((w) => w.tag), ['1.26-alpine', '1.26-bookworm'])
  // Dependabot moves the egress driver's node to a new digest: the script follows that pin, not the web app's.
  const bumped = { ...dockerfiles, 'deploy/tool-images.Dockerfile': `FROM node:22-alpine@sha256:${C} AS node\n` }
  const before = verdict(bumped, { 'tools/s.mjs': uses })
  assert.equal(before.problems.length, 1)
  assert.match(before.problems[0], /pins node:22-alpine@sha256:dddddddddddd…, but deploy\/tool-images\.Dockerfile has node:22-alpine@sha256:cccccccccccc…: run node tools\/ci\/image-pins\.mjs --fix/)
  const after = fixed(uses, before.want)
  assert.equal(after, `x = 'node:22-alpine@sha256:${C}'\ny = 'node:26-alpine@sha256:${A}'\n`)
  // Dependabot moves it to a new tag (22-alpine to 24-alpine) while the web
  // app's 26-alpine is the other -alpine pin: which one it follows isn't
  // clear, so --fix leaves it and the check says to pin one of them.
  const moved = { ...dockerfiles, 'deploy/tool-images.Dockerfile': `FROM node:24-alpine@sha256:${C} AS node\n` }
  assert.equal(fixed(`x = 'node:22-alpine@sha256:${D}'`, verdict(moved, {}).want), `x = 'node:22-alpine@sha256:${D}'`, 'two -alpine pins: which one is not clear, so --fix leaves it')
  assert.match(verdict(moved, { 'tools/s.mjs': `x = 'node:22-alpine@sha256:${D}'` }).problems[0], /which of theirs it follows isn't clear \(node:26-alpine@sha256:aaaaaaaaaaaa…, node:24-alpine@sha256:cccccccccccc…\): pin one of them/)
  // The same tag pinned to two digests is still a conflict.
  const twice = { ...dockerfiles, 'deploy/stress.Dockerfile': `FROM golang:1.26-bookworm@sha256:${D}\n` }
  assert.match(verdict(twice, {}).problems.join('\n'), /golang:1\.26-bookworm is pinned twice in the Dockerfiles/)
})

test('an image named by its tag alone, with no digest, is named too', () => {
  const dockerfiles = { 'deploy/tool-images.Dockerfile': `FROM alpine:3.22@sha256:${A} AS alpine\nFROM registry:2@sha256:${B} AS registry\n` }
  const script = (body) => verdict(dockerfiles, { 'tools/s.mjs': body }).problems
  // The case that slipped through: a script ran alpine:3.24, which no pin covered.
  const [p, ...rest] = script("run('docker', ['run', '--rm', 'alpine:3.24', 'wget'])\n")
  assert.equal(rest.length, 0)
  assert.match(p, /tools\/s\.mjs runs alpine:3\.24 with no digest[^:]*: pin it as deploy\/tool-images\.Dockerfile does \(alpine:3\.22@sha256:aaaaaaaaaaaa…\)/)
  assert.equal(script("x = 'registry:2'\n").length, 1)
  assert.equal(script('docker run alpine:latest true\n').length, 1)
  // Any image named by tag alone, not only those a Dockerfile pins: with a
  // registry or namespace path, where an image goes, or a string that is the
  // reference alone. Each says to pin it and add it to tool-images.Dockerfile.
  for (const unknown of [
    "x = 'docker.io/library/alpine:3.24'",
    "x = 'aquasec/trivy:0.77.0'",
    "x = 'localhost:5000/ghcr/x:1.0'",
    "x = 'golang:1.26-alpine'",
    "x = 'my-alpine:3.24'",
    'docker run --rm -v "$d:/w" busybox:1.36 true',
    'FROM --platform=$BUILDPLATFORM node:26-alpine AS web',
    '    image: postgres:16',
    '      - uses: docker://koalaman/shellcheck:v0.11.0',
  ]) {
    const found = script(`${unknown}\n`)
    assert.equal(found.length, 1, unknown)
    assert.match(found[0], /with no digest[^:]*: pin it by digest \([^)]*@sha256:…\) and add it to deploy\/tool-images\.Dockerfile/, unknown)
  }
  // Not an image named by tag: a pinned one, an import, a comment, this
  // project's own image, a host:port, a registry's host:port on its own,
  // PowerShell's $env:, Trivy's database, a style, a format string.
  for (const fine of [
    `x = 'alpine:3.22@sha256:${A}'`,
    "import { test } from 'node:test'",
    '# alpine:3.24 was here once',
    '  // alpine:3.24 in a comment',
    "x = 'stayarr-dryrun-registry:5000/ghcr/x'",
    "x = 'stayarrwhile:v0.4.5'",
    'docker run --rm stayarrwhile-ci:$sha cat /ci-green',
    "x = 'docker.io/stayarrwhile/stayarrwhile:v0.4.5'",
    "x = '127.0.0.1:6262'",
    "x = 'host.docker.internal:6262'",
    'docker run -d -p 6262:6262 --user 1000:1000 "$image"',
    '$env:E2E_MEDIA2 = $Out',
    'trivy fs --db-repository ghcr.io/aquasecurity/trivy-db:2 .',
    '<body style="top:30px">',
    "Say ('{0,2}:{1:00}' -f 1, 2)",
  ]) {
    assert.deepEqual(script(`${fine}\n`), [], fine)
  }
  // --fix can't choose a digest for it: the check still fails after.
  assert.equal(fixed("'alpine:3.24'", verdict(dockerfiles, {}).want), "'alpine:3.24'")
})

test('a Dockerfile that pulls an image by its tag alone is named: its frontend, a FROM, a COPY --from, a RUN --mount', () => {
  const at = (text) => verdict({ 'deploy/x.Dockerfile': text }, {}).problems
  // The release image's build pulled its frontend by tag: whatever docker/dockerfile:1.7 pointed to that day read the file.
  const [syntax, ...none] = at(`# syntax=docker/dockerfile:1.7\nFROM alpine:3.24@sha256:${A}\n`)
  assert.equal(none.length, 0)
  assert.match(syntax, /deploy\/x\.Dockerfile pulls docker\/dockerfile:1\.7 by its tag alone \(its # syntax= line[^)]*\)[^:]*: pin it by digest \(docker\/dockerfile:1\.7@sha256:…\), or drop the line/)
  for (const [text, ref] of [
    ['FROM alpine:3.24\n', 'alpine:3.24'],
    ['FROM --platform=$BUILDPLATFORM node:26-alpine AS web\n', 'node:26-alpine'],
    [`FROM alpine:3.24@sha256:${A} AS a\nCOPY --from=busybox:1.36 /bin/sh /sh\n`, 'busybox:1.36'],
    [`FROM alpine:3.24@sha256:${A}\nRUN --mount=type=bind,from=golang:1.26,source=/usr,target=/u true\n`, 'golang:1.26'],
    [`FROM alpine:3.24@sha256:${A}\nRUN --mount=type=cache,target=/c \\\n    --mount=from=ghcr.io/x/y:2,target=/y true\n`, 'ghcr.io/x/y:2'],
    ['#syntax=docker/dockerfile:1\nFROM scratch\n', 'docker/dockerfile:1'],
  ]) {
    const found = at(text)
    assert.equal(found.length, 1, `${text}: ${found.join('; ')}`)
    assert.ok(found[0].includes(` pulls ${ref} by its tag alone `), found[0])
  }
  // Not pulled by tag: a pinned image or frontend, a stage the file built, a
  // stage's number, scratch, a comment, and a syntax line below the
  // directives (a plain comment ends them, as BuildKit reads them).
  assert.deepEqual(
    dockerfileUnpinned(
      [
        `# syntax=docker/dockerfile:1.7@sha256:${B}`,
        `FROM --platform=$BUILDPLATFORM golang:1.26-bookworm@sha256:${A} AS go`,
        'FROM go AS nogit',
        'FROM scratch AS empty',
        `FROM alpine:3.24@sha256:${B}`,
        '# FROM old/thing:1 in a comment',
        '# syntax=docker/dockerfile:1.7 below the top is a comment',
        'COPY --from=go /out/x /x',
        'COPY --from=0 /a /a',
        'RUN --mount=type=cache,id=c,target=/root/.cache true',
        'RUN --mount=type=bind,from=nogit,source=/x,target=/x true',
      ].join('\n'),
    ),
    [],
  )
  // Every Dockerfile here pulls each image by its digest.
  for (const [path, text] of Object.entries(read(trackedFiles().dockerfiles))) assert.deepEqual(dockerfileUnpinned(text), [], path)
})

test("a Dependabot bump of a Dockerfile fails the check until --fix brings the scripts along", () => {
  const { dockerfiles, scripts } = trackedFiles()
  const dfs = read(dockerfiles)
  const sc = read(scripts)
  // As Dependabot would: a new Trivy in ci.Dockerfile, and a new cosign in tool-images.Dockerfile.
  dfs['deploy/ci.Dockerfile'] = dfs['deploy/ci.Dockerfile'].replace(/aquasec\/trivy:[^@\s]+@sha256:[0-9a-f]{64}/, `aquasec/trivy:0.99.0@sha256:${A}`)
  dfs['deploy/tool-images.Dockerfile'] = dfs['deploy/tool-images.Dockerfile'].replace(
    /ghcr\.io\/sigstore\/cosign\/cosign:[^@\s]+@sha256:[0-9a-f]{64}/,
    `ghcr.io/sigstore/cosign/cosign:v9.9.9@sha256:${B}`,
  )
  const before = verdict(dfs, sc)
  const named = before.problems.join('\n')
  for (const s of ['tools/ci/publish-images.mjs', 'tools/security/image-checks.mjs', 'tools/security/signing.ps1']) assert.match(named, new RegExp(s.replaceAll('.', '\\.')))
  const after = Object.fromEntries(Object.entries(sc).map(([p, t]) => [p, fixed(t, before.want)]))
  assert.deepEqual(verdict(dfs, after).problems, [])
  assert.match(after['tools/ci/publish-images.mjs'], /aquasec\/trivy:0\.99\.0@sha256:a{64}/)
  assert.match(after['tools/security/signing.ps1'], /cosign:v9\.9\.9@sha256:b{64}/)
})
