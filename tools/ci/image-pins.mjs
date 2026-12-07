#!/usr/bin/env node
// Every image a script pins by digest is pinned the same in a Dockerfile
// Dependabot reads (deploy/*Dockerfile), so Dependabot's bumps reach the
// scripts too.
//
//   node tools/ci/image-pins.mjs          check; exit 1 with what differs
//   node tools/ci/image-pins.mjs --fix    rewrite the scripts' pins to the
//                                         Dockerfiles' (after a Dependabot bump)
//
// Dependabot updates the FROM lines of deploy/Dockerfile, ci.Dockerfile,
// stress.Dockerfile and tool-images.Dockerfile, but not an image named in a
// script (publish-images.mjs, image-checks.mjs, signing.ps1, tools/release),
// which kept its old digest. Run by node --test (tools/ci, in Quick), so a
// Dependabot pull request that bumps a tool fails until the scripts follow.
// A script that names one of those images by its tag alone (alpine:3.24,
// with no @sha256:) fails too: --fix can't choose its digest for it. So
// does a Dockerfile that pulls one by its tag alone: a FROM, a COPY --from
// or RUN --mount from an image, or a "# syntax=" line (BuildKit pulls the
// Dockerfile frontend it names to read the file; without one the pinned
// builder's own frontend reads it).
import { execFileSync } from 'node:child_process'
import { readFileSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

export const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..', '..')

// name[:tag]@sha256:<64 hex>, where name is a registry path (lowercase).
const PIN = /([a-z0-9][a-z0-9._-]*(?:\/[a-z0-9][a-z0-9._-]*)*)(?::([A-Za-z0-9][A-Za-z0-9._-]*))?@sha256:([0-9a-f]{64})/g

/** The pins in a text: [{ name, tag, digest, ref, index }]. */
export function pinsIn(text) {
  return [...text.matchAll(PIN)].map((m) => ({ name: m[1], tag: m[2] ?? '', digest: m[3], ref: m[0], index: m.index }))
}

// name:tag with no digest after it: a registry's host:port may lead the name
// (localhost:5000/x/y:1), and the tag is taken whole, so it can't stop short
// of a digest. Not after $ ($env:X is PowerShell's) or a / (a path, a URL)
// unless it is docker://, nor before a / (a registry's host:port on its own).
const TAGGED = /(?:(?<=docker:\/\/)|(?<![A-Za-z0-9._/:@$-]))((?:[a-z0-9][a-z0-9.-]*:\d+\/)?[a-z0-9][a-z0-9._-]*(?:\/[a-z0-9][a-z0-9._-]*)*):([A-Za-z0-9][A-Za-z0-9._-]*)(?![A-Za-z0-9._/-]|@sha256:)/g
// This project's own images, built where they run and never pulled.
const OWN = /(^|\/)stayarr[a-z0-9._-]*$/
// Names that look like an image's but aren't one: Trivy's vulnerability
// database (an OCI artifact that must stay current), and a host on its own.
export const NOT_IMAGES = new Set(['ghcr.io/aquasecurity/trivy-db', 'localhost'])
// Where a name:tag is an image whatever its name: FROM, image:, docker://,
// or anything after docker run, pull or create on the same line.
const IMAGE_PLACE = /(?:\bFROM\s+(?:--platform=\S+\s+)?|\bimage:\s*['"]?|docker:\/\/|\bdocker\s+(?:run|pull|create)\b.*\s['"]?)$/

/** Whether one name:tag match in a line is an image named without a digest. */
function isUnpinnedImage(line, m, names) {
  const [ref, name, tag] = m
  if (!/[a-z]/.test(name) || OWN.test(name) || NOT_IMAGES.has(name)) return false
  // A tag an image has: a digit in it (3.22, v1.57.2, 2), or latest.
  if (!/\d/.test(tag) && tag !== 'latest') return false
  // A known image, or a name with a registry or namespace path (aquasec/trivy, ghcr.io/x/y).
  if (names.has(name) || name.includes('/')) return true
  const before = line.slice(0, m.index)
  if (IMAGE_PLACE.test(before)) return true
  // A string that is the reference alone, with a version's tag
  // ('golang:1.26-alpine', 'tool:v2'): an all-digit one there is more likely
  // a port (host:6262), and 30px a style.
  const quote = before.at(-1)
  return Boolean(quote) && `'"\``.includes(quote) && line[m.index + ref.length] === quote && /^v?\d+(\.\d+)*([.-][A-Za-z0-9.-]+)?$/.test(tag) && !/^\d+$/.test(tag)
}

/**
 * Every image a text names by tag alone, with no digest: [{ name, tag, ref }].
 * A known image (one a Dockerfile pins) with an image's tag; any name with a
 * registry or namespace path; any name where an image goes (FROM, image:,
 * docker run); a string that is a reference alone. Comment lines are
 * skipped, and so are this project's own images (stayarrwhile:..., built
 * where they run) and a tag with no digit (node:test is an import).
 */
export function unpinnedIn(text, names) {
  return text
    .split(/\r?\n/)
    .filter((l) => !/^\s*(#|\/\/|\*|\/\*|<#)/.test(l))
    .flatMap((l) => [...l.matchAll(TAGGED)].filter((m) => isUnpinnedImage(l, m, names)))
    .map((m) => ({ name: m[1], tag: m[2], ref: m[0] }))
}

/** A Dockerfile's FROM pins (comments ignored). */
export function dockerfilePins(text) {
  return text
    .split(/\r?\n/)
    .filter((l) => /^\s*FROM\s/i.test(l))
    .flatMap((l) => pinsIn(l))
}

const DIGEST = /@sha256:[0-9a-f]{64}$/

/**
 * Every image a Dockerfile pulls by its tag alone: [{ ref, where }]. The
 * frontend a "# syntax=" parser directive names (directives are the comment
 * lines at the very top); each FROM's image; and an image a COPY or ADD
 * --from=, or a RUN --mount=...,from=, takes files from. A stage the file
 * built before (FROM base, COPY --from=go), a stage's number and scratch are
 * not pulled.
 */
export function dockerfileUnpinned(text) {
  const lines = text.split(/\r?\n/)
  const out = []
  for (const l of lines) {
    const d = /^#\s*([a-z]+)\s*=\s*(.*?)\s*$/i.exec(l)
    if (!d) break
    if (d[1].toLowerCase() === 'syntax' && !DIGEST.test(d[2])) out.push({ ref: d[2], where: 'its # syntax= line, the Dockerfile frontend BuildKit pulls to read it' })
  }
  const stages = new Set(['scratch'])
  const pulled = (ref, where) => {
    if (!stages.has(ref.toLowerCase()) && !/^\d+$/.test(ref) && !DIGEST.test(ref)) out.push({ ref, where })
  }
  for (const l of lines) {
    if (/^\s*#/.test(l)) continue
    const from = /^\s*FROM\s+(?:--\S+\s+)*(\S+)(?:\s+AS\s+(\S+))?/i.exec(l)
    if (from) {
      pulled(from[1], 'FROM')
      if (from[2]) stages.add(from[2].toLowerCase())
      continue
    }
    if (!/^\s*(COPY|ADD|RUN)\s|^\s*--mount=/i.test(l)) continue
    for (const m of l.matchAll(/(?:^|\s)--from=(\S+)/g)) pulled(m[1], `${l.trim().split(/\s+/)[0].toUpperCase()} --from`)
    for (const m of l.matchAll(/(?:^|\s)--mount=(\S+)/g)) {
      const src = m[1].split(',').find((kv) => /^from=/i.test(kv))
      if (src) pulled(src.slice('from='.length), 'RUN --mount')
    }
  }
  return out
}

export const isDockerfile = (path) => /(^|\/)([^/]*\.)?Dockerfile$/.test(path)
const SCRIPT = /\.(mjs|cjs|js|ps1|sh|ya?ml)$/
const TEST = /\.test\.(mjs|cjs|js|ps1|ts)$/

/** The tracked files to read: { dockerfiles, scripts } (paths from the root). */
export function trackedFiles(root = ROOT) {
  const files = execFileSync('git', ['ls-files', 'deploy', 'tools', '.github', 'Makefile'], { cwd: root, encoding: 'utf8' })
    .split('\n')
    .filter(Boolean)
  return {
    dockerfiles: files.filter((f) => f.startsWith('deploy/') && isDockerfile(f)),
    scripts: files.filter((f) => !isDockerfile(f) && (SCRIPT.test(f) || f === 'Makefile') && !TEST.test(f)),
  }
}

/** A tag's variant, what follows its version: 26-alpine → -alpine, 1.26-bookworm → -bookworm, 3.22 → ''. */
export function variantOf(tag) {
  return tag.replace(/^v?\d+(\.\d+)*/, '')
}

/**
 * Which of an image's Dockerfile pins (all: [{ ref, tag, path }]) a
 * script's pin follows: the one with its tag (a new digest), else the only
 * one, else the only one of its variant (node:22-alpine follows
 * node:26-alpine, not node:26-bookworm); undefined when that is ambiguous.
 */
export function followPin(pin, all) {
  const sameTag = all.find((w) => w.tag === pin.tag)
  if (sameTag) return sameTag
  if (all.length === 1) return all[0]
  const sameVariant = all.filter((w) => variantOf(w.tag) === variantOf(pin.tag))
  return sameVariant.length === 1 ? sameVariant[0] : undefined
}

const short = (ref) => ref.replace(/@sha256:(.{12}).*/, '@sha256:$1…')

/**
 * The verdict for the files' texts: { problems: [sentence], want: Map(name →
 * [{ ref, tag, path }]) }. dockerfiles and scripts are { path: text }.
 * An image may be pinned under several tags, one per use (golang:1.26-alpine
 * builds the app, golang:1.26-bookworm the CI image; node:26-alpine the web
 * app, node:22-alpine the egress test's driver), each tag once and with one
 * digest; a script's pin must be one of them, and --fix brings it along to
 * the one it follows (followPin).
 */
export function verdict(dockerfiles, scripts) {
  const problems = []
  const want = new Map()
  for (const [path, text] of Object.entries(dockerfiles)) {
    // Pulled by its tag alone: whatever the tag points to that day builds it, and no Dependabot.
    for (const u of dockerfileUnpinned(text)) {
      const drop = u.where.startsWith('its # syntax=') ? ", or drop the line: the builder's own frontend then reads the file" : ''
      problems.push(`${path} pulls ${u.ref} by its tag alone (${u.where}), so it builds with whatever that tag points to that day: pin it by digest (${u.ref}@sha256:…)${drop}`)
    }
    for (const p of dockerfilePins(text)) {
      const all = want.get(p.name) ?? []
      const had = all.find((w) => w.tag === p.tag)
      if (had && had.ref !== p.ref) problems.push(`${p.name}:${p.tag} is pinned twice in the Dockerfiles: ${had.ref} (${had.path}) and ${p.ref} (${path})`)
      else if (!had) all.push({ ref: p.ref, tag: p.tag, path })
      want.set(p.name, all)
    }
  }
  for (const [path, text] of Object.entries(scripts)) {
    for (const p of pinsIn(text)) {
      const all = want.get(p.name)
      if (!all) {
        problems.push(`${path} pins ${p.name}, which no deploy/*Dockerfile names, so Dependabot never updates it: add it to deploy/tool-images.Dockerfile`)
        continue
      }
      if (all.some((w) => w.ref === p.ref)) continue
      const to = followPin(p, all)
      problems.push(
        to
          ? `${path} pins ${short(p.ref)}, but ${to.path} has ${short(to.ref)}: run node tools/ci/image-pins.mjs --fix`
          : `${path} pins ${short(p.ref)}, which no Dockerfile pins, and which of theirs it follows isn't clear (${all.map((w) => short(w.ref)).join(', ')}): pin one of them`,
      )
    }
    // An image by its tag alone: whatever the tag points to that day, and no Dependabot.
    for (const u of unpinnedIn(text, want)) {
      const all = want.get(u.name)
      const w = all && (followPin(u, all) ?? all[0])
      const how = w ? `pin it as ${w.path} does (${short(w.ref)})` : `pin it by digest (${u.ref}@sha256:…) and add it to deploy/tool-images.Dockerfile`
      problems.push(`${path} runs ${u.ref} with no digest, so it runs whatever that tag points to that day and Dependabot never updates it: ${how}`)
    }
  }
  return { problems, want }
}

/** A script's text with every pin of a known image set to the Dockerfiles' one it follows (followPin). */
export function fixed(text, want) {
  return text.replace(PIN, (ref, name, tag) => {
    const all = want.get(name)
    if (!all || all.some((w) => w.ref === ref)) return ref
    return followPin({ tag: tag ?? '' }, all)?.ref ?? ref
  })
}

function read(root, paths) {
  return Object.fromEntries(paths.map((p) => [p, readFileSync(join(root, p), 'utf8')]))
}

export function main(argv = process.argv.slice(2), { root = ROOT, log = console.log } = {}) {
  const files = trackedFiles(root)
  const dockerfiles = read(root, files.dockerfiles)
  const scripts = read(root, files.scripts)
  const { problems, want } = verdict(dockerfiles, scripts)
  if (argv.includes('--fix')) {
    let changed = 0
    for (const [path, text] of Object.entries(scripts)) {
      const next = fixed(text, want)
      if (next !== text) {
        writeFileSync(join(root, path), next)
        changed++
        log(`● ${path}: pins set to the Dockerfiles'`)
      }
    }
    const after = verdict(dockerfiles, read(root, files.scripts)).problems
    for (const p of after) log(`✕ ${p}`)
    log(after.length ? '' : `● ${changed ? `${changed} files changed; ` : ''}every script pins its images as the Dockerfiles do.`)
    return after.length ? 1 : 0
  }
  for (const p of problems) log(`✕ ${p}`)
  const pins = [...want.values()].reduce((n, all) => n + all.length, 0)
  if (!problems.length) log(`● ${pins} pins of ${want.size} images in deploy/*Dockerfile, each pulled by its digest; every script pins them the same.`)
  return problems.length ? 1 : 0
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) process.exit(main())
