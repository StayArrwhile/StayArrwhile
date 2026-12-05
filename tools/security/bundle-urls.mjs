#!/usr/bin/env node
// The web-bundle check (field notes F27, item 5): the built web app may name
// no outside host it could load from (fonts, CDNs, analytics). The only
// outside addresses it may hold are the plain links docs/privacy.md lists
// (Trailer, TMDB and IMDb on a title's page, plex.tv's app), placeholders on
// reserved names (.example, .invalid, home.lan …), XML namespaces, and the
// default addresses of services the owner can choose to add (ntfy.sh).
//
//   node tools/security/bundle-urls.mjs <dist folder> <out.json>
//
// Writes a checks file for tools/secreport: one check, with every host found.
import { readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { extname, join } from 'node:path'

const [dist, outFile] = process.argv.slice(2)
if (!dist || !outFile) {
  console.error('bundle-urls: give the dist folder and the output file')
  process.exit(2)
}

// Hosts the bundle may name, and why.
const allowed = new Map([
  ['www.w3.org', 'XML namespaces (SVG, XHTML, MathML)'],
  ['www.themoviedb.org', "a title's TMDB link (docs/privacy.md)"],
  ['www.imdb.com', "a title's IMDb link (docs/privacy.md)"],
  ['www.youtube.com', "a title's Trailer link (docs/privacy.md)"],
  ['app.plex.tv', 'the Play link to Plex (docs/privacy.md)'],
  ['ntfy.sh', "ntfy's own server, the default when the owner adds an ntfy channel"],
  ['react.dev', "React's error messages (text only)"],
  ['reactjs.org', "React's error messages (text only)"],
  ['tailwindcss.com', "Tailwind's licence comment in the CSS (text only)"],
])
// Names reserved for examples and private use (RFC 2606, 6761, 6762),
// loopback and private addresses, and the documentation ranges the forms'
// examples use (RFC 5737: 192.0.2.x, 198.51.100.x, 203.0.113.x):
// placeholders, never a real service.
const reserved =
  /(^|\.)(example|invalid|test|localhost|local|lan|home\.lan)$|(^|\.)example\.(com|net|org)$|^localhost$|^127\.|^10\.|^192\.168\.|^172\.(1[6-9]|2\d|3[01])\.|^192\.0\.2\.|^198\.51\.100\.|^203\.0\.113\.|^\[?::1\]?$/

const files = []
function walk(dir) {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) walk(p)
    else if (['.js', '.mjs', '.css', '.html', '.json', '.svg', '.webmanifest'].includes(extname(name))) files.push(p)
  }
}
walk(dist)

const hosts = new Map()
for (const f of files) {
  const text = readFileSync(f, 'utf8')
  for (const m of text.matchAll(/\b(?:https?:)?\/\/([a-z0-9][a-z0-9.-]*\.[a-z]{2,}|\d{1,3}(?:\.\d{1,3}){3})(?::\d+)?/gi)) {
    const host = m[1].toLowerCase()
    hosts.set(host, (hosts.get(host) ?? 0) + 1)
  }
}

const unexpected = [...hosts.keys()].filter((h) => !allowed.has(h) && !reserved.test(h)).sort()
const detail = unexpected.length
  ? `${unexpected.length} unexpected: ${unexpected.join(', ')}`
  : `${files.length} files, ${hosts.size} hosts named, all links or placeholders`
writeFileSync(
  outFile,
  JSON.stringify([{ name: 'The web app loads nothing from outside the server (no fonts, CDNs or analytics)', ok: unexpected.length === 0, detail }], null, 2) + '\n',
)
console.log(`bundle-urls: ${detail}`)
for (const [h, n] of [...hosts].sort()) console.log(`  ${unexpected.includes(h) ? '✕' : '●'} ${h} (${n}×)${allowed.has(h) ? ` — ${allowed.get(h)}` : ''}`)
