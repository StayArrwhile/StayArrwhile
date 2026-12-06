#!/usr/bin/env node
// The release image's security checks (field notes F27, v0.4.0), run on
// GitHub's runners by the Release workflow (tools/release/build.ps1) on
// every release and rehearsal: on the candidate before the tag, and on the
// published image after it. Each writes its JSON into --out, for
// tools/secreport:
//
//   trivy-image.json   Trivy: the image's packages and files (vulnerabilities, secrets)
//   sbom-image.cdx.json, sbom-binary.cdx.json
//                      Syft: CycloneDX SBOMs of the image and of the binary
//   zap.json           OWASP ZAP baseline against the running app
//   egress.json        the egress test (below)
//   checks.json        the image's own checks: SBOMs made, non-root, a
//                      read-only root filesystem with every capability dropped
//
//   node tools/security/image-checks.mjs --image stayarrwhile:v0.4.0 --out <dir> [--repo <path>] [--only trivy,sbom,zap,egress]
//
// Side by side (field notes item 79): Trivy, the SBOMs and the running app
// (the egress test, then ZAP against it, on one network) don't depend on
// one another, so each runs in a process of its own (this script with
// --only); one after another they took about 2:49. Each part's output is
// printed when it ends, and their checks are merged into checks.json in the
// usual order.
//
// The egress test runs the image on a Docker network with no way out
// (--internal), with a DNS server that knows one name (the fakes), and
// captures every packet the app sends. Twice: as a new install with nothing
// set up (it must send nothing at all), and with every service pointed at
// the fakes (it may reach only them). A name looked up or an address tried
// that the test didn't give it is a finding.
//
// Every tool is an official image, pinned by digest below (kept current from
// deploy/tool-images.Dockerfile and ci.Dockerfile: tools/ci/image-pins.mjs). Trivy and Syft
// read the image through the Docker socket. Nothing here contacts the
// owner's real services; Trivy fetches its vulnerability database.
import { spawn, spawnSync } from 'node:child_process'
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

export const PINS = {
  trivy: 'aquasec/trivy:0.77.0@sha256:6c905f47039ccead7e05e9c452b9a880e02d5a410d7eb6b70fa71fd9f7f54a36',
  syft: 'anchore/syft:v1.57.2@sha256:e97e20b6e6d1699c60296b66ab337941724f9bd06ac279d893eda89601fc4b2a',
  zap: 'ghcr.io/zaproxy/zaproxy:2.17.0@sha256:9624669db72f54d86c4b46a7064518bd9bf79d8c61a4c31befa9923489f328af',
  coredns: 'coredns/coredns:1.15.0@sha256:0a9d8c8ddf34347eb59aad9a8784f0710de88d6d112726d11d271f9bc6daca26',
  node: 'node:22-alpine@sha256:1314fb30ec37592d5845e5a160d522c0e680972aa534549940b8d73bde88481a',
  alpine: 'alpine:3.22@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f',
}

const here = dirname(fileURLToPath(import.meta.url))
const args = process.argv.slice(2)
const opt = (name, dflt) => {
  const i = args.indexOf(name)
  return i >= 0 ? args[i + 1] : dflt
}
const image = opt('--image')
const out = resolve(opt('--out', 'security'))
const repo = resolve(opt('--repo', join(here, '..', '..')))
const only = (opt('--only', 'trivy,sbom,zap,egress') ?? '').split(',')
const fixtureNow = '2026-11-20T10:58:00Z'
// The parts run at once: the process id keeps their names apart.
const stamp = Date.now().toString(36) + process.pid.toString(36)
const net = `stayarr-sec-${stamp}`

if (!image) {
  console.error('image-checks: --image is required')
  process.exit(2)
}
mkdirSync(out, { recursive: true })
const checksFile = opt('--checks', 'checks.json')

