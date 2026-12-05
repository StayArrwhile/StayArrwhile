// The personal-details guard on push (field notes F35, item 2): the
// owner's details, learnt as the release's privacy check learns them
// (Get-OwnerDetails in tools/security/bundle-pii.ps1; keep the two in step),
// and a scan of what a push is about to send.
//
// Nothing here is ever printed or written: a hit names the commit, the file,
// the line and which kind of detail, never the value.
import { execFileSync } from 'node:child_process'
import { existsSync, readFileSync } from 'node:fs'
import { networkInterfaces, userInfo } from 'node:os'
import { dirname, join } from 'node:path'

// Share parts too generic to mean anything on their own (bundle-pii.ps1).
const GENERIC = new Set(['nas', 'share', 'media', 'data', 'server', 'public', 'video', 'videos', 'movies', 'tv', 'music', 'plex', 'home', 'storage', 'files', 'localhost'])
const ZEROS = /^0+$/

function git(cwd, args, opts = {}) {
  return execFileSync('git', args, { cwd, encoding: 'utf8', maxBuffer: 256 * 1024 * 1024, stdio: ['ignore', 'pipe', 'pipe'], ...opts })
}

/** The main checkout (where .dev\ lives), also from a linked worktree. */
export function mainRoot(cwd) {
  return dirname(git(cwd, ['rev-parse', '--path-format=absolute', '--git-common-dir']).trim())
}

/** This PC's home-network addresses (10.x and 192.168.x; Docker's, WSL's and loopback left out). */
export function lanAddresses() {
  const out = []
  for (const [name, addrs] of Object.entries(networkInterfaces())) {
    if (/vEthernet|WSL|Docker|Loopback|^lo$|^docker|^br-|^veth/i.test(name)) continue
    for (const a of addrs ?? []) {
      if (a.family === 'IPv4' && !a.internal && /^(192\.168\.|10\.)/.test(a.address)) out.push(a.address)
    }
  }
  return out
}

