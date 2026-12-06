// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// The pure parts; the whole run is proven by --dry-run against a throwaway registry.
import assert from 'node:assert/strict'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import {
  alreadySigned,
  asThisUser,
  buildArgs,
  cosignArgs,
  cosignEnvNames,
  followPlan,
  followTags,
  IMAGES,
  KEYLESS_IDENTITY,
  labelsFor,
  loginsDir,
  manifestBytes,
  newer,
  platformsOf,
  isNotFound,
  readDigest,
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

test("a release's tag publishes vX.Y.Z and X.Y.Z; X.Y and latest wait for the published release", () => {
  assert.deepEqual(tagsFor({ track: 'release', version: 'v0.4.5' }), ['v0.4.5', '0.4.5'])
  assert.deepEqual(tagsFor({ track: 'release', version: '1.2.3' }), ['v1.2.3', '1.2.3'])
  assert.deepEqual(tagsFor({ track: 'release', version: 'v0.7.0-rc.1' }), ['v0.7.0-rc.1', '0.7.0-rc.1'])
  assert.deepEqual(tagsFor({ track: 'nightly' }), ['nightly'])
  assert.throws(() => tagsFor({ track: 'release', version: 'v0.4' }), /vX\.Y\.Z/)
  assert.throws(() => tagsFor({ track: 'release', version: 'v0.4.5; rm -rf /' }), /vX\.Y\.Z/)
  assert.throws(() => tagsFor({ track: 'beta', version: 'v1.0.0' }), /unknown track/)
  // What follows a published release; a suffixed one never moves them.
  assert.deepEqual(followTags('v0.4.5'), ['0.4', 'latest'])
  assert.deepEqual(followTags('v0.7.0-rc.1'), [])
  assert.deepEqual(followTags('v0.4.5-rehearsal'), [])
  for (const v of ['v0.4.5', 'v0.7.0-rc.1']) for (const t of followTags(v)) assert.ok(!tagsFor({ track: 'release', version: v }).includes(t), `${v} pushes ${t} only once published`)
})

test('X.Y and latest move forward only, unless by hand', () => {
  assert.ok(newer('v0.4.6', 'v0.4.5') && newer('v0.5.0', 'v0.4.9') && newer('v1.0.0', 'v0.99.99') && newer('v0.10.0', 'v0.9.0'))
  assert.ok(!newer('v0.4.5', 'v0.4.5') && !newer('v0.4.4', 'v0.4.5'))
  assert.ok(newer('v0.7.0', 'v0.7.0-rc.1') && !newer('v0.7.0-rc.1', 'v0.7.0') && newer('v0.7.0-rc.2', 'v0.7.0-rc.1'))
  const plan = (v, current, o) => followPlan(v, current, o).map((p) => [p.tag, p.move])
  // The first release to publish them, and the next one.
  assert.deepEqual(plan('v0.4.5', { 0.4: '', latest: '' }), [['0.4', true], ['latest', true]])
  assert.deepEqual(plan('v0.4.6', { 0.4: 'v0.4.5', latest: 'v0.4.5' }), [['0.4', true], ['latest', true]])
  // The same release again (a re-run): they stay on it.
  assert.deepEqual(plan('v0.4.6', { 0.4: 'v0.4.6', latest: 'v0.4.6' }), [['0.4', true], ['latest', true]])
  // An older draft published late moves nothing; a new minor leaves the old X.Y alone.
  assert.deepEqual(plan('v0.4.4', { 0.4: 'v0.4.6', latest: 'v0.4.6' }), [['0.4', false], ['latest', false]])
  assert.deepEqual(plan('v0.4.7', { 0.4: 'v0.4.6', latest: 'v0.5.0' }), [['0.4', true], ['latest', false]])
  // By hand (--allow-older): back to the previous release, to undo a bad one.
  assert.deepEqual(plan('v0.4.5', { 0.4: 'v0.4.6', latest: 'v0.4.6' }, { allowOlder: true }), [['0.4', true], ['latest', true]])
  // A tag that names something unreadable is never moved on a guess.
  const unread = followPlan('v0.4.6', { 0.4: null, latest: 'v0.4.5' })
  assert.deepEqual(unread.map((p) => [p.tag, p.move, !!p.unread]), [['0.4', false, true], ['latest', true, false]])
  assert.equal(followPlan('v0.4.6', { 0.4: null, latest: null }, { allowOlder: true }).every((p) => p.move), true)
  // A tag that names something that isn't a release (pushed by hand once) is taken over.
  assert.deepEqual(plan('v0.4.6', { 0.4: 'dev', latest: 'v0.4.5' }), [['0.4', true], ['latest', true]])
  assert.deepEqual(plan('v0.7.0-rc.1', { 0.7: '', latest: 'v0.6.0' }), [])
})

test('images.yml: the tag publishes its own tags; X.Y and latest follow the published release only', () => {
  const images = readFileSync(new URL('../../.github/workflows/images.yml', import.meta.url), 'utf8').replaceAll('\r\n', '\n')
  assert.match(images, /^ {2}release:\n {4}types: \[published\]$/m)
  assert.ok(images.indexOf('\n  publish:\n') > 0 && images.indexOf('\n  follow:\n') > images.indexOf('\n  publish:\n'), 'publish, then follow')
  const follow = images.slice(images.indexOf('\n  follow:\n'))
  const publish = images.slice(images.indexOf('\n  publish:\n'), images.indexOf('\n  follow:\n'))
  // The tag's run never runs on the release event, and follow never on a tag push or the Nightly.
  assert.match(publish, /contains\(fromJSON\('\["push", "workflow_dispatch", "schedule"\]'\), github\.event_name\)/)
  assert.match(follow, /contains\(fromJSON\('\["release", "workflow_dispatch"\]'\), github\.event_name\)/)
  // By hand: from main, ticked, never a dry run. Publish doesn't run then, and
  // follow needs nothing from it: main's checkout and script move the tags, so
  // an older tag's copy (no --follow, no forward-only check) never runs.
  assert.match(follow, /github\.ref == 'refs\/heads\/main' && inputs\.latest && !inputs\.dry_run\) \}\}/)
  assert.doesNotMatch(follow.slice(0, follow.indexOf('steps:')), /needs:/)
  assert.match(publish, /github\.event_name != 'workflow_dispatch' \|\| github\.ref == 'refs\/heads\/main' && !inputs\.latest\) \}\}/)
  for (const job of [publish, follow]) {
    const checkout = job.slice(job.indexOf('actions/checkout@'), job.indexOf('\n\n', job.indexOf('actions/checkout@')))
    assert.doesNotMatch(checkout, /\bref:/, 'the checkout is the event\'s own commit: never a tag chosen by hand')
  }
  // A manual run of a release copies what its tag's run published: it never builds.
  assert.match(publish, /REPUBLISH: \$\{\{ github\.event_name == 'workflow_dispatch' && inputs\.tag && '--republish-only' \|\| '' \}\}/)
  assert.match(publish, /--skip-if-current \$REPUBLISH/)
  // It asks GitHub that the release is published (a draft can't be seen with contents: read), and moves nothing back unless by hand.
  assert.match(follow, /gh release view "\$VERSION" -R "\$GITHUB_REPOSITORY" --json isDraft --jq \.isDraft/)
  assert.match(follow, /if \[ "\$draft" != false \]; then[\s\S]*?exit 1/)
  assert.match(follow, /OLDER: \$\{\{ github\.event_name == 'workflow_dispatch' && '--allow-older' \|\| '' \}\}/)
  assert.match(follow, /publish-images\.mjs --follow --version "\$VERSION" --registries "\$REGISTRIES" \$OLDER/)
  // It writes tags only: no identity to sign with.
  assert.doesNotMatch(follow, /id-token: write/)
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

