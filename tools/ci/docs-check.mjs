#!/usr/bin/env node
// The documentation's own checks, part of make lint (so Quick runs them on
// every change, and a change that is documentation only gets them too):
// every relative link and picture in the repo's Markdown leads to a file
// that exists, with the same case (GitHub's paths are case-sensitive), and
// every #anchor to a heading there; a link that climbs out of the files
// may only reach the repository's own pages (issues, releases, ...); and
// every picture has alt text.
//
//   node tools/ci/docs-check.mjs [root]
//
// Prints one line per finding, "file:line: what", and exits 1 when there
// is any. Links resolve as GitHub resolves them on a file's page,
// github.com/<owner>/<repo>/blob/<branch>/<path>. Web and mail links
// aren't fetched.
import { execFileSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

// --- headings and their anchors ---------------------------------------------------------
// As GitHub makes them: the heading's text, lower-cased, punctuation and
// symbols dropped, each space a hyphen; a repeat gets -1, -2, ...
export function headingText(md) {
  return md
    .replace(/<[^>]+>/g, '')
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/[`*~]/g, '')
    .trim()
}
export function slug(text) {
  return text
    .toLowerCase()
    .replace(/[^\p{L}\p{M}\p{N}\p{Pc} -]/gu, '')
    .replace(/ /g, '-')
}
export function anchorsOf(md) {
  const seen = new Map()
  const out = new Set()
  let fence = false
  for (const line of md.split('\n')) {
    if (/^\s*(```|~~~)/.test(line)) fence = !fence
    if (fence) continue
    const h = /^ {0,3}#{1,6}\s+(.+?)\s*#*\s*$/.exec(line)
    if (h) {
      const base = slug(headingText(h[1]))
      const n = seen.get(base) ?? 0
      seen.set(base, n + 1)
      out.add(n ? `${base}-${n}` : base)
    }
    for (const m of line.matchAll(/<a\s[^>]*(?:id|name)="([^"]+)"/gi)) out.add(m[1])
  }
  return out
}

// --- links and pictures -----------------------------------------------------------------
// Every link and picture in a Markdown file, with its line and alt text:
// [x](u), ![alt](u), [x]: u, and HTML href, src and srcset. Code is skipped.
export function linksOf(md) {
  const out = []
  let fence = false
  md.split('\n').forEach((raw, i) => {
    if (/^\s*(```|~~~)/.test(raw)) {
      fence = !fence
      return
    }
    if (fence) return
    const line = raw.replace(/`[^`]*`/g, '')
    const add = (url, kind, alt) => url && out.push({ url: url.trim(), kind, alt, line: i + 1 })
    for (const m of line.matchAll(/(!?)\[([^\]]*)\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)/g)) {
      add(m[3], m[1] ? 'picture' : 'link', m[1] ? m[2] : undefined)
    }
    const ref = /^\s{0,3}\[[^\]]+\]:\s*<?(\S+?)>?(\s|$)/.exec(line)
    if (ref) add(ref[1], 'link')
    for (const m of line.matchAll(/\bhref="([^"]+)"/gi)) add(m[1], 'link')
    for (const m of line.matchAll(/<img\b[^>]*>/gi)) {
      const src = /\bsrc="([^"]+)"/i.exec(m[0])
      const alt = /\balt="([^"]*)"/i.exec(m[0])
      if (src) add(src[1], 'picture', alt ? alt[1] : '')
    }
    for (const m of line.matchAll(/\bsrcset="([^"]+)"/gi)) {
      for (const part of m[1].split(',')) add(part.trim().split(/\s+/)[0], 'source')
    }
  })
  return out
}

// The repository's own pages a relative link may climb to (github.com/<owner>/<repo>/<page>).
export const REPO_PAGES = ['issues', 'pulls', 'releases', 'tags', 'discussions', 'security', 'wiki', 'actions', 'blob', 'tree', 'raw', 'commits', 'milestones', 'labels']