// "//server/share/rest", "\\server\share\rest" or "P:/rest": the server, the
// share's name and the path, in both slash styles.
function shareDetails(name) {
  const out = []
  const n = name.replace(/\\/g, '/').trim().replace(/\/+$/, '')
  let m
  if ((m = /^\/\/([^/]+)\/([^/]+)(\/.*)?$/.exec(n))) {
    const [, server, share] = m
    for (const part of [server, share]) {
      if (part.length >= 4 && !GENERIC.has(part.toLowerCase())) out.push({ what: "the media share's server or name", value: part })
    }
    out.push({ what: "the media share's path", value: `//${server}/${share}` })
    out.push({ what: "the media share's path", value: `\\\\${server}\\${share}` })
  } else if (/^[A-Za-z]:(\/.{4,})$/.test(n)) {
    out.push({ what: "the media share's drive path", value: n })
    out.push({ what: "the media share's drive path", value: n.replace(/\//g, '\\') })
  }
  return out
}

/**
 * The owner's details, as Get-OwnerDetails learns them: the user name, the
 * git history's e-mails but the project's own (and noreply ones), this PC's
 * addresses, an install's media share, and each line of the details file.
 */
export function loadOwnerDetails({
  repo,
  extraFile,
  installEnv = process.platform === 'win32' ? 'C:\\StayArrwhile\\.env' : '',
  userName = safeUserName(),
  addresses = lanAddresses(),
}) {
  const list = []
  if (userName && userName.length >= 3) list.push({ what: 'the user name', value: userName })

  let own = ''
  try {
    own = git(repo, ['config', 'user.email']).trim()
  } catch {
    // no identity configured
  }
  let emails = []
  try {
    emails = git(repo, ['log', '--all', '--format=%ae%n%ce']).split('\n')
  } catch {
    // an empty repository
  }
  for (const e of new Set(emails.map((x) => x.trim()).filter(Boolean))) {
    if (e.toLowerCase() === own.toLowerCase() || /noreply/i.test(e) || !e.includes('@')) continue
    list.push({ what: 'an e-mail address from the git history', value: e })
  }

  for (const a of addresses) if (a) list.push({ what: 'an address of this PC', value: a })

  if (installEnv && existsSync(installEnv)) {
    for (const line of readFileSync(installEnv, 'utf8').split(/\r?\n/)) {
      const m = /^\s*STAYARR_MEDIA_(SHARE|NAMES)=(.+)$/.exec(line)
      if (!m) continue
      for (const name of m[2].split('|')) if (name && name !== 'test-volume') list.push(...shareDetails(name))
    }
  }

  if (extraFile && existsSync(extraFile)) {
    for (const line of readFileSync(extraFile, 'utf8').replace(/^\uFEFF/, '').split(/\r?\n/)) {
      const t = line.trim()
      if (!t || t.startsWith('#') || t.length < 3) continue
      list.push({ what: 'a line of .dev\\owner-details.txt', value: t })
      if (/^(\/\/|\\\\|[A-Za-z]:[\\/])/.test(t)) list.push(...shareDetails(t))
    }
  }

  const seen = new Set()
  return list.filter((d) => {
    const k = d.value.toLowerCase()
    if (seen.has(k)) return false
    seen.add(k)
    return true
  })
}

function safeUserName() {
  try {
    return process.env.USERNAME || process.env.USER || userInfo().username
  } catch {
    return ''
  }
}

/**
 * The commits a push sends, from the pre-push hook's stdin
 * ("<local ref> <local sha> <remote ref> <remote sha>" per line): those no
 * remote-tracking branch has yet. Deletions send nothing.
 */
export function outgoingCommits(repo, stdin) {
  const tips = []
  const known = []
  for (const line of stdin.split(/\r?\n/)) {
    const [, localSha, , remoteSha] = line.trim().split(/\s+/)
    if (!localSha || ZEROS.test(localSha)) continue
    tips.push(localSha)
    if (remoteSha && !ZEROS.test(remoteSha)) {
      try {
        git(repo, ['cat-file', '-e', `${remoteSha}^{commit}`])
        known.push(`^${remoteSha}`)
      } catch {
        // not here: someone else pushed it; --remotes covers what we know
      }
    }
  }
  if (!tips.length) return []
  return git(repo, ['rev-list', ...tips, ...known, '--not', '--remotes']).split('\n').filter(Boolean)
}

/**
 * The added lines and file names of one commit, with their new line numbers:
 * [{ file, line, text }] (line 0 for the file's name). A merge shows only
 * what it adds itself (git's dense combined diff).
 */
export function addedLines(repo, commit) {
  const q = ['-c', 'core.quotePath=false']
  const out = []
  // The names first (binary files too, which have no +++ line).
  for (const name of git(repo, [...q, 'show', '--format=', '--name-only', commit]).split('\n')) {
    if (name) out.push({ file: name, line: 0, text: name })
  }
  const diff = git(repo, [...q, 'show', '--format=', '-p', '-U0', '--no-color', '--no-ext-diff', '--no-textconv', commit])
  let file = null
  let header = false
  let parents = 1
  let line = 0
  for (const raw of diff.split('\n')) {
    if (raw.startsWith('diff --git ') || raw.startsWith('diff --cc ') || raw.startsWith('diff --combined ')) {
      file = null
      header = true
      continue
    }
    if (header) {
      if (raw.startsWith('+++ ')) {
        const name = raw.slice(4)
        file = name === '/dev/null' ? null : name.replace(/^"?b\//, '').replace(/"$/, '')
        continue
      }
      if (!raw.startsWith('@@')) continue
    }
    const hunk = /^(@{2,}) .*?\+(\d+)(?:,\d+)? @{2,}/.exec(raw)
    if (hunk) {
      header = false
      parents = hunk[1].length - 1
      line = Number(hunk[2])
      continue
    }
    if (!file || raw.startsWith('\\')) continue
    const prefix = raw.slice(0, parents)
    if (prefix.includes('-')) continue
    if (prefix.includes('+')) {
      out.push({ file, line, text: raw.slice(parents) })
      line++
    } else if (prefix.trim() === '' && raw.length >= parents) {
      line++
    }
  }
  return out
}

/**
 * The hits in a push: [{ commit, file, line, what }], never the value. A
 * file whose name holds a detail is named by its place in the commit's file
 * list instead ("file 3 of `git show --name-only <commit>`"), so its name
 * isn't printed either.
 */
export function scanPush(repo, stdin, details) {
  const needles = details.map((d) => ({ what: d.what, value: d.value.toLowerCase() }))
  const found = (text) => needles.filter((n) => text.toLowerCase().includes(n.value))
  const hits = []
  const seen = new Set()
  const commits = outgoingCommits(repo, stdin)
  for (const commit of commits) {
    const lines = addedLines(repo, commit)
    const names = lines.filter((l) => l.line === 0).map((l) => l.file)
    const shown = (file) => (found(file).length ? `(file ${names.indexOf(file) + 1} of git show --name-only ${commit.slice(0, 7)})` : file)
    for (const { file, line, text } of lines) {
      for (const n of found(text)) {
        const key = `${commit} ${file} ${line} ${n.what}`
        if (seen.has(key)) continue
        seen.add(key)
        hits.push({ commit, file: shown(file), line, what: line === 0 ? `${n.what}, in the file's name` : n.what })
      }
    }
  }
  return { commits: commits.length, hits }
}