const parts = [['trivy'], ['sbom'], ['egress', 'zap']].map((g) => g.filter((x) => only.includes(x))).filter((g) => g.length)
if (parts.length > 1) {
  const t0 = Date.now()
  const took = () => {
    const s = Math.round((Date.now() - t0) / 1000)
    return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
  }
  console.log(`image checks: ${parts.map((g) => g.join(' and ')).join(', ')}, side by side`)
  const runs = await Promise.all(
    parts.map(
      (g) =>
        new Promise((done) => {
          const file = `checks-${g.join('-')}.json`
          const child = spawn(
            process.execPath,
            [fileURLToPath(import.meta.url), '--image', image, '--out', out, '--repo', repo, '--only', g.join(','), '--checks', file],
            { stdio: ['ignore', 'pipe', 'pipe'] },
          )
          let text = ''
          child.stdout.on('data', (d) => (text += d))
          child.stderr.on('data', (d) => (text += d))
          child.on('close', (code) => {
            console.log(`\n=== ${g.join(' and ')}: ${code === 0 ? 'done' : `failed (exit ${code})`} at ${took()}`)
            process.stdout.write(text)
            done({ code, file })
          })
        }),
    ),
  )
  const merged = []
  for (const r of runs) {
    const f = join(out, r.file)
    if (existsSync(f)) {
      merged.push(...JSON.parse(readFileSync(f, 'utf8')))
      rmSync(f)
    }
  }
  writeFileSync(join(out, checksFile), JSON.stringify(merged, null, 2) + '\n')
  const failed = runs.filter((r) => r.code !== 0).length
  console.log(`\nimage checks: ${failed ? `${failed} of ${runs.length} parts failed` : 'every part ran'} (${took()})`)
  process.exit(failed ? 1 : 0)
}

function docker(cmdArgs, { allowFail = false, quiet = false } = {}) {
  const r = spawnSync('docker', cmdArgs, { encoding: 'utf8', maxBuffer: 256 * 1024 * 1024 })
  if (r.status !== 0 && !allowFail) {
    throw new Error(`docker ${cmdArgs.slice(0, 3).join(' ')} … failed (${r.status}):\n${(r.stderr || r.stdout).slice(-2000)}`)
  }
  if (!quiet && r.status !== 0) console.log(`  (docker ${cmdArgs[0]} exited ${r.status})`)
  return r
}
const sock = ['-v', '/var/run/docker.sock:/var/run/docker.sock']
const outMount = ['-v', `${out}:/out`]

const checks = []
const created = { containers: [], networks: [], volumes: [], images: [] }
function cleanup() {
  for (const c of created.containers.reverse()) docker(['rm', '-f', '-v', c], { allowFail: true, quiet: true })
  for (const n of created.networks) docker(['network', 'rm', n], { allowFail: true, quiet: true })
  for (const v of created.volumes) docker(['volume', 'rm', v], { allowFail: true, quiet: true })
  for (const i of created.images) docker(['image', 'rm', i], { allowFail: true, quiet: true })
}
process.on('exit', cleanup)
for (const sig of ['SIGINT', 'SIGTERM']) process.on(sig, () => process.exit(130))

function step(title) {
  console.log(`\n--> ${title}`)
}

// --- Trivy: the image -----------------------------------------------------------
if (only.includes('trivy')) {
  step(`Trivy: ${image}`)
  docker([
    'run', '--rm', ...sock, ...outMount, '-v', 'stayarr-trivy-cache:/root/.cache/trivy', PINS.trivy,
    'image', '--quiet', '--scanners', 'vuln,secret', '--format', 'json', '--output', '/out/trivy-image.json', image,
  ])
  console.log('  wrote trivy-image.json')
}

// --- Syft: SBOMs ------------------------------------------------------------------
if (only.includes('sbom')) {
  step(`Syft: CycloneDX SBOMs of ${image} and its binary`)
  docker(['run', '--rm', ...sock, ...outMount, PINS.syft, 'scan', `docker:${image}`, '-q', '-o', 'cyclonedx-json=/out/sbom-image.cdx.json'])
  const box = `stayarr-sec-bin-${stamp}`
  docker(['create', '--name', box, image])
  created.containers.push(box)
  mkdirSync(join(out, 'bin'), { recursive: true })
  docker(['cp', `${box}:/usr/local/bin/stayarrwhile`, join(out, 'bin', 'stayarrwhile')])
  docker(['run', '--rm', ...outMount, PINS.syft, 'scan', 'file:/out/bin/stayarrwhile', '-q', '-o', 'cyclonedx-json=/out/sbom-binary.cdx.json'])
  for (const [file, what] of [
    ['sbom-image.cdx.json', 'the image'],
    ['sbom-binary.cdx.json', 'the binary'],
  ]) {
    let n = 0
    try {
      n = (JSON.parse(readFileSync(join(out, file), 'utf8')).components ?? []).length
    } catch {
      n = 0
    }
    checks.push({ name: `SBOM (CycloneDX) of ${what}`, ok: n > 0, detail: `${file}: ${n} components` })
    console.log(`  ${file}: ${n} components`)
  }
}

