#!/usr/bin/env node
// Publishes the StayArrwhile image to ghcr.io and Docker Hub: both
// architectures (linux/amd64, linux/arm64) under one manifest list, each
// run once (its version, then ffprobe, ffmpeg and alass: check-tools),
// signed keyless with cosign (Sigstore, the publishing workflow's identity:
// the owner's choice, 4 Dec 2026; the release zips keep their offline key),
// each architecture's SBOM (CycloneDX, by Trivy) attached as a signed
// attestation, and the OCI labels that say where it comes from.
//
//   node tools/ci/publish-images.mjs --track release --version v0.4.5 [options]
//   node tools/ci/publish-images.mjs --track nightly [options]
//   node tools/ci/publish-images.mjs --follow --version v0.4.5 [--allow-older] [--registries …]
//   node tools/ci/publish-images.mjs --dry-run [--track …] [--port 5000] [--keep] [--report <file>]
//
// Keyless signing needs GitHub's OIDC token, so it runs in the workflow
// (.github/workflows/images.yml, id-token: write) and nowhere else.
//
// Options:
//   --registries ghcr,dockerhub  where to push (default: both)
//   --platforms <list>           default linux/amd64,linux/arm64
//   --commit <sha>               default HEAD
//   --skip-if-current            nightly: stop if ghcr.io's nightly already
//                                is this commit
//   --republish-only             a release already published: copy it to a
//                                registry that lacks it, and stop rather than
//                                build when no registry has it (a manual run:
//                                its zips name the digest its tag's run made)
//
// A release's image never changes once published: run again, it copies the
// published one to any registry that lacks it, and signs only where its
// signature and SBOMs don't already check. Whether a registry has the tag
// is the registry's answer: one that can't be read stops the run, never
// reads as "not there" (that would build again and move the tag).
//
// The tags (tagsFor): a release vX.Y.Z is published as vX.Y.Z and X.Y.Z
// when its tag is pushed; the Nightly is nightly. X.Y and latest (followTags)
// move only once the release is published on GitHub (--follow, run by
// images.yml on the published release): until then a draft that is never
// published leaves them where they were. --follow builds and signs nothing:
// it checks the signature on the digest vX.Y.Z already names, then points
// X.Y and latest at that digest (the signature is the digest's, so it holds
// for them too). It only moves them forward, unless --allow-older (a manual
// run, to undo a bad release). A release with a suffix, vX.Y.Z-rc.1, never
// moves them. Until v0.7 the releases are Alpha and the only track, so
// latest follows them; from v0.7 it follows Stable.
//
// --dry-run proves the rest on this machine without touching a real
// registry: it starts a throwaway registry (registry:2), pushes to two repos
// there standing in for ghcr.io and Docker Hub, runs each architecture,
// attaches the SBOMs, signs and verifies (with a throwaway key: keyless
// can't sign here), moves X.Y and latest as a published release would,
// reports the tags, the manifest list and each architecture's size, then
// removes the registry, its images and the builder.
// --keep leaves the registry running on 127.0.0.1:<port> with the image in
// it, for a caller to install from and then remove (keptRegistry), and
// --report writes what was published as JSON.
//
// The workflow (.github/workflows/images.yml) signs in to the registries
// before calling this; it never sees a password.
import { execFileSync, spawnSync } from 'node:child_process'
import { appendFileSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { homedir, tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const ROOT = join(here, '..', '..')

export const REPO_URL = 'https://github.com/StayArrwhile/StayArrwhile'
export const IMAGES = { ghcr: 'ghcr.io/stayarrwhile/stayarrwhile', dockerhub: 'docker.io/stayarrwhile/stayarrwhile' }
export const PLATFORMS = ['linux/amd64', 'linux/arm64']
// The tools, each pinned by digest as in deploy/ci.Dockerfile and
// deploy/tool-images.Dockerfile, which Dependabot keeps current
// (tools/ci/image-pins.mjs checks they agree; --fix follows a bump).
export const COSIGN_IMAGE = 'ghcr.io/sigstore/cosign/cosign:v3.1.6@sha256:7d08ec40d6f6fd9ced81a498c367ee6d4dd90d73218f58a791f78661bdbef769'
export const TRIVY_IMAGE = 'aquasec/trivy:0.77.0@sha256:6c905f47039ccead7e05e9c452b9a880e02d5a410d7eb6b70fa71fd9f7f54a36'
export const BUILDKIT_IMAGE = 'moby/buildkit:v0.35.1@sha256:baf6138eb8c37644800c7c913fba051e840ebb9ba13eaf92d92ef9a1712d0b4c'
export const BINFMT_IMAGE = 'tonistiigi/binfmt:qemu-v10.2.3@sha256:400a4873b838d1b89194d982c45e5fb3cda4593fbfd7e08a02e76b03b21166f0'
export const REGISTRY_IMAGE = 'registry:2@sha256:a3d8aaa63ed8681a604f1dea0aa03f100d5895b6a58ace528858a7b332415373'
export const ALPINE_IMAGE = 'alpine:3.22@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f'
// A release's tag, as tagsFor reads a version: vX.Y.Z, with an optional
// pre-release suffix (v0.7.0-rc.1).
const RELEASE_TAG = 'v[0-9]+\\.[0-9]+\\.[0-9]+(-[0-9A-Za-z][0-9A-Za-z.-]*)?'
// The workflow that signs keyless, as Sigstore's certificate names it: this
// repo's images.yml on main (a manual run, the Nightly) or on a release's
// tag, and nowhere else, so a copy run from another branch can't sign as us.
export const KEYLESS_IDENTITY = `^https://github\\.com/StayArrwhile/StayArrwhile/\\.github/workflows/images\\.yml@refs/(heads/main|tags/${RELEASE_TAG})$`
export const KEYLESS_ISSUER = 'https://token.actions.githubusercontent.com'
// A signing config with no services: a key signs alone, offline (tools/security/signing.ps1).
const OFFLINE_SIGNING = '{"mediaType":"application/vnd.dev.sigstore.signingconfig.v0.2+json","caUrls":[],"oidcUrls":[],"rekorTlogUrls":[],"tsaUrls":[],"rekorTlogConfig":{"selector":"ANY"},"tsaConfig":{"selector":"ANY"}}'
const BUILDER = 'stayarr-publish'

/**
 * The platforms to publish: every one of PLATFORMS. With a single platform
 * BuildKit makes one manifest, not a list: the list's annotations are refused
 * ("index annotations not supported for single platform export"), and the
 * tags, the signatures and the installers all name a list's digest.
 */
export function checkPlatforms(platforms) {
  for (const p of platforms) if (!PLATFORMS.includes(p)) throw new Error(`unknown platform ${p}: ${PLATFORMS.join(', ')}`)
  const missing = PLATFORMS.filter((p) => !platforms.includes(p))
  if (missing.length) throw new Error(`the image is published for every platform (${PLATFORMS.join(', ')}); this would leave out ${missing.join(', ')}`)
  return platforms
}

/** A release's version, read: { major, minor, patch, pre } (numbers, and the suffix or ''). */
export function parseVersion(version) {
  const m = /^v?(\d+)\.(\d+)\.(\d+)(-[0-9A-Za-z][0-9A-Za-z.-]*)?$/.exec(version ?? '') // RELEASE_TAG's shape
  if (!m) throw new Error(`a release needs a version vX.Y.Z (got "${version ?? ''}")`)
  return { major: Number(m[1]), minor: Number(m[2]), patch: Number(m[3]), pre: m[4] ?? '' }
}

/** The tags a track publishes: a release's own two (from its version), or nightly. */
export function tagsFor({ track, version }) {
  if (track === 'nightly') return ['nightly']
  if (track !== 'release') throw new Error(`unknown track "${track}": release or nightly`)
  const { major, minor, patch, pre } = parseVersion(version)
  const full = `${major}.${minor}.${patch}${pre}`
  return [`v${full}`, full]
}

/** The tags that follow a published release: X.Y and latest; none for one with a suffix. */
export function followTags(version) {
  const { major, minor, pre } = parseVersion(version)
  return pre ? [] : [`${major}.${minor}`, 'latest']
}

/** Whether release a is newer than b (a suffixed one comes before its plain release). */
export function newer(a, b) {
  const x = parseVersion(a)
  const y = parseVersion(b)
  for (const k of ['major', 'minor', 'patch']) if (x[k] !== y[k]) return x[k] > y[k]
  if (x.pre === y.pre) return false
  if (!x.pre || !y.pre) return !x.pre
  return x.pre > y.pre
}

/**
 * Which follow tags move to a published release: [{ tag, from, move, why, unread }].
 * current maps each tag to the release it names now ('' when the tag doesn't
 * exist, null when what it names couldn't be read). Forward only, unless
 * allowOlder; a tag whose release couldn't be read moves only then.
 */
export function followPlan(version, current, { allowOlder = false } = {}) {
  return followTags(version).map((tag) => {
    const from = current[tag]
    if (from === '' || from === undefined) return { tag, from: '', move: true, why: 'new' }
    if (from === null) return { tag, from: '', move: allowOlder, why: "couldn't read which release it names", unread: true }
    let older = false
    try {
      older = newer(from, version)
    } catch {
      return { tag, from, move: true, why: `it names ${from}, not a release` }
    }
    if (older && !allowOlder) return { tag, from, move: false, why: `it already names ${from}, a newer release` }
    return { tag, from, move: true, why: older ? `back from ${from} (by hand)` : `from ${from}` }
  })
}

/** Every reference to push: each registry's repo with each tag. */
export function refsFor(repos, tags) {
  return repos.flatMap((repo) => tags.map((t) => `${repo}:${t}`))
}

/** The OCI labels (and the manifest list's annotations: GHCR reads those for a multi-arch image). */
export function labelsFor({ version, commit, created }) {
  return {
    'org.opencontainers.image.title': 'StayArrwhile',
    'org.opencontainers.image.description':
      'Self-hosted manager for films, series and music: replaces Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr',
    'org.opencontainers.image.source': REPO_URL,
    'org.opencontainers.image.url': REPO_URL,
    'org.opencontainers.image.documentation': `${REPO_URL}#readme`,
    'org.opencontainers.image.licenses': 'GPL-3.0-or-later',
    'org.opencontainers.image.version': version,
    'org.opencontainers.image.revision': commit,
    'org.opencontainers.image.created': created,
  }
}

/**
 * docker buildx build's arguments: every platform, pushed to the first repo
 * by digest alone, with no tag, so nothing is tagged before it has run and
 * been signed; no BuildKit attestations (ours are cosign's).
 */
export function buildArgs({ platforms, repo, labels, version, commit, packagesAsOf, metadataFile }) {
  const args = ['buildx', 'build', '--builder', BUILDER, '-f', 'deploy/Dockerfile', '--platform', platforms.join(',')]
  args.push('--build-arg', `VERSION=${version}`, '--build-arg', `COMMIT=${commit}`, '--build-arg', `PACKAGES_AS_OF=${packagesAsOf}`)
  for (const [k, v] of Object.entries(labels)) args.push('--label', `${k}=${v}`, '--annotation', `index:${k}=${v}`)
  args.push('--provenance=false', '--sbom=false', '--metadata-file', metadataFile)
  args.push('--output', `type=image,name=${repo},push-by-digest=true,name-canonical=true,push=true`)
  args.push('.')
  return args
}

/** imagetools create's arguments: a carbon copy of one manifest list, under every tag, in a repo. */
export function tagArgs({ repo, tags, source }) {
  return ['buildx', 'imagetools', 'create', ...tags.flatMap((t) => ['-t', `${repo}:${t}`]), source]
}

/** The platform manifests of a manifest list: [{ platform, digest, bytes }] (bytes: compressed layers and config). */
export function platformsOf(index) {
  return (index.manifests ?? [])
    .filter((m) => m.platform && m.platform.os !== 'unknown')
    .map((m) => ({ platform: `${m.platform.os}/${m.platform.architecture}${m.platform.variant ? `/${m.platform.variant}` : ''}`, digest: m.digest }))
}

export function manifestBytes(manifest) {
  return (manifest.layers ?? []).reduce((n, l) => n + (l.size ?? 0), manifest.config?.size ?? 0)
}

/** cosign's arguments to sign, attest and verify: keyless (publishing), or the dry run's throwaway key. */
export function cosignArgs(action, { sign, ref, predicate, insecure }) {
  const keyed = sign.startsWith('key=')
  const http = insecure ? ['--allow-http-registry', '--allow-insecure-registry'] : []
  if (action === 'sign') {
    return keyed
      ? ['sign', '--yes', '--recursive', '--key', '/w/cosign.key', '--signing-config', '/w/offline.json', ...http, ref]
      : ['sign', '--yes', '--recursive', ...http, ref]
  }
  if (action === 'attest') {
    return keyed
      ? ['attest', '--yes', '--type', 'cyclonedx', '--predicate', predicate, '--key', '/w/cosign.key', '--signing-config', '/w/offline.json', ...http, ref]
      : ['attest', '--yes', '--type', 'cyclonedx', '--predicate', predicate, ...http, ref]
  }
  const who = keyed
    ? ['--key', '/w/cosign.pub', '--insecure-ignore-tlog=true']
    : ['--certificate-identity-regexp', KEYLESS_IDENTITY, '--certificate-oidc-issuer', KEYLESS_ISSUER]
  if (action === 'verify') return ['verify', ...who, ...http, ref]
  if (action === 'verify-attestation') return ['verify-attestation', '--type', 'cyclonedx', ...who, ...http, ref]
  throw new Error(`unknown cosign action ${action}`)
}

/** What cosign may see of this process's environment: keyless, GitHub's OIDC request; a key, its password. */
export function cosignEnvNames(sign) {
  return sign.startsWith('key=') ? ['COSIGN_PASSWORD'] : ['ACTIONS_ID_TOKEN_REQUEST_URL', 'ACTIONS_ID_TOKEN_REQUEST_TOKEN']
}

/** The dry run pushes to its throwaway registry and nowhere else: every repo is on it. */
export function throwawayOnly(repos, registry) {
  const elsewhere = repos.filter((r) => !r.startsWith(`${registry}/`))
  if (elsewhere.length) throw new Error(`the dry run would push outside its throwaway registry (${registry}): ${elsewhere.join(', ')}`)
  return repos
}

// --- running -----------------------------------------------------------------

function run(cmd, args, { input, quiet = false, env } = {}) {
  const r = spawnSync(cmd, args, { cwd: ROOT, input, encoding: 'utf8', stdio: [input ? 'pipe' : 'ignore', quiet ? 'pipe' : 'inherit', quiet ? 'pipe' : 'inherit'], env: env ?? process.env })
  if (r.status !== 0) {
    const tail = quiet ? `\n${(r.stderr || r.stdout || '').trim().split('\n').slice(-15).join('\n')}` : ''
    throw new Error(`${cmd} ${args.slice(0, 3).join(' ')} … failed (exit ${r.status})${tail}`)
  }
  return (r.stdout ?? '').trim()
}

function tryRun(cmd, args) {
  try {
    return execFileSync(cmd, args, { cwd: ROOT, encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).trim()
  } catch {
    return ''
  }
}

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
 * The manifest list digest a reference names, from imagetools inspect's
 * result ({ status, stdout, stderr }): '' only when the registry says there
 * is no such tag. Anything else it can't read (a registry that didn't
 * answer, a refused sign-in, an answer with no digest) throws: read as "not
 * published", a re-run would build the release again and move its tag to a
 * new digest after its zips named the old one.
 */
export function readDigest({ status, stdout = '', stderr = '' }, ref) {
  if (status !== 0) {
    if (isNotFound(stderr, ref)) return ''
    const why = stderr.trim().split('\n').at(-1) || `exit ${status}`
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

/** The digest a reference names in its registry, '' when there is no such tag (readDigest). */
function digestAt(ref) {
  const r = spawnSync('docker', ['buildx', 'imagetools', 'inspect', '--format', '{{json .Manifest}}', ref], { cwd: ROOT, encoding: 'utf8' })
  return readDigest({ status: r.status ?? 1, stdout: r.stdout ?? '', stderr: r.stderr ?? `${r.error ?? ''}` }, ref)
}

/** On Linux, a container runs as this user, so it can use the files this user made (and nobody else can). */
export function asThisUser(proc = process) {
  return typeof proc.getuid === 'function' ? ['--user', `${proc.getuid()}:${proc.getgid()}`] : []
}

/**
 * A tool's container: /w for files and its home, on the dry run's network
 * when there is one, and on Linux this user's id, so it can read the
 * registry logins (~/.docker/config.json is the user's alone).
 */
function tool(image, args, { work, dockerConfig, env = {}, network }) {
  const docker = ['run', '--rm', ...(network ? ['--network', network] : []), '-v', `${work}:/w`, '-e', 'HOME=/w']
  docker.push(...asThisUser())
  if (dockerConfig) docker.push('-v', `${dockerConfig}:/dockercfg:ro`, '-e', 'DOCKER_CONFIG=/dockercfg')
  for (const k of Object.keys(env)) docker.push('-e', k)
  docker.push('--entrypoint', image === COSIGN_IMAGE ? 'cosign' : 'trivy', image, ...args)
  return run('docker', docker, { quiet: true, env: { ...process.env, ...env } })
}

function say(line) {
  console.log(`publish-images: ${line}`)
}

/**
 * The folder of docker's config.json when it holds the logins itself (as
 * docker login writes them on GitHub's runners), for the tools to read; ''
 * when there is none, or when a credential helper keeps them (Docker
 * Desktop), which the tools' containers can't run.
 */
export function loginsDir(dir = process.env.DOCKER_CONFIG ?? join(homedir(), '.docker')) {
  try {
    const config = JSON.parse(readFileSync(join(dir, 'config.json'), 'utf8'))
    return config.credsStore || config.credHelpers ? '' : dir
  } catch {
    return ''
  }
}

/**
 * Publishes; returns the report: { refs, digest, platforms: [{ platform, digest, bytes }] }.
 * The dry run adds its network (the builder and the tools join it), the
 * builder's config (its registry over plain http) and hostAlias, the name
 * this machine's docker reaches that registry by.
 */
export function publish(opts) {
  const { track, version, commit, platforms, repos, sign, insecure = false, work, network, buildkitdConfig, hostAlias } = opts
  const viaHost = (ref) => (hostAlias ? ref.replace(hostAlias.from, hostAlias.to) : ref)
  const tags = tagsFor({ track, version })
  const refs = refsFor(repos, tags)
  const created = new Date().toISOString()
  const labels = labelsFor({ version, commit, created })
  const metadataFile = join(work, 'metadata.json')
  // GitHub's OIDC request (keyless), or the dry run's empty key password,
  // reach cosign through the environment: each only for its own way of signing.
  const env = {}
  for (const k of cosignEnvNames(sign)) {
    if (process.env[k] !== undefined) env[k] = process.env[k]
  }
  const dockerConfig = opts.dockerConfig ?? loginsDir()
  writeFileSync(join(work, 'offline.json'), OFFLINE_SIGNING)

  say(`${track} ${version} (${commit.slice(0, 12)}): ${platforms.join(', ')} → ${refs.join(', ')}`)
  if (process.platform === 'linux' && process.arch !== 'arm64' && platforms.includes('linux/arm64')) {
    say('arm64 runs under QEMU here (binfmt)')
    run('docker', ['run', '--privileged', '--rm', BINFMT_IMAGE, '--install', 'arm64'], { quiet: true })
  }
  tryRun('docker', ['buildx', 'rm', BUILDER])
  const create = ['buildx', 'create', '--name', BUILDER, '--driver', 'docker-container', '--driver-opt', `image=${BUILDKIT_IMAGE}`]
  if (network) create.push('--driver-opt', `network=${network}`)
  if (buildkitdConfig) create.push('--buildkitd-config', buildkitdConfig)
  run('docker', [...create, '--bootstrap'], { quiet: true })
  const t = { work, dockerConfig, env, network }
  // '' only when the registry says the tag isn't there; a registry that
  // can't be read stops the run (readDigest).
  const digestOf = (ref) => digestAt(viaHost(ref))
  try {
    // A release's image never changes once published (its installers name
    // its digest): run again, it copies the published one to any registry
    // that lacks it instead of building a new one.
    const at = track === 'release' ? repos.map((r) => digestOf(`${r}:${tags[0]}`)) : repos.map(() => '')
    const published = [...new Set(at.filter(Boolean))]
    if (published.length > 1) throw new Error(`the registries hold different images for ${tags[0]}: ${published.join(', ')}`)
    const source = published.length ? repos[at.indexOf(published[0])] : repos[0]
    let digest = published[0]
    if (digest) {
      say(`${tags[0]} is already published (${digest}, in ${source}): not built again`)
    } else if (opts.republishOnly) {
      throw new Error(
        `${tags[0]} isn't published in ${repos.join(' or ')}, and this run only copies a published release: it never builds one (its zips name the digest its tag's own run published). Re-run the failed jobs of the Images run on the tag`,
      )
    } else {
      const t0 = Date.now()
      run('docker', buildArgs({ platforms, repo: repos[0], labels, version, commit, packagesAsOf: created, metadataFile }))
      digest = JSON.parse(readFileSync(metadataFile, 'utf8'))['containerimage.digest']
      if (!/^sha256:[0-9a-f]{64}$/.test(digest ?? '')) throw new Error(`the build reported no manifest list digest (${digest})`)
      say(`built and pushed by digest, untagged, in ${Math.round((Date.now() - t0) / 1000)} s: ${repos[0]}@${digest}`)
    }

    const index = JSON.parse(run('docker', ['buildx', 'imagetools', 'inspect', '--raw', viaHost(`${source}@${digest}`)], { quiet: true }))
    const plats = platformsOf(index)
    const missing = platforms.filter((p) => !plats.some((x) => x.platform === p))
    if (missing.length) throw new Error(`the manifest list lacks ${missing.join(', ')}`)
    for (const p of plats) {
      const manifest = JSON.parse(run('docker', ['buildx', 'imagetools', 'inspect', '--raw', viaHost(`${source}@${p.digest}`)], { quiet: true }))
      p.bytes = manifestBytes(manifest)
      // The SBOM of the architecture's own image (it is the same in every registry).
      p.sbom = `sbom-${p.platform.replaceAll('/', '-')}.cdx.json`
      tool(
        TRIVY_IMAGE,
        ['image', '--quiet', '--skip-version-check', '--cache-dir', '/w/.trivy', '--format', 'cyclonedx', '--output', `/w/${p.sbom}`, ...(insecure ? ['--insecure'] : []), `${source}@${p.digest}`],
        t,
      )
      say(`${p.platform}: ${p.digest}, ${(p.bytes / 1e6).toFixed(1)} MB compressed, SBOM ${p.sbom}`)
    }
    // Each architecture's image runs: its version, then ffprobe, ffmpeg and
    // alass on generated media (check-tools), arm64 under QEMU on an amd64
    // host. Before anything is signed: a broken image never gets a signature.
    for (const p of plats) {
      const ref = viaHost(`${source}@${p.digest}`)
      p.version = run('docker', ['run', '--rm', '--pull', 'always', '--platform', p.platform, ref, 'version'], { quiet: true })
      run('docker', ['run', '--rm', '--platform', p.platform, ref, 'check-tools'], { quiet: true })
      tryRun('docker', ['image', 'rm', ref])
      say(`${p.platform}: runs (${p.version.split('\n')[0]}), and ffprobe, ffmpeg and alass work (check-tools)`)
    }

    // The first repo is signed before its tags exist; the others get the
    // same manifest list (a carbon copy, the same digest) and are signed
    // straight after. A repo whose signature and SBOMs already check (a
    // re-run) isn't signed again: each signing adds another signature.
    const tagged = (repo) => tags.every((tag) => digestOf(`${repo}:${tag}`) === digest)
    const verify = (repo) => {
      tool(COSIGN_IMAGE, cosignArgs('verify', { sign, ref: `${repo}@${digest}`, insecure }), t)
      for (const p of plats) {
        tool(COSIGN_IMAGE, cosignArgs('verify', { sign, ref: `${repo}@${p.digest}`, insecure }), t)
        tool(COSIGN_IMAGE, cosignArgs('verify-attestation', { sign, ref: `${repo}@${p.digest}`, insecure }), t)
      }
    }
    for (const repo of [source, ...repos.filter((r) => r !== source)]) {
      if (repo !== source && !tagged(repo)) run('docker', tagArgs({ repo: viaHost(repo), tags, source: viaHost(`${source}@${digest}`) }), { quiet: true })
      const signedBefore = alreadySigned(() => verify(repo))
      if (signedBefore) {
        say(`${repo}: its signature and ${plats.length} SBOM attestations already check: not signed again`)
      } else {
        tool(COSIGN_IMAGE, cosignArgs('sign', { sign, ref: `${repo}@${digest}`, insecure }), t)
        for (const p of plats) tool(COSIGN_IMAGE, cosignArgs('attest', { sign, ref: `${repo}@${p.digest}`, predicate: `/w/${p.sbom}`, insecure }), t)
        verify(repo)
      }
      if (repo === source && !tagged(repo)) run('docker', tagArgs({ repo: viaHost(repo), tags, source: viaHost(`${source}@${digest}`) }), { quiet: true })
      // Every tag names the signed manifest list.
      for (const tag of tags) {
        const at = JSON.parse(run('docker', ['buildx', 'imagetools', 'inspect', '--format', '{{json .Manifest}}', viaHost(`${repo}:${tag}`)], { quiet: true }))
        if (at.digest !== digest) throw new Error(`${repo}:${tag} is ${at.digest}, not ${digest}`)
      }
      say(`${repo}: ${signedBefore ? 'signed before' : 'signed'} (${sign.startsWith('key=') ? 'key' : 'keyless'}), ${plats.length} SBOM attestations, verified; ${tags.join(', ')} → ${digest.slice(0, 19)}…`)
    }
    return { refs, digest, tags, platforms: plats }
  } finally {
    tryRun('docker', ['buildx', 'rm', BUILDER])
  }
}

/** Whether a repo is already signed: true when its verification (check) runs without throwing. */
export function alreadySigned(check) {
  try {
    check()
    return true
  } catch {
    return false
  }
}

/**
 * The release a tag names now, from its version label: '' when the tag
 * doesn't exist, null when it exists but couldn't be read.
 */
function releaseAt(ref) {
  const r = spawnSync('docker', ['buildx', 'imagetools', 'inspect', '--format', '{{json (index .Image "linux/amd64").Config.Labels}}', ref], { cwd: ROOT, encoding: 'utf8' })
  if (r.status !== 0) return isNotFound(r.stderr ?? '', ref) ? '' : null
  try {
    return JSON.parse(r.stdout)['org.opencontainers.image.version'] || null
  } catch {
    return null
  }
}

/**
 * Points a published release's follow tags (X.Y, latest) at the digest its
 * own tag already names, in every repo, once that digest's signature checks
 * (images.yml on main or a release tag, keyless; the dry run's key). Builds
 * and signs nothing. Returns { digest, moved: [ref], kept: [sentence] }.
 * as: the release the tags follow, when it isn't version (the rehearsal's
 * vX.Y.Z-rehearsal stands in for vX.Y.Z).
 */
export function follow(opts) {
  const { version, repos, sign, insecure = false, work, network, hostAlias, allowOlder = false } = opts
  const as = opts.as ?? version
  const viaHost = (ref) => (hostAlias ? ref.replace(hostAlias.from, hostAlias.to) : ref)
  const [own] = tagsFor({ track: 'release', version })
  if (!followTags(as).length) {
    say(`${own} has a suffix: X.Y and latest stay where they are`)
    return { digest: '', moved: [], kept: [] }
  }
  const env = {}
  for (const k of cosignEnvNames(sign)) {
    if (process.env[k] !== undefined) env[k] = process.env[k]
  }
  const t = { work, dockerConfig: opts.dockerConfig ?? loginsDir(), env, network }
  const digestOf = (ref) => digestAt(viaHost(ref))
  const digests = repos.map((r) => digestOf(`${r}:${own}`))
  const lacking = repos.filter((_, i) => !digests[i])
  if (lacking.length) throw new Error(`${own} isn't published in ${lacking.join(', ')}: the run on its tag publishes it (Re-run failed jobs there)`)
  const digest = digests[0]
  if (digests.some((d) => d !== digest)) throw new Error(`the registries hold different images for ${own}: ${[...new Set(digests)].join(', ')}`)
  const moved = []
  const kept = []
  for (const repo of repos) {
    // Its signature first: nothing points at an image that isn't ours.
    tool(COSIGN_IMAGE, cosignArgs('verify', { sign, ref: `${repo}@${digest}`, insecure }), t)
    const current = Object.fromEntries(followTags(as).map((tag) => [tag, releaseAt(viaHost(`${repo}:${tag}`))]))
    const plan = followPlan(as, current, { allowOlder })
    const unread = plan.filter((p) => p.unread && !p.move)
    if (unread.length) throw new Error(`couldn't read which release ${unread.map((p) => `${repo}:${p.tag}`).join(', ')} names, so it isn't moved: run this again`)
    const go = plan.filter((p) => p.move)
    for (const p of plan.filter((x) => !x.move)) kept.push(`${repo}:${p.tag} stays (${p.why})`)
    if (go.length) run('docker', tagArgs({ repo: viaHost(repo), tags: go.map((p) => p.tag), source: viaHost(`${repo}@${digest}`) }), { quiet: true })
    for (const p of go) {
      if (digestOf(`${repo}:${p.tag}`) !== digest) throw new Error(`${repo}:${p.tag} doesn't name ${digest} after the move`)
      moved.push(`${repo}:${p.tag}`)
      say(`${repo}:${p.tag} → ${own} (${digest.slice(0, 19)}…), ${p.why}`)
    }
  }
  for (const k of kept) say(k)
  return { digest, moved, kept }
}

/** Whether ghcr.io's nightly already is this commit (its revision label). */
function nightlyIsCurrent(commit) {
  const out = tryRun('docker', ['buildx', 'imagetools', 'inspect', '--format', '{{json (index .Image "linux/amd64").Config.Labels}}', `${IMAGES.ghcr}:nightly`])
  try {
    return JSON.parse(out)['org.opencontainers.image.revision'] === commit
  } catch {
    return false
  }
}

function report(r, heading) {
  const lines = [
    `### ${heading}`,
    '',
    `Manifest list ${r.digest}, tags ${r.tags.join(', ')}`,
    '',
    '| Platform | Digest | Compressed size |',
    '|---|---|---|',
    ...r.platforms.map((p) => `| ${p.platform} | ${p.digest} | ${(p.bytes / 1e6).toFixed(1)} MB |`),
    '',
    ...r.refs.map((x) => `- ${x}`),
    '',
  ]
  console.log(lines.join('\n'))
  if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, lines.join('\n') + '\n')
}

/** The dry run's registry and network, by name: what --keep leaves running. */
export const keptRegistry = { name: 'stayarr-dryrun-registry', network: 'stayarr-dryrun' }

/**
 * What a publish wrote, as --report saves it: the digest, the tags, and each
 * repo as this machine's docker reaches it (the dry run's by localhost:<port>).
 */
export function reportJson(r, viaHost = (ref) => ref) {
  return {
    digest: r.digest,
    tags: r.tags,
    repos: [...new Set(r.refs.map((ref) => viaHost(ref.slice(0, ref.lastIndexOf(':')))))],
    platforms: r.platforms.map((p) => ({ platform: p.platform, digest: p.digest, bytes: p.bytes })),
  }
}

function dryRun(o) {
  const port = Number(o.port ?? 5000)
  const { name, network } = keptRegistry
  // The builder and the tools reach the registry by its name on the dry
  // run's network; this machine's docker (imagetools) by the published port.
  const registry = `${name}:5000`
  const hostAlias = { from: registry, to: `localhost:${port}` }
  const work = mkdtempSync(join(tmpdir(), 'stayarr-publish-'))
  tryRun('docker', ['rm', '-f', '-v', name])
  tryRun('docker', ['network', 'rm', network])
  run('docker', ['network', 'create', network], { quiet: true })
  run('docker', ['run', '-d', '--name', name, '--network', network, '-p', `127.0.0.1:${port}:5000`, REGISTRY_IMAGE], { quiet: true })
  const buildkitdConfig = join(work, 'buildkitd.toml')
  writeFileSync(buildkitdConfig, `[registry."${registry}"]\n  http = true\n  insecure = true\n`)
  try {
    // A throwaway key pair (no password), for this run only.
    // As this user, like every tool: the work folder is this user's alone (on GitHub's
    // runners cosign's own user couldn't write the key into it).
    run('docker', ['run', '--rm', ...asThisUser(), '-v', `${work}:/w`, '-w', '/w', '-e', 'HOME=/w', '-e', 'COSIGN_PASSWORD=', '--entrypoint', 'cosign', COSIGN_IMAGE, 'generate-key-pair'], { quiet: true })
    process.env.COSIGN_PASSWORD = ''
    const repos = throwawayOnly([`${registry}/ghcr/stayarrwhile/stayarrwhile`, `${registry}/dockerhub/stayarrwhile/stayarrwhile`], registry)
    // The throwaway registry needs no login.
    const r = publish({ ...o, repos, sign: 'key=/w/cosign.key', insecure: true, work, network, buildkitdConfig, hostAlias, dockerConfig: '' })
    if (o.track === 'release') {
      // Run again, as a re-run of the workflow would: the release's image
      // must not change (its installers name the digest).
      say('publishing the same release again: it must keep its digest')
      const again = publish({ ...o, repos, sign: 'key=/w/cosign.key', insecure: true, work, network, buildkitdConfig, hostAlias, dockerConfig: '' })
      if (again.digest !== r.digest) throw new Error(`publishing ${o.version} again changed its digest: ${r.digest} → ${again.digest}`)
      say(`published again: the same digest, ${again.digest}, nothing rebuilt`)
      // Then as the owner publishing the release would: X.Y and latest follow
      // it, by the digest already signed (the rehearsal's tag stands in for its release).
      const as = o.version.replace(/-rehearsal$/, '')
      say(`the release is published: X.Y and latest follow ${as}`)
      const f = follow({ version: o.version, as, repos, sign: 'key=/w/cosign.key', insecure: true, work, network, hostAlias, dockerConfig: '' })
      if (f.digest && f.digest !== r.digest) throw new Error(`X.Y and latest followed ${f.digest}, not the published ${r.digest}`)
      r.tags = [...r.tags, ...f.moved.map((ref) => ref.slice(ref.lastIndexOf(':') + 1)).filter((t, i, all) => all.indexOf(t) === i)]
    }

    report(r, `Dry run: ${o.track} ${o.version}, pushed to a throwaway registry (${registry}), signed with a throwaway key`)
    if (o.report) writeFileSync(o.report, JSON.stringify(reportJson(r, (ref) => ref.replace(hostAlias.from, hostAlias.to)), null, 2) + '\n')
    const get = (path) => tryRun('docker', ['run', '--rm', '--network', network, '--entrypoint', 'wget', ALPINE_IMAGE, '-qO-', `http://${registry}${path}`])
    console.log(`registry catalog: ${get('/v2/_catalog')}`)
    for (const repo of repos) {
      const path = repo.slice(registry.length + 1)
      console.log(`${path} tags: ${get(`/v2/${path}/tags/list`)}`)
    }
    return 0
  } finally {
    rmSync(work, { recursive: true, force: true })
    if (o.keep) {
      say(`the throwaway registry is left running on localhost:${port} (--keep): docker rm -f -v ${name}; docker network rm ${network}`)
    } else {
      tryRun('docker', ['rm', '-f', '-v', name])
      tryRun('docker', ['network', 'rm', network])
      tryRun('docker', ['image', 'rm', REGISTRY_IMAGE, BUILDKIT_IMAGE])
      say('the throwaway registry, its storage and images, its network and the builder are removed')
    }
  }
}

function main(argv = process.argv.slice(2)) {
  const opt = (n) => {
    const i = argv.indexOf(n)
    return i >= 0 ? argv[i + 1] : undefined
  }
  const track = opt('--track') ?? 'release'
  const commit = opt('--commit') ?? tryRun('git', ['rev-parse', 'HEAD'])
  const version =
    track === 'nightly' ? (opt('--version') ?? (tryRun('git', ['describe', '--tags', '--match', 'v[0-9]*']) || 'nightly')) : opt('--version')
  const platforms = (opt('--platforms') ?? PLATFORMS.join(',')).split(',').map((s) => s.trim()).filter(Boolean)
  checkPlatforms(platforms)
  if (!/^[0-9a-f]{40}$/.test(commit ?? '')) throw new Error(`--commit must be a full commit (got "${commit}")`)

  if (argv.includes('--dry-run')) {
    return dryRun({
      track,
      version: track === 'release' ? (version ?? 'v0.0.0') : version,
      commit,
      platforms,
      port: opt('--port'),
      keep: argv.includes('--keep'),
      report: opt('--report'),
    })
  }
  const names = (opt('--registries') ?? 'ghcr,dockerhub').split(',').map((s) => s.trim()).filter(Boolean)
  for (const n of names) if (!IMAGES[n]) throw new Error(`unknown registry ${n}: ${Object.keys(IMAGES).join(', ')}`)
  if (!names.length) throw new Error('no registry to push to')
  if (argv.includes('--follow')) {
    // A published release: X.Y and latest follow it (images.yml, on the published release).
    const work = mkdtempSync(join(tmpdir(), 'stayarr-publish-'))
    try {
      const f = follow({ version, repos: names.map((n) => IMAGES[n]), sign: 'keyless', work, allowOlder: argv.includes('--allow-older') })
      const lines = [`### Images: ${version} published`, '', ...(f.moved.length ? f.moved.map((m) => `- ${m} → ${f.digest}`) : ['Nothing moved.']), ...f.kept.map((k) => `- ${k}`), '']
      console.log(lines.join('\n'))
      if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, lines.join('\n') + '\n')
      return 0
    } finally {
      rmSync(work, { recursive: true, force: true })
    }
  }
  if (track === 'nightly' && argv.includes('--skip-if-current') && nightlyIsCurrent(commit)) {
    say(`${IMAGES.ghcr}:nightly already is ${commit.slice(0, 12)}: nothing to publish`)
    return 0
  }
  const work = mkdtempSync(join(tmpdir(), 'stayarr-publish-'))
  try {
    // Keyless, always (owner, 4 Dec 2026): Sigstore, with this workflow's identity.
    const republishOnly = argv.includes('--republish-only')
    if (republishOnly && track !== 'release') throw new Error('--republish-only is for a release (--track release --version vX.Y.Z)')
    const r = publish({ track, version, commit, platforms, repos: names.map((n) => IMAGES[n]), sign: 'keyless', work, republishOnly })
    report(r, `Images: ${track} ${version}`)
    return 0
  } finally {
    rmSync(work, { recursive: true, force: true })
  }
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  try {
    process.exit(main())
  } catch (err) {
    console.error(`✕ publish-images: ${err.message}`)
    process.exit(1)
  }
}
