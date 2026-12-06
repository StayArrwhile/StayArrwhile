// What a registry's answer to a read means, for tools/ci/publish-images.mjs:
// a digest, "there is no such tag" (the release isn't published there yet),
// or an answer it can't take as either, which stops the run.
//
// A release is published once and never changes (its zips name its
// digest), so a read that failed must never pass for "not published": a
// re-run would build the release again and move vX.Y.Z to a new digest.
// Three answers mean "not there":
//
//   - the tag isn't in the repository: the registry's MANIFEST_UNKNOWN or
//     NAME_UNKNOWN, or buildx's line for it, "ERROR: <reference>: not found";
//   - the repository itself isn't there yet (the first publish ever): Docker
//     Hub answers that with 401 insufficient_scope ("pull access denied,
//     repository does not exist or may require authorization"), and ghcr.io
//     with 403 denied. A private repository, or a sign-in that was refused,
//     can answer the same, so it counts only when the registry's own API
//     says so too (repositoryState): GitHub's
//     /orgs/<owner>/packages/container/<name> answers 404 for an
//     organisation that exists, asked with the job's token, which sees the
//     organisation's private packages: that is "no such package". Docker
//     Hub's https://hub.docker.com/v2/repositories/<namespace>/<name>/,
//     asked as anyone, answers 404 for a private repository as well, so its
//     404 means "not there, or private". That is enough here: the job is
//     signed in to Docker Hub, so a repository of its own that is there
//     would have answered the read, not refused it; and nothing is built
//     unless ghcr.io has no such package either (a release published
//     anywhere is copied, never built again: publish-images.mjs);
//   - nothing else. Anything the API can't say stops the run.
import { spawnSync } from 'node:child_process'

/**
 * Whether imagetools inspect's stderr is the registry saying a reference
 * isn't there: its error code (MANIFEST_UNKNOWN, NAME_UNKNOWN), or the line
 * buildx words it in, "ERROR: <the reference>: not found" (Docker Hub,
 * ghcr.io and registry:2 alike). Nothing else that merely says "not found"
 * counts: a shell's "docker: not found", a token endpoint's "404 Not Found".
 */
export function isNotFound(stderr, ref) {
  // The reference as buildx prints it: the same name and tag, its registry
  // and path written out (docker.io/... for Docker Hub).
  const name = ref.split('/').at(-1).replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  const line = new RegExp(`^(ERROR: )?(\\S*/)?${name}: not found$`)
  return stderr
    .split(/\r?\n/)
    .map((l) => l.trim())
    .some((l) => /(^|[\s:])(MANIFEST_UNKNOWN|NAME_UNKNOWN)(:|\s|$)/.test(l) || line.test(l))
}

/**
 * Whether a refused read may be a repository that doesn't exist yet: Docker
 * Hub's "pull access denied, repository does not exist" (401
 * insufficient_scope), ghcr.io's 403 or "denied". Only a hint: the
 * registry's API decides (repositoryState).
 */
export function mayBeMissingRepository(stderr) {
  return /repository does not exist|insufficient_scope|\bdenied\b|\bDENIED\b|\b403 Forbidden\b|\b401 Unauthorized\b/.test(stderr)
}

/** A reference's registry, owner and repository name: { registry, owner, name } ('' parts when it has none). */
export function partsOf(ref) {
  const at = ref.indexOf('@')
  const noDigest = at >= 0 ? ref.slice(0, at) : ref
  const slash = noDigest.lastIndexOf('/')
  const colon = noDigest.lastIndexOf(':')
  const repo = colon > slash ? noDigest.slice(0, colon) : noDigest
  const [registry, owner, ...rest] = repo.split('/')
  return { registry, owner: owner ?? '', name: rest.join('/') }
}

/** curl's arguments for an HTTP status alone; a token goes in its config on stdin, never on the command line. */
export function curlArgs(url) {
  return ['-s', '-o', process.platform === 'win32' ? 'NUL' : '/dev/null', '-w', '%{http_code}', '--max-time', '30', '-K', '-', url]
}

/** An HTTP GET's status code (0 when there was no answer), with a bearer token if given. */
export function httpStatus(url, token = '') {
  const config = token ? `header = "Authorization: Bearer ${token}"\nheader = "Accept: application/vnd.github+json"\n` : ''
  const r = spawnSync('curl', curlArgs(url), { input: config, encoding: 'utf8' })
  return Number.parseInt(r.stdout ?? '', 10) || 0
}

/**
 * Whether a reference's repository exists, as its registry's own API says:
 * 'absent', 'present', or 'unknown' (no answer, a registry with no such
 * API, no token for GitHub's). Docker Hub's 'absent' is "not there, or
 * private" (its API answers anyone 404 for both; see the top of this
 * file). status(url, token) gives an HTTP status.
 */
export function repositoryState(ref, { status = httpStatus, env = process.env } = {}) {
  const { registry, owner, name } = partsOf(ref)
  if (!owner || !name) return 'unknown'
  const say = (code) => (code === 404 ? 'absent' : code === 200 ? 'present' : 'unknown')
  if (registry === 'docker.io') return say(status(`https://hub.docker.com/v2/repositories/${owner}/${name}/`))
  if (registry === 'ghcr.io') {
    const token = env.GH_TOKEN || env.GITHUB_TOKEN || ''
    if (!token) return 'unknown'
    const api = env.GITHUB_API_URL || 'https://api.github.com'
    // A 404 for the package means "no such package" only for an organisation that is there.
    if (status(`${api}/orgs/${owner}`, token) !== 200) return 'unknown'
    return say(status(`${api}/orgs/${owner}/packages/container/${encodeURIComponent(name)}`, token))
  }
  return 'unknown'
}

/**
 * The manifest list digest a reference names, from imagetools inspect's
 * result ({ status, stdout, stderr }): '' when the tag isn't there, or when
 * the registry refused the read and its API confirms the repository itself
 * isn't there yet (said through log). Anything else it can't read (a
 * registry that didn't answer, a refused sign-in, an answer with no
 * digest) throws: read as "not published", a re-run would build the
 * release again and move its tag to a new digest after its zips named the
 * old one.
 */
export function readDigest({ status, stdout = '', stderr = '' }, ref, { state = repositoryState, log = () => {} } = {}) {
  if (status !== 0) {
    if (isNotFound(stderr, ref)) return ''
    const why = stderr.trim().split('\n').at(-1) || `exit ${status}`
    if (mayBeMissingRepository(stderr)) {
      const s = state(ref)
      if (s === 'absent') {
        log(`${ref}: the registry refused the read, and its API says the repository isn't there yet: not published (the first publish makes it)`)
        return ''
      }
      throw new Error(
        `couldn't read ${ref} from its registry (${why}), and ${s === 'present' ? 'its API says the repository is there, so it is no first publish' : "its API couldn't say whether the repository is there"}; nothing was changed: check the registry and the sign-in, then run this again`,
      )
    }
    throw new Error(`couldn't read ${ref} from its registry (${why}); nothing was changed: run this again`)
  }
  let digest
  try {
    digest = JSON.parse(stdout).digest
  } catch {
    digest = undefined
  }
  if (!/^sha256:[0-9a-f]{64}$/.test(digest ?? '')) throw new Error(`${ref}: the registry's answer names no digest`)
  return digest
}
