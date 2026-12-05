#!/usr/bin/env node
// Which browser specs cover what changed (field notes item 66): the
// pre-flight (make preflight, tools\release.ps1 -Preflight) runs only those,
// after the foundation (web/e2e/lanes.ts), in minutes. The full suite still
// runs in CI and at every release.
//
//   node tools/changed-specs.mjs [base]
//
// base: the commit to compare with. Default: the newest release tag. The
// working tree's uncommitted and untracked changes count too.
//
// Prints one line for E2E_ONLY: spec file names separated by commas, "all"
// when shared code changed (the shell, primitives, API client, fakes, e2e
// helpers …), or "foundation" when no screen changed (phase1–4 still run:
// they set up, add, grab and import through the real server, a smoke test
// of the Go side). A second line on stderr says why.
import { execFileSync } from 'node:child_process'
import { readdirSync, readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const repo = join(dirname(fileURLToPath(import.meta.url)), '..')
const git = (...args) => execFileSync('git', args, { cwd: repo, encoding: 'utf8' }).trim()

let base = process.argv[2] || process.env.PREFLIGHT_BASE || ''
if (!base) {
  try {
    base = git('describe', '--tags', '--abbrev=0', '--match', 'v[0-9]*', 'HEAD')
  } catch {
    base = 'HEAD'
  }
}
const changed = new Set(
  [
    git('diff', '--name-only', base),
    git('ls-files', '--others', '--exclude-standard'),
  ]
    .join('\n')
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean),
)

const specsDir = join(repo, 'web', 'e2e')
const specs = readdirSync(specsDir).filter((f) => f.endsWith('.spec.ts')).sort()
const text = Object.fromEntries(specs.map((f) => [f, readFileSync(join(specsDir, f), 'utf8')]))

// Code every screen uses: any change runs every spec.
const shared = [
  /^web\/src\/(app|api|components|lib|styles)\//,
  /^web\/src\/main\.tsx$/,
  /^web\/src\/features\/(shell|auth|flight)\//,
  /^web\/(index\.html|package\.json|package-lock\.json|vite\.config\.ts|tsconfig\.json|playwright\.config\.ts)$/,
  /^web\/public\//,
  /^web\/e2e\/(?!.*\.spec\.ts$)/,
  /^cmd\/stayarrwhile\/fakes\.go$/,
  /^internal\/testfakes\//,
  /^testdata\/(migrate|fixtures|cardigann)\//,
]
// Not part of any screen.
const ignored = [/\.test\.tsx?$/, /\.stories\.tsx$/, /^web\/src\/test\//, /^web\/\.storybook\//]

// A feature folder's screens, by the words its specs use to reach them.
const routes = {
  activity: ["'/activity"],
  add: ['Add with', "'/discover", "'/title/"],
  collections: ["'/collection"],
  discover: ["'/discover"],
  films: ["'/films", "openTitle(page, 'film'"],
  forecast: ["'/forecast"],
  home: ["goto('/')", "toHaveURL(/\\/$/)"],
  import: ["'/import"],
  indexers: ["'/indexers", "'/settings/indexers"],
  library: ["'/films", "'/series", "'/music", "'/library", 'showGrid('],
  music: ["'/music"],
  overview: ["'/overview"],
  people: ["'/person"],
  profiles: ["'/profiles", "'/settings/profiles"],
  requests: ["'/requests"],
  series: ["'/series", "openTitle(page, 'series'"],
  settings: ["'/settings"],
  setup: ["'/setup"],
  subtitles: ['Subtitles'],
  system: ["'/system", "'/bridge"],
  title: ["'/title/", 'openTitle(', 'openTab('],
  users: ["'/settings/users", "'/account"],
}

const picked = new Set()
const why = []
let all = false
for (const file of changed) {
  if (ignored.some((r) => r.test(file))) continue
  if (shared.some((r) => r.test(file))) {
    all = true
    why.push(`${file} is shared`)
    continue
  }
  const spec = /^web\/e2e\/([^/]+\.spec\.ts)$/.exec(file)
  if (spec && specs.includes(spec[1])) {
    picked.add(spec[1])
    continue
  }
  const feature = /^web\/src\/features\/([^/]+)\//.exec(file)
  if (feature) {
    const needles = routes[feature[1]]
    if (!needles) {
      all = true
      why.push(`${file}: no screen map for features/${feature[1]} (add it to tools/changed-specs.mjs)`)
      continue
    }
    const hits = specs.filter((s) => needles.some((n) => text[s].includes(n)))
    for (const s of hits) picked.add(s)
    why.push(`features/${feature[1]}: ${hits.length} spec${hits.length === 1 ? '' : 's'}`)
  }
}

let out
if (all) out = 'all'
else if (picked.size) out = [...picked].sort().join(',')
else out = 'foundation'
process.stderr.write(
  `changed since ${base}: ${changed.size} files; browser specs: ${out === 'all' ? 'all' : out === 'foundation' ? 'the foundation only' : `${picked.size} + the foundation`}${why.length ? ` (${[...new Set(why)].slice(0, 6).join('; ')})` : ''}\n`,
)
process.stdout.write(out + '\n')