/** What's wrong with one link from file (a path from the root), or null. has(path): exists with this case. */
export function checkLink(file, url, { has, hasOtherCase, anchorsFor }) {
  if (/^[a-z][a-z0-9+.-]*:/i.test(url) || url.startsWith('//')) return null // a web or mail link
  const [p, hash] = url.split('#', 2)
  let target = file
  if (p) {
    const decoded = decodeURIComponent(p.split('?')[0])
    // owner/repo/blob/branch/<dirs of file>/<link>, as GitHub resolves it
    const parts = ['owner', 'repo', 'blob', 'main', ...path.posix.dirname(file).split('/').filter((s) => s && s !== '.')]
    const out = decoded.startsWith('/') ? ['owner', 'repo', 'blob', 'main'] : parts
    for (const seg of decoded.split('/')) {
      if (seg === '' || seg === '.') continue
      if (seg === '..') out.pop()
      else out.push(seg)
    }
    if (out.length < 2 || out[0] !== 'owner' || out[1] !== 'repo') return `climbs out of the repository (${url})`
    if (out[2] !== 'blob' || out[3] !== 'main') {
      // blob, tree and raw need a branch and a path after them.
      const whole = ['blob', 'tree', 'raw'].includes(out[2]) ? out.length >= 5 : out.length >= 3
      if (whole && REPO_PAGES.includes(out[2])) return null
      return `no such page of the repository (${url})`
    }
    target = out.slice(4).join('/')
    if (!target) return null
    if (!has(target)) {
      return hasOtherCase(target) ? `the case differs from the file's, which GitHub treats as another file (${url})` : `no such file (${url})`
    }
  }
  if (hash !== undefined && /\.md$/i.test(target)) {
    if (!anchorsFor(target).has(decodeURIComponent(hash))) return `no heading for #${hash} in ${target}`
  }
  return null
}

/** Problems with one Markdown file's links and pictures: [{ line, what }]. */
export function checkFile(file, md, repo) {
  const out = []
  for (const l of linksOf(md)) {
    if (l.kind === 'picture' && !(l.alt ?? '').trim()) out.push({ line: l.line, what: `a picture with no alt text (${l.url})` })
    const why = checkLink(file, l.url, repo)
    if (why) out.push({ line: l.line, what: why })
  }
  return out
}

// --- the repository ---------------------------------------------------------------------
/** The repo's files (git's list when it has one, else a walk), and how to look them up. */
export function repoAt(root) {
  let files
  try {
    files = execFileSync('git', ['ls-files', '-z', '--cached', '--others', '--exclude-standard'], { cwd: root, encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] })
      .split('\0')
      .filter(Boolean)
  } catch {
    files = walk(root)
  }
  const exact = new Set()
  for (const f of files) {
    const parts = f.split('/')
    for (let i = 1; i <= parts.length; i++) exact.add(parts.slice(0, i).join('/'))
  }
  const lower = new Set([...exact].map((f) => f.toLowerCase()))
  const anchors = new Map()
  return {
    files,
    has: (p) => exact.has(p.replace(/\/$/, '')),
    hasOtherCase: (p) => lower.has(p.replace(/\/$/, '').toLowerCase()),
    anchorsFor: (p) => {
      if (!anchors.has(p)) anchors.set(p, anchorsOf(fs.readFileSync(path.join(root, p), 'utf8').replace(/\r/g, '')))
      return anchors.get(p)
    },
  }
}

const SKIP = new Set(['.git', 'node_modules', 'dist', '.dev', '.stress'])
function walk(root, dir = '') {
  const out = []
  for (const e of fs.readdirSync(path.join(root, dir), { withFileTypes: true })) {
    if (SKIP.has(e.name)) continue
    const rel = dir ? `${dir}/${e.name}` : e.name
    if (e.isDirectory()) out.push(...walk(root, rel))
    else out.push(rel)
  }
  return out
}

/** Every finding in the repo's Markdown: ["file:line: what"]. */
export function checkRepo(root) {
  const repo = repoAt(root)
  const out = []
  for (const f of repo.files.filter((x) => /\.md$/i.test(x)).sort()) {
    if (!fs.existsSync(path.join(root, f))) continue // deleted, not yet staged
    const md = fs.readFileSync(path.join(root, f), 'utf8').replace(/\r/g, '')
    for (const p of checkFile(f, md, repo)) out.push(`${f}:${p.line}: ${p.what}`)
  }
  return out
}

if (process.argv[1] && pathToFileURL(path.resolve(process.argv[1])).href === import.meta.url) {
  const root = path.resolve(process.argv[2] ?? path.join(path.dirname(fileURLToPath(import.meta.url)), '..', '..'))
  const found = checkRepo(root)
  for (const f of found) console.log(f)
  const n = found.length
  console.log(n ? `docs-check: ${n} finding${n === 1 ? '' : 's'}` : 'docs-check: every link, anchor and picture in the Markdown is fine')
  process.exit(n ? 1 : 0)
}
