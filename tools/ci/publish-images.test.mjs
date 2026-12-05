// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// The pure parts; the whole run is proven by --dry-run against a throwaway registry.
import assert from 'node:assert/strict'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import {
  asThisUser,
  buildArgs,
  cosignArgs,
  cosignEnvNames,
  IMAGES,
  KEYLESS_IDENTITY,
  labelsFor,
  loginsDir,
  manifestBytes,
  platformsOf,
  checkPlatforms,
  refsFor,
  REPO_URL,
  reportJson,
  tagArgs,
  tagsFor,
  throwawayOnly,
} from './publish-images.mjs'

test('every platform is published, never one alone', () => {
  assert.deepEqual(checkPlatforms(['linux/amd64', 'linux/arm64']), ['linux/amd64', 'linux/arm64'])
  // A rehearsal on one platform stopped at "index annotations not supported for single platform export".
  assert.throws(() => checkPlatforms(['linux/amd64']), /every platform .* leave out linux\/arm64/)
  assert.throws(() => checkPlatforms(['linux/amd64', 'linux/s390x']), /unknown platform linux\/s390x/)
  // The workflows ask for both, with nothing to narrow them.
  const images = readFileSync(new URL('../../.github/workflows/images.yml', import.meta.url), 'utf8')
  assert.doesNotMatch(images, /IMAGE_PLATFORMS/)
  for (const m of images.matchAll(/PLATFORMS: (.*)/g)) assert.deepEqual(checkPlatforms(m[1].trim().split(',')), PLATFORMS_BOTH)
})
const PLATFORMS_BOTH = ['linux/amd64', 'linux/arm64']

test("--report: the digest, the tags, and each repo as this machine's docker reaches it", () => {
  const reg = 'stayarr-dryrun-registry:5000'
  const r = {
    digest: `sha256:${'c'.repeat(64)}`,
    tags: ['v9.9.9-rehearsal', '9.9.9-rehearsal'],
    refs: refsFor([`${reg}/ghcr/stayarrwhile/stayarrwhile`, `${reg}/dockerhub/stayarrwhile/stayarrwhile`], ['v9.9.9-rehearsal', '9.9.9-rehearsal']),
    platforms: [{ platform: 'linux/amd64', digest: `sha256:${'d'.repeat(64)}`, bytes: 73e6, sbom: 'x' }],
  }
  const j = reportJson(r, (ref) => ref.replace(reg, 'localhost:5123'))
  assert.equal(j.digest, r.digest)
  assert.deepEqual(j.repos, ['localhost:5123/ghcr/stayarrwhile/stayarrwhile', 'localhost:5123/dockerhub/stayarrwhile/stayarrwhile'])
  assert.deepEqual(j.platforms, [{ platform: 'linux/amd64', digest: `sha256:${'d'.repeat(64)}`, bytes: 73e6 }])
})

test('a release is vX.Y.Z, X.Y.Z, X.Y and latest; a suffixed one only its own', () => {
  assert.deepEqual(tagsFor({ track: 'release', version: 'v0.4.5' }), ['v0.4.5', '0.4.5', '0.4', 'latest'])
  assert.deepEqual(tagsFor({ track: 'release', version: '1.2.3' }), ['v1.2.3', '1.2.3', '1.2', 'latest'])
  assert.deepEqual(tagsFor({ track: 'release', version: 'v0.7.0-rc.1' }), ['v0.7.0-rc.1', '0.7.0-rc.1'])
  assert.deepEqual(tagsFor({ track: 'nightly' }), ['nightly'])
  assert.throws(() => tagsFor({ track: 'release', version: 'v0.4' }), /vX\.Y\.Z/)
  assert.throws(() => tagsFor({ track: 'release', version: 'v0.4.5; rm -rf /' }), /vX\.Y\.Z/)
  assert.throws(() => tagsFor({ track: 'beta', version: 'v1.0.0' }), /unknown track/)
})

test('every registry gets every tag', () => {
  assert.equal(IMAGES.ghcr, 'ghcr.io/stayarrwhile/stayarrwhile')
  assert.equal(IMAGES.dockerhub, 'docker.io/stayarrwhile/stayarrwhile')
  assert.deepEqual(refsFor([IMAGES.ghcr, IMAGES.dockerhub], ['v0.4.5', 'latest']), [
    'ghcr.io/stayarrwhile/stayarrwhile:v0.4.5',
    'ghcr.io/stayarrwhile/stayarrwhile:latest',
    'docker.io/stayarrwhile/stayarrwhile:v0.4.5',
    'docker.io/stayarrwhile/stayarrwhile:latest',
  ])
})