// --- the running app: ZAP and the egress test ----------------------------------------
if (only.includes('zap') || only.includes('egress')) {
  // A network with no way out, and fixed addresses on it.
  const octet = 16 + Math.floor(Math.random() * 200)
  const subnet = `10.231.${octet}.0/24`
  const ip = (n) => `10.231.${octet}.${n}`
  const IP = { dns: ip(2), fakes: ip(3), zap: ip(6) }
  // The egress test's two parts run at once (item 79), each app with its own
  // address, name and capture, and the driver that sets it up.
  const slots = {
    defaults: { app: ip(4), name: 'app', driver: ip(5) },
    fakes: { app: ip(7), name: 'app2', driver: ip(8) },
  }
  docker(['network', 'create', '--internal', '--subnet', subnet, net])
  created.networks.push(net)

  // DNS that knows one name: the fakes. Every other name is NXDOMAIN, and logged.
  const dnsDir = join(out, 'dns')
  mkdirSync(dnsDir, { recursive: true })
  writeFileSync(join(dnsDir, 'Corefile'), '. {\n    log\n    hosts /etc/coredns/hosts\n}\n')
  writeFileSync(join(dnsDir, 'hosts'), `${IP.fakes} fakes\n${slots.defaults.app} app\n${slots.fakes.app} app2\n`)
  writeFileSync(join(dnsDir, 'resolv.conf'), `nameserver ${IP.dns}\noptions ndots:0 timeout:1 attempts:1\n`)
  const dns = `stayarr-sec-dns-${stamp}`
  docker(['run', '-d', '--name', dns, '--network', net, '--ip', IP.dns, '-v', `${dnsDir}:/etc/coredns:ro`, PINS.coredns, '-conf', '/etc/coredns/Corefile'])
  created.containers.push(dns)

  // The fakes, from the same image (the binary has the fakes command).
  const fk = `stayarr-sec-fakes-${stamp}`
  docker([
    'run', '-d', '--name', fk, '--network', net, '--ip', IP.fakes, '--network-alias', 'fakes',
    '-v', `${join(repo, 'testdata')}:/src/testdata:ro`, '-w', '/src', '--entrypoint', '/usr/local/bin/stayarrwhile', image,
    'fakes', '--host', '0.0.0.0', '--step', '0.5', '--downloads', '/tmp/downloads', '--now', fixtureNow,
  ])
  created.containers.push(fk)

  // A capture image: Alpine with tcpdump.
  const probeImage = `stayarr-sec-probe:${stamp}`
  const probeBuild = spawnSync('docker', ['build', '-q', '-t', probeImage, '-'], {
    input: `FROM ${PINS.alpine}\nRUN apk add --no-cache tcpdump\nENTRYPOINT ["tcpdump"]\n`,
    encoding: 'utf8',
  })
  if (probeBuild.status !== 0) throw new Error(`building the capture image failed:\n${probeBuild.stderr}`)
  created.images.push(probeImage)

  const fakeEnv = [
    `STAYARR_TMDB_URL=http://fakes:7701/3`, `STAYARR_TMDB_IMAGE_URL=http://fakes:7702`,
    `STAYARR_PLEX_TV_URL=http://fakes:7721`, `STAYARR_PLEX_DISCOVER_URL=http://fakes:7721`,
    `STAYARR_PLEX_AUTH_URL=http://fakes:7721/auth`, `STAYARR_PLEX_WEB_URL=http://fakes:7721/web`,
    `STAYARR_OPENSUBTITLES_URL=http://fakes:7723/api/v1`, `STAYARR_MUSICBRAINZ_URL=http://fakes:7727`,
    `STAYARR_COVERART_URL=http://fakes:7728`,
  ].flatMap((e) => ['-e', e])

  const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
  /** docker, without blocking: the two parts' drivers and ZAP run at once. */
  function dockerAsync(cmdArgs) {
    return new Promise((done) => {
      const child = spawn('docker', cmdArgs, { stdio: ['ignore', 'pipe', 'pipe'] })
      let stdout = ''
      let stderr = ''
      child.stdout.on('data', (d) => (stdout += d))
      child.stderr.on('data', (d) => (stderr += d))
      child.on('close', (status) => done({ status, stdout, stderr }))
    })
  }
  // Each part prints its lines as one block when it ends, so the two don't interleave.
  const say = (lines, text) => lines.push(text)

  /** What one app tried, from its capture: kind|name → { kind, name, allowed, count }. */
  function tally() {
    const attempts = new Map()
    attempts.note = (kind, name, allowed) => {
      const key = `${kind}|${name}`
      const a = attempts.get(key) ?? { kind, name, allowed, count: 0 }
      a.count++
      attempts.set(key, a)
    }
    return attempts
  }

  /** One run of the app on the network, with a capture and the driver. Returns the containers' names. */
  async function runApp(phase, extra, lines) {
    const slot = slots[phase]
    // The capture owns the network (the app's address and name) and starts
    // first, so it sees the app's very first packet: every one that opens a
    // connection (TCP SYN) or is UDP. The app joins its network.
    const probe = `stayarr-sec-probe-${phase}-${stamp}`
    docker([
      'run', '-d', '--name', probe, '--network', net, '--ip', slot.app, '--network-alias', slot.name,
      '--cap-add', 'NET_RAW', '--cap-add', 'NET_ADMIN', probeImage,
      '-n', '-l', '-i', 'any', '-tt', '(tcp[tcpflags] & (tcp-syn|tcp-ack)) == tcp-syn or udp',
    ])
    created.containers.push(probe)
    for (let i = 0; i < 50 && !/listening on/.test(docker(['logs', probe], { allowFail: true, quiet: true }).stderr); i++) await sleep(200)
    const app = `stayarr-sec-app-${phase}-${stamp}`
    docker([
      'run', '-d', '--name', app, '--network', `container:${probe}`,
      '-v', `${join(dnsDir, 'resolv.conf')}:/etc/resolv.conf:ro`,
      // The release configuration: no dev mode, no fake clock.
      '-e', 'STAYARR_LOG_LEVEL=info',
      ...extra, image,
    ])
    created.containers.push(app)
    const driver = await dockerAsync([
      'run', '--rm', '--network', net, '--ip', slot.driver, '-e', `APP_URL=http://${slot.name}:6262`, '-v', `${here}:/drv:ro`, PINS.node, 'node', '/drv/egress-driver.mjs', phase,
    ])
    say(lines, driver.stdout.replace(/^/gm, '  ').trimEnd())
    if (driver.status !== 0) {
      const state = docker(['inspect', '-f', '{{.State.Status}} (exit {{.State.ExitCode}})', app], { allowFail: true, quiet: true }).stdout.trim()
      const logs = docker(['logs', '--tail', '40', app], { allowFail: true, quiet: true })
      throw new Error(`the egress driver failed (${phase}):\n${driver.stderr}\nThe app is ${state}; its last lines:\n${logs.stdout}${logs.stderr}`)
    }
    return { app, probe }
  }

  function readCapture(probe, phase, attempts) {
    const slot = slots[phase]
    const lines = docker(['logs', probe], { allowFail: true, quiet: true })
    const text = `${lines.stdout}\n${lines.stderr}`
    writeFileSync(join(out, `${probe}.log`), text)
    for (const line of text.split('\n')) {
      // 1764240000.123456 eth0  Out IP 10.231.9.4.43210 > 10.231.9.3.7701: Flags [S], …
      const m = / IP6? (\S+?)\.(\d+) > (\S+?)\.(\d+): (.*)$/.exec(line)
      if (!m) continue
      const [, src, , dst, dport, rest] = m
      if (src !== slot.app && !src.startsWith('127.')) continue // not sent by the app
      if (dst.startsWith('127.') || dst === slot.app) continue // the app talking to itself (its health check)
      const q = /\b(?:A|AAAA|SRV|TXT|MX|PTR|CNAME|ANY|HTTPS|SVCB)\? (\S+?)\.? \(/.exec(rest)
      if (dport === '53' && dst === IP.dns) {
        if (q) attempts.note('dns', q[1], q[1] === 'fakes' || q[1] === slot.name)
        continue
      }
      attempts.note('connect', `${dst}:${dport}`, dst === IP.fakes)
    }
  }

  if (only.includes('egress')) {
    // 1. A new install, nothing set up, as hardened as it should run: a
    // read-only root filesystem and no capabilities. ZAP scans it too.
    const partOne = async () => {
      const lines = ['', '--> Egress, part 1: a new install with nothing set up (read-only root, no capabilities)']
      const attempts = tally()
      const one = await runApp('defaults', ['--read-only', '--cap-drop', 'ALL', '--security-opt', 'no-new-privileges', '--tmpfs', '/tmp', '-v', '/config', '-v', '/media'], lines)
      const uid = docker(['exec', one.app, 'id', '-u'], { allowFail: true }).stdout.trim()
      checks.push({ name: 'The app runs as a non-root user', ok: uid !== '' && uid !== '0', detail: `uid ${uid || 'unknown'}` })
      const running = docker(['inspect', '-f', '{{.State.Running}}', one.app], { allowFail: true }).stdout.trim()
      checks.push({ name: 'It runs with a read-only root filesystem and every capability dropped', ok: running === 'true', detail: running === 'true' ? 'set up, ran every job' : 'it stopped' })
      if (only.includes('zap')) await runZAP(lines)
      readCapture(one.probe, 'defaults', attempts)
      const quiet = attempts.size === 0
      checks.push({ name: 'A new install contacts nothing at all', ok: quiet, detail: quiet ? 'no name looked up, no connection tried' : `${attempts.size} kinds of attempt (see egress.json)` })
      for (const c of [one.probe, one.app]) docker(['rm', '-f', '-v', c], { allowFail: true, quiet: true })
      console.log(lines.join('\n'))
      return attempts
    }
    // 2. Every service pointed at the fakes, beside part 1.
    const partTwo = async () => {
      const lines = ['', '--> Egress, part 2: every service pointed at the fakes']
      const attempts = tally()
      const two = await runApp('fakes', fakeEnv, lines)
      readCapture(two.probe, 'fakes', attempts)
      console.log(lines.join('\n'))
      if (![...attempts.values()].some((a) => a.kind === 'connect' && a.allowed)) {
        throw new Error('In part 2 the app never reached the fakes: the capture saw nothing, so it proves nothing.')
      }
      return attempts
    }
    const parts = await Promise.all([partOne(), partTwo()])
    const all = tally()
    for (const part of parts) {
      for (const a of part.values()) {
        const key = `${a.kind}|${a.name}`
        const had = all.get(key)
        if (had) had.count += a.count
        else all.set(key, { ...a })
      }
    }
    writeFileSync(join(out, 'egress.json'), JSON.stringify({ configured: ['fakes'], attempts: [...all.values()] }, null, 2) + '\n')
    const bad = [...all.values()].filter((a) => !a.allowed)
    console.log(`  ${all.size} kinds of packet the apps sent; ${bad.length} not to the fakes`)
    for (const a of bad) console.log(`  ✕ ${a.kind} ${a.name} (${a.count}×)`)
  } else if (only.includes('zap')) {
    const lines = []
    await runApp('defaults', [], lines)
    await runZAP(lines)
    console.log(lines.join('\n'))
  }

  async function runZAP(lines) {
    say(lines, '\n--> OWASP ZAP baseline against the running app')
    const zapDir = join(out, 'zap')
    mkdirSync(zapDir, { recursive: true })
    // -I: warnings don't change its exit code; tools/secreport judges the report.
    const r = await dockerAsync([
      'run', '--rm', '--network', net, '--ip', IP.zap, '-v', `${zapDir}:/zap/wrk:rw`, '-u', 'root', PINS.zap, 'zap-baseline.py', '-t', `http://${slots.defaults.name}:6262/`, '-m', '1', '-J', 'zap.json', '-I',
    ])
    if (!existsSync(join(zapDir, 'zap.json'))) throw new Error(`ZAP wrote no report (exit ${r.status}):\n${(r.stdout + r.stderr).slice(-2000)}`)
    writeFileSync(join(out, 'zap.json'), readFileSync(join(zapDir, 'zap.json')))
    say(lines, '  wrote zap.json')
  }
}

writeFileSync(join(out, checksFile), JSON.stringify(checks, null, 2) + '\n')
for (const c of checks) console.log(`  ${c.ok ? '● passed' : '✕ failed'}  ${c.name} (${c.detail})`)
