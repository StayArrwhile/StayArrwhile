#!/usr/bin/env node
// The README's "By the numbers", measured on a release's own image (field
// notes items 78 and 79). The Release workflow's assets run
// (tools/release/build.ps1) runs it on the published image, beside its
// security checks, and keeps the rows in release.json; tools\release.ps1
// prints them, so the README is updated from the release rather than by hand.
//
//   node tools/by-the-numbers.mjs --image stayarrwhile:v0.4.3 [--idle 120] [--name stayarr-num]
//
// - Download and On disk: `docker image ls --tree` (its CONTENT SIZE and
//   DISK USAGE columns: the compressed layers, and the image unpacked).
// - Memory at rest: two fresh containers started side by side, each left
//   idle for --idle seconds, then three `docker stats` readings 5 s apart. A
//   run's reading is the median of its three; the row shows the median of
//   the two runs (their mean), and the note under the table both runs.
//
// The containers are named <name>-1 and <name>-2, run on Docker's default
// network with nothing set up (a new install contacts nothing: the egress
// test proves it) and are removed, with their volumes, at the end.
import { spawnSync } from 'node:child_process'

const args = process.argv.slice(2)
const opt = (name, dflt) => {
  const i = args.indexOf(name)
  return i >= 0 ? args[i + 1] : dflt
}
const image = opt('--image')
const idle = Number(opt('--idle', '120'))
const name = opt('--name', `stayarr-num-${process.pid}`)
if (!image) {
  console.error('by-the-numbers: --image is required')
  process.exit(2)
}
const version = (/:(v[\w.-]+)$/.exec(image) ?? [])[1] ?? image

function docker(cmdArgs, { allowFail = false } = {}) {
  const r = spawnSync('docker', cmdArgs, { encoding: 'utf8' })
  if (r.status !== 0 && !allowFail) throw new Error(`docker ${cmdArgs.slice(0, 2).join(' ')} … failed (${r.status}): ${(r.stderr || r.stdout).trim()}`)
  return r
}
const sleep = (ms) => new Promise((done) => setTimeout(done, ms))

// --- the two sizes -----------------------------------------------------------------
// `docker image ls --tree` has no --format yet: read its columns by the header.
export function sizes(text) {
  const lines = text.split(/\r?\n/).filter((l) => l.trim())
  const cols = (l) => l.trim().split(/\s{2,}/)
  const head = cols(lines[0])
  const row = lines.slice(1).find((l) => !/^\s*[└├│]/.test(l))
  if (!row) throw new Error(`no image row in:\n${text}`)
  const cells = cols(row)
  const at = (h) => {
    const i = head.indexOf(h)
    if (i < 0 || !cells[i]) throw new Error(`no ${h} column in:\n${text}`)
    return cells[i].replace(/^([\d.]+)\s*([kMG]?B)$/, '$1 $2')
  }
  return { download: at('CONTENT SIZE'), disk: at('DISK USAGE') }
}

// "52.3MiB / 15.5GiB" → 52.3
export function mib(usage) {
  const m = /^([\d.]+)\s*([KMG]i?B|B)\b/.exec(usage.trim())
  if (!m) throw new Error(`can't read the memory in "${usage}"`)
  const scale = { B: 1 / 1048576, KiB: 1 / 1024, KB: 1 / 1024, MiB: 1, MB: 1, GiB: 1024, GB: 1024 }[m[2]]
  return Number(m[1]) * scale
}
export const median = (xs) => {
  const s = [...xs].sort((a, b) => a - b)
  const h = Math.floor(s.length / 2)
  return s.length % 2 ? s[h] : (s[h - 1] + s[h]) / 2
}

async function main() {
  const size = sizes(docker(['image', 'ls', '--tree', image]).stdout)
  const arch = docker(['image', 'inspect', '-f', '{{.Os}}/{{.Architecture}}', image]).stdout.trim()

  const boxes = [`${name}-1`, `${name}-2`]
  const cleanup = () => boxes.forEach((b) => docker(['rm', '-f', '-v', b], { allowFail: true }))
  process.on('exit', cleanup)
  for (const sig of ['SIGINT', 'SIGTERM']) process.on(sig, () => process.exit(130))
  for (const b of boxes) docker(['run', '-d', '--name', b, image])
  await sleep(idle * 1000)
  const readings = boxes.map(() => [])
  for (let i = 0; i < 3; i++) {
    if (i) await sleep(5000)
    boxes.forEach((b, k) => {
      const running = docker(['inspect', '-f', '{{.State.Running}}', b]).stdout.trim()
      if (running !== 'true') throw new Error(`${b} stopped while idle: ${docker(['logs', '--tail', '20', b], { allowFail: true }).stderr}`)
      readings[k].push(mib(docker(['stats', '--no-stream', '--format', '{{.MemUsage}}', b]).stdout))
    })
  }
  const runs = readings.map(median)
  const rest = Math.round(median(runs))
  const fmt = (x) => `${Math.round(x)} MiB`

  console.log(`| **Download** | **${size.download}** | The ${version} image, compressed (\`docker image ls\`, ${arch}) |`)
  console.log(`| **On disk** | ${size.disk} | The same image unpacked, with ffmpeg, ffprobe and alass inside |`)
  console.log(`| **Memory at rest** | **${rest} MiB** | A fresh ${version} container, idle for ${idle === 120 ? 'two minutes' : `${idle} s`} (\`docker stats\`, the median of two runs) |`)
  const day = new Date().toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' })
  console.log(`Measured on ${day}. Memory at rest in the two runs: ${runs.map(fmt).join(' and ')} (readings ${readings.map((r) => r.map((x) => x.toFixed(1)).join(', ')).join('; ')}).`)
}

if (process.argv[1] && import.meta.url.endsWith(process.argv[1].replace(/\\/g, '/').split('/').pop())) {
  main().catch((e) => {
    console.error(`by-the-numbers: ${e.message}`)
    process.exit(1)
  })
}
