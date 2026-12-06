// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// What a registry's answer means (tools/ci/registry-read.mjs), with
// stand-ins for the registries' APIs: nothing here reaches the network.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { curlArgs, isNotFound, mayBeMissingRepository, partsOf, readDigest, repositoryState } from './registry-read.mjs'
import * as publish from './publish-images.mjs'

const D = `sha256:${'d'.repeat(64)}`
const ref = 'ghcr.io/stayarrwhile/stayarrwhile:v0.4.5'
const hub = 'docker.io/stayarrwhile/stayarrwhile:v0.4.5'
// As the registries answer a repository that doesn't exist yet (checked
// anonymously on 6 Dec 2026): Docker Hub 401 insufficient_scope, ghcr.io's
// token endpoint 403 DENIED, as buildx words them; and ghcr.io signed in.
const NO_REPO_HUB = 'ERROR: pull access denied, repository does not exist or may require authorization: server message: insufficient_scope: authorization failed'
const NO_REPO_GHCR = 'ERROR: failed to authorize: failed to fetch anonymous token: unexpected status from GET request to https://ghcr.io/token?scope=repository%3Astayarrwhile%2Fstayarrwhile%3Apull&service=ghcr.io: 403 Forbidden'
const DENIED_GHCR = 'ERROR: ghcr.io/stayarrwhile/stayarrwhile:v0.4.5: denied: requested access to the resource is denied'
const never = () => {
  throw new Error("the registry's API was asked, and shouldn't have been")
}

test('publish-images reads the registries through this module', () => {
  assert.equal(publish.readDigest, readDigest)
  assert.equal(publish.isNotFound, isNotFound)
})

test('a digest is read; an answer with no digest stops the run', () => {
  assert.equal(readDigest({ status: 0, stdout: JSON.stringify({ digest: D, manifests: [] }) }, ref, { state: never }), D)
  for (const stdout of ['', '{"mediaType":"application/vnd.oci.image.index.v1+json"}', 'not json']) {
    assert.throws(() => readDigest({ status: 0, stdout }, ref, { state: never }), /names no digest/, stdout)
  }
})