test('the labels say where it comes from, under which licence', () => {
  const l = labelsFor({ version: 'v0.4.5', commit: 'a'.repeat(40), created: '2026-12-04T00:00:00Z' })
  assert.equal(l['org.opencontainers.image.source'], REPO_URL)
  assert.equal(l['org.opencontainers.image.documentation'], `${REPO_URL}#readme`)
  assert.equal(l['org.opencontainers.image.licenses'], 'GPL-3.0-or-later')
  assert.equal(l['org.opencontainers.image.version'], 'v0.4.5')
  assert.equal(l['org.opencontainers.image.revision'], 'a'.repeat(40))
  assert.ok(l['org.opencontainers.image.description'].length > 20)
})

test('one build: both platforms, labels on the images and the list, pushed by digest with no tag', () => {
  const args = buildArgs({
    platforms: ['linux/amd64', 'linux/arm64'],
    repo: 'ghcr.io/stayarrwhile/stayarrwhile',
    labels: { 'org.opencontainers.image.source': REPO_URL },
    version: 'v0.4.5',
    commit: 'c',
    packagesAsOf: 't',
    metadataFile: 'm.json',
  })
  const at = (flag) => args[args.indexOf(flag) + 1]
  assert.equal(at('--platform'), 'linux/amd64,linux/arm64')
  assert.equal(at('-f'), 'deploy/Dockerfile')
  assert.ok(args.includes(`org.opencontainers.image.source=${REPO_URL}`))
  assert.ok(args.includes(`index:org.opencontainers.image.source=${REPO_URL}`))
  assert.ok(args.includes('VERSION=v0.4.5') && args.includes('COMMIT=c') && args.includes('PACKAGES_AS_OF=t'))
  assert.ok(args.includes('--provenance=false') && args.includes('--sbom=false'))
  assert.equal(at('--output'), 'type=image,name=ghcr.io/stayarrwhile/stayarrwhile,push-by-digest=true,name-canonical=true,push=true')
  assert.ok(!args.includes('-t') && !args.includes('--push'), 'no tag until it has run and been signed')
  assert.equal(args.at(-1), '.')
  assert.deepEqual(tagArgs({ repo: 'docker.io/s/s', tags: ['v0.4.5', 'latest'], source: 'ghcr.io/s/s@sha256:x' }), [
    'buildx', 'imagetools', 'create', '-t', 'docker.io/s/s:v0.4.5', '-t', 'docker.io/s/s:latest', 'ghcr.io/s/s@sha256:x',
  ])
})

test("the manifest list's platforms, without BuildKit's attestation entries, and their sizes", () => {
  const index = {
    manifests: [
      { digest: 'sha256:a', platform: { os: 'linux', architecture: 'amd64' } },
      { digest: 'sha256:b', platform: { os: 'linux', architecture: 'arm64', variant: 'v8' } },
      { digest: 'sha256:c', platform: { os: 'unknown', architecture: 'unknown' } },
    ],
  }
  assert.deepEqual(platformsOf(index), [
    { platform: 'linux/amd64', digest: 'sha256:a' },
    { platform: 'linux/arm64/v8', digest: 'sha256:b' },
  ])
  assert.equal(manifestBytes({ config: { size: 10 }, layers: [{ size: 100 }, { size: 5 }] }), 115)
})