test("a registry's answer: '' only for a tag that isn't there; anything unread stops the run", () => {
  const D = `sha256:${'d'.repeat(64)}`
  const ref = 'ghcr.io/stayarrwhile/stayarrwhile:v0.4.5'
  assert.equal(readDigest({ status: 0, stdout: JSON.stringify({ digest: D, manifests: [] }) }, ref), D)
  // Each registry's "no such tag": buildx's line for the reference, and the registries' error codes.
  const dryRef = 'localhost:44507/dockerhub/stayarrwhile/stayarrwhile:v0.4.5-rehearsal'
  for (const [stderr, r] of [
    [`ERROR: ${ref}: not found`, ref],
    [`ERROR: ${ref}: not found\n`, ref],
    ['ERROR: docker.io/stayarrwhile/stayarrwhile:v0.4.5: not found', 'docker.io/stayarrwhile/stayarrwhile:v0.4.5'],
    [`ERROR: ${dryRef}: not found`, dryRef],
    ['ERROR: unexpected status from HEAD request to https://ghcr.io/v2/stayarrwhile/stayarrwhile/manifests/v0.4.5: MANIFEST_UNKNOWN: manifest unknown', ref],
    ['ERROR: failed to resolve: NAME_UNKNOWN: repository name not known to registry', ref],
  ]) {
    assert.equal(isNotFound(stderr, r), true, stderr)
    assert.equal(readDigest({ status: 1, stderr }, r), '', stderr)
  }
  // Anything else that merely says "not found", or names another reference,
  // is not the registry saying so: it stops the run like any error.
  for (const stderr of [
    'sh: docker: command not found',
    'sh: 1: docker: not found',
    'ERROR: failed to authorize: failed to fetch anonymous token: unexpected status from GET request to https://ghcr.io/token: 404 Not Found',
    'Error: not found',
    'ERROR: ghcr.io/stayarrwhile/stayarrwhile:v0.4.4: not found',
    'ERROR: ghcr.io/stayarrwhile/stayarrwhile:v0.4.5-rc.1: not found',
    'ERROR: something about manifest unknown, in lower case',
    'ERROR: MANIFEST_UNKNOWNISH',
  ]) {
    assert.equal(isNotFound(stderr, ref), false, stderr)
    assert.throws(() => readDigest({ status: 1, stderr }, ref), /couldn't read .*: run this again/, stderr)
  }
  // A registry that didn't answer, a refused sign-in or an answer with no
  // digest never reads as "not published": that would build the release
  // again and move vX.Y.Z after its zips named the old digest.
  for (const r of [
    { status: 1, stderr: 'ERROR: failed to do request: Head "https://ghcr.io/v2/...": dial tcp: i/o timeout' },
    { status: 1, stderr: 'ERROR: unexpected status from HEAD request: 401 Unauthorized' },
    { status: 1, stderr: 'ERROR: toomanyrequests: rate limit' },
    { status: 1, stderr: '' },
    { status: 0, stdout: '' },
    { status: 0, stdout: '{"mediaType":"application/vnd.oci.image.index.v1+json"}' },
  ]) {
    assert.throws(() => readDigest(r, ref), /couldn't read .*: run this again|names no digest/, JSON.stringify(r))
  }
})

test('a release already published is copied, never built again, and signed only where it does not check', () => {
  const src = readFileSync(new URL('./publish-images.mjs', import.meta.url), 'utf8')
  const publish = src.slice(src.indexOf('export function publish('), src.indexOf('export function alreadySigned('))
  // Every read of a tag goes through readDigest: no swallowed errors.
  assert.doesNotMatch(src, /\.digest \?\? ''\s*\n\s*\} catch \{\s*\n\s*return ''/)
  assert.match(publish, /const digestOf = \(ref\) => digestAt\(viaHost\(ref\)\)/)
  // A manual run's --republish-only never builds.
  const refuse = publish.indexOf('} else if (opts.republishOnly) {')
  assert.ok(refuse > 0 && refuse < publish.indexOf('buildArgs('), 'it refuses before the build')
  assert.match(publish.slice(refuse, publish.indexOf('buildArgs(')), /throw new Error\(/)
  // Signing is skipped where the signature and the SBOMs already verify.
  assert.match(publish, /const signedBefore = alreadySigned\(\(\) => verify\(repo\)\)\s*if \(signedBefore\) \{[\s\S]*?\} else \{\s*tool\(COSIGN_IMAGE, cosignArgs\('sign'/)
  assert.equal(alreadySigned(() => {}), true)
  assert.equal(
    alreadySigned(() => {
      throw new Error('no signatures found')
    }),
    false,
  )
})
