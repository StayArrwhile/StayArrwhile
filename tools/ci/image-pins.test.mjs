// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { test } from 'node:test'
import { dockerfilePins, fixed, isDockerfile, main, pinsIn, ROOT, trackedFiles, verdict } from './image-pins.mjs'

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
  for (const s of ['tools/ci/publish-images.mjs', 'tools/security/image-checks.mjs', 'tools/security/signing.ps1', 'tools/release.ps1']) {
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

test('a differing pin, an image no Dockerfile names, and a doubly-pinned one are each named', () => {
  const dockerfiles = { 'deploy/a.Dockerfile': `FROM x/tool:1@sha256:${A} AS t\n`, 'deploy/b.Dockerfile': `FROM y/other:2@sha256:${A}\nFROM y/other:3@sha256:${B}\n` }
  const scripts = { 'tools/s.mjs': `const T = 'x/tool:1@sha256:${B}'\nconst Z = 'z/lone:1@sha256:${A}'\n` }
  const { problems } = verdict(dockerfiles, scripts)
  assert.equal(problems.length, 3, problems.join('\n'))
  assert.match(problems.join('\n'), /y\/other is pinned twice/)
  assert.match(problems.join('\n'), /tools\/s\.mjs pins x\/tool:1@sha256:bbbbbbbbbbbb…, but deploy\/a\.Dockerfile has x\/tool:1@sha256:aaaaaaaaaaaa…: run node tools\/ci\/image-pins\.mjs --fix/)
  assert.match(problems.join('\n'), /z\/lone, which no deploy\/\*Dockerfile names/)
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