test("a tag that isn't in its repository: the registry's own words, and only those", () => {
  const dryRef = 'localhost:44507/dockerhub/stayarrwhile/stayarrwhile:v0.4.5-rehearsal'
  for (const [stderr, r] of [
    [`ERROR: ${ref}: not found`, ref],
    [`ERROR: ${ref}: not found\n`, ref],
    [`ERROR: ${hub}: not found`, hub],
    [`ERROR: ${dryRef}: not found`, dryRef],
    ['ERROR: unexpected status from HEAD request to https://ghcr.io/v2/stayarrwhile/stayarrwhile/manifests/v0.4.5: MANIFEST_UNKNOWN: manifest unknown', ref],
    ['ERROR: failed to resolve: NAME_UNKNOWN: repository name not known to registry', ref],
  ]) {
    assert.equal(isNotFound(stderr, r), true, stderr)
    assert.equal(readDigest({ status: 1, stderr }, r, { state: never }), '', stderr)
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
    assert.throws(() => readDigest({ status: 1, stderr }, ref, { state: never }), /couldn't read .*: run this again/, stderr)
  }
})

test('the first publish: a repository that isn\'t there yet counts as "not published" only when its API says so', () => {
  for (const [stderr, r] of [
    [NO_REPO_HUB, hub],
    [NO_REPO_GHCR, ref],
    [DENIED_GHCR, ref],
  ]) {
    assert.equal(mayBeMissingRepository(stderr), true, stderr)
    const said = []
    assert.equal(readDigest({ status: 1, stderr }, r, { state: () => 'absent', log: (l) => said.push(l) }), '', `${stderr}: absent`)
    assert.match(said.join('\n'), /its API says the repository isn't there yet: not published \(the first publish makes it\)/)
    // There (a private repository, a refused sign-in) or not known: it stops, nothing built.
    assert.throws(() => readDigest({ status: 1, stderr }, r, { state: () => 'present' }), /its API says the repository is there, so it is no first publish; nothing was changed/, `${stderr}: present`)
    assert.throws(() => readDigest({ status: 1, stderr }, r, { state: () => 'unknown' }), /its API couldn't say whether the repository is there; nothing was changed/, `${stderr}: unknown`)
  }
  // A registry that didn't answer, or limits reads, is never taken for an absent repository: its API isn't even asked.
  for (const stderr of ['ERROR: failed to do request: Head "https://ghcr.io/v2/...": dial tcp: i/o timeout', 'ERROR: toomanyrequests: rate limit', '']) {
    assert.equal(mayBeMissingRepository(stderr), false, stderr)
    assert.throws(() => readDigest({ status: 1, stderr }, ref, { state: never }), /couldn't read .*: run this again/, stderr)
  }
})

test("each registry's API: Docker Hub's repositories, GitHub's packages with the job's token", () => {
  const asked = []
  const answers = (map) => (url, token = '') => {
    asked.push({ url, token })
    return map[url] ?? 0
  }
  const HUB = 'https://hub.docker.com/v2/repositories/stayarrwhile/stayarrwhile/'
  const ORG = 'https://api.github.com/orgs/stayarrwhile'
  const PKG = 'https://api.github.com/orgs/stayarrwhile/packages/container/stayarrwhile'
  const env = { GH_TOKEN: 'job-token' }
  assert.equal(repositoryState(hub, { status: answers({ [HUB]: 404 }), env }), 'absent')
  assert.equal(asked.at(-1).token, '', "Docker Hub's API is asked as anyone")
  assert.equal(repositoryState(hub, { status: answers({ [HUB]: 200 }), env }), 'present')
  assert.equal(repositoryState(hub, { status: answers({ [HUB]: 500 }), env }), 'unknown')
  assert.equal(repositoryState(hub, { status: answers({}), env }), 'unknown', 'no answer')
  assert.equal(repositoryState(ref, { status: answers({ [ORG]: 200, [PKG]: 404 }), env }), 'absent')
  assert.deepEqual(asked.slice(-2).map((a) => a.token), ['job-token', 'job-token'])
  assert.equal(repositoryState(ref, { status: answers({ [ORG]: 200, [PKG]: 200 }), env }), 'present')
  assert.equal(repositoryState(ref, { status: answers({ [ORG]: 200, [PKG]: 403 }), env }), 'unknown', 'a token that may not read packages')
  assert.equal(repositoryState(ref, { status: answers({ [ORG]: 404, [PKG]: 404 }), env }), 'unknown', 'no such organisation: a 404 for its package proves nothing')
  assert.equal(repositoryState(ref, { status: never, env: {} }), 'unknown', 'no token: GitHub is not asked')
  assert.equal(repositoryState(ref, { status: answers({ 'https://ghe.example/api/v3/orgs/stayarrwhile': 200, 'https://ghe.example/api/v3/orgs/stayarrwhile/packages/container/stayarrwhile': 404 }), env: { ...env, GITHUB_API_URL: 'https://ghe.example/api/v3' } }), 'absent')
  // Other registries (the dry run's throwaway one) have no such API.
  assert.equal(repositoryState('localhost:44507/dockerhub/stayarrwhile/stayarrwhile:v1', { status: never, env }), 'unknown')
  // A package name with a slash is one path part.
  assert.match(
    (() => {
      repositoryState('ghcr.io/org/a/b:v1', { status: answers({}), env })
      return asked.at(-1).url
    })(),
    /\/orgs\/org$/,
  )
  assert.deepEqual(partsOf('ghcr.io/org/a/b:v1'), { registry: 'ghcr.io', owner: 'org', name: 'a/b' })
  assert.deepEqual(partsOf(`docker.io/stayarrwhile/stayarrwhile@${D}`), { registry: 'docker.io', owner: 'stayarrwhile', name: 'stayarrwhile' })
  assert.deepEqual(partsOf('localhost:5000/x/y'), { registry: 'localhost:5000', owner: 'x', name: 'y' })
  // The token goes to curl on stdin (its config), never on its command line.
  const args = curlArgs(PKG)
  assert.ok(args.includes('-K') && args[args.indexOf('-K') + 1] === '-')
  assert.ok(!args.some((a) => /Bearer|token/i.test(a)))
})