test("the tools read docker's logins only where docker keeps them in the file", () => {
  const dir = mkdtempSync(join(tmpdir(), 'stayarr-logins-'))
  try {
    assert.equal(loginsDir(dir), '', 'no config.json')
    writeFileSync(join(dir, 'config.json'), JSON.stringify({ auths: { 'ghcr.io': { auth: 'eA==' } } }))
    assert.equal(loginsDir(dir), dir)
    writeFileSync(join(dir, 'config.json'), JSON.stringify({ auths: {}, credsStore: 'desktop' }))
    assert.equal(loginsDir(dir), '', 'a credential helper the containers can’t run')
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
})

test('cosign: keyless in CI, a key offline; attestations are CycloneDX; verification matches the signer', () => {
  const ref = 'ghcr.io/stayarrwhile/stayarrwhile@sha256:x'
  assert.deepEqual(cosignArgs('sign', { sign: 'keyless', ref }), ['sign', '--yes', '--recursive', ref])
  const keyed = cosignArgs('sign', { sign: 'key=/w/cosign.key', ref })
  assert.ok(keyed.includes('--key') && keyed.includes('/w/offline.json'))
  const attest = cosignArgs('attest', { sign: 'keyless', ref, predicate: '/w/sbom.json' })
  assert.deepEqual(attest.slice(0, 6), ['attest', '--yes', '--type', 'cyclonedx', '--predicate', '/w/sbom.json'])
  const verify = cosignArgs('verify', { sign: 'keyless', ref })
  assert.ok(verify.includes(KEYLESS_IDENTITY) && verify.includes('https://token.actions.githubusercontent.com'))
  assert.ok(cosignArgs('verify', { sign: 'key=x', ref }).includes('--insecure-ignore-tlog=true'))
  assert.ok(cosignArgs('verify-attestation', { sign: 'key=x', ref, insecure: true }).includes('--allow-http-registry'))
})

test('the keyless identity: images.yml on main or a release tag, nowhere else', () => {
  const id = new RegExp(KEYLESS_IDENTITY)
  const at = (ref) => `https://github.com/StayArrwhile/StayArrwhile/.github/workflows/images.yml@${ref}`
  // Where a signature comes from: a tag push, a manual run and the Nightly (both on main).
  for (const ok of ['refs/tags/v0.4.5', 'refs/tags/v1.0.0', 'refs/tags/v0.7.0-rc.1', 'refs/tags/v10.20.30-beta.2', 'refs/heads/main']) {
    assert.match(at(ok), id, ok)
  }
  // Another branch's copy, a pull request, an odd tag, or a ref that only starts like ours.
  for (const bad of ['refs/heads/work/x', 'refs/heads/main-x', 'refs/heads/mainline', 'refs/pull/1/merge', 'refs/tags/v0.4', 'refs/tags/nightly', 'refs/tags/v0.4.5x', 'refs/tags/v0.4.5/x', 'refs/tags/v0.4.5-']) {
    assert.doesNotMatch(at(bad), id, bad)
  }
  assert.doesNotMatch('https://github.com/someone/fork/.github/workflows/images.yml@refs/tags/v0.4.5', id)
  assert.doesNotMatch('https://github.com/StayArrwhile/StayArrwhile/.github/workflows/ci.yml@refs/heads/main', id)
  // Every tag a release publishes under is one the identity takes.
  for (const v of ['v0.4.5', 'v0.7.0-rc.1', '1.2.3']) {
    const vtag = tagsFor({ track: 'release', version: v })[0]
    assert.match(at(`refs/tags/${vtag}`), id, vtag)
  }
  // The comment in images.yml shows people the same identity.
  const images = readFileSync(new URL('../../.github/workflows/images.yml', import.meta.url), 'utf8')
  assert.ok(images.includes(`--certificate-identity-regexp '${KEYLESS_IDENTITY}'`), 'images.yml prints KEYLESS_IDENTITY')
})

test("the dry run pushes only to its throwaway registry, and its signing never sees GitHub's token", () => {
  const reg = 'stayarr-dryrun-registry:5000'
  assert.deepEqual(throwawayOnly([`${reg}/ghcr/x`, `${reg}/dockerhub/x`], reg), [`${reg}/ghcr/x`, `${reg}/dockerhub/x`])
  assert.throws(() => throwawayOnly([`${reg}/ghcr/x`, IMAGES.ghcr], reg), /outside its throwaway registry/)
  assert.throws(() => throwawayOnly([`${reg}.evil/x`], reg), /outside/)
  // A key (the dry run) gets its password only; keyless gets GitHub's OIDC request only.
  assert.deepEqual(cosignEnvNames('key=/w/cosign.key'), ['COSIGN_PASSWORD'])
  assert.deepEqual(cosignEnvNames('keyless'), ['ACTIONS_ID_TOKEN_REQUEST_URL', 'ACTIONS_ID_TOKEN_REQUEST_TOKEN'])
})

test("every container that writes into the work folder runs as this user (on Linux the folder is this user's alone)", () => {
  assert.deepEqual(asThisUser({ getuid: () => 1001, getgid: () => 118 }), ['--user', '1001:118'])
  assert.deepEqual(asThisUser({}), [], 'Windows has no uid: Docker Desktop maps the folder itself')
  // The hosted dry run's first try: cosign's own user couldn't write the throwaway key.
  const src = readFileSync(new URL('./publish-images.mjs', import.meta.url), 'utf8')
  const mounts = src.split('\n').filter((l) => l.includes('${work}:/w'))
  assert.equal(mounts.length, 2, mounts.join('\n'))
  // tool() adds asThisUser() to its docker array; the key's generation passes it itself.
  assert.match(src, /const docker = \['run'[^\n]*\n[\s\S]{0,200}docker\.push\(\.\.\.asThisUser\(\)\)/)
  assert.match(mounts[1], /\.\.\.asThisUser\(\), '-v', `\$\{work\}:\/w`/)
})
