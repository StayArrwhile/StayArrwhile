// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// The release command's own tests (tools/release/release.test.ps1): the
// private folder, the version written everywhere it is named, CI's and the
// Nightly's verdicts from a stand-in for gh, and the draft. The release runs
// on Windows (its paths are Windows paths), so these run where Windows
// PowerShell is: the pre-flight on the release PC.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { KEYLESS_IDENTITY } from './publish-images.mjs'

const windows = process.platform === 'win32'
const file = (p) => fileURLToPath(new URL(`../../${p}`, import.meta.url))

test('the release command: private folder, version, verdicts, draft (release.test.ps1)', { skip: !windows && 'Windows only' }, () => {
  const r = spawnSync('powershell', ['-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', file('tools/release/release.test.ps1')], { encoding: 'utf8' })
  assert.equal(r.status, 0, r.stdout + r.stderr)
  assert.match(r.stdout, /release tools: all passed/)
})

test('the release refuses without CI and the Nightly green, and has no way round it', () => {
  const release = readFileSync(file('tools/release.ps1'), 'utf8')
  // No switch skips CI.
  assert.doesNotMatch(release, /\[switch\]\$Skip(Ci|Nightly|Preflight)\b/)
  assert.match(release, /if \(\$ciWhy\) \{ Stop-Release \$ciWhy /)
  assert.match(release, /if \(-not \$nightly\.RunId\) \{ Stop-Release \$nightly\.Why /)
  // Only a rehearsal reports instead, and a rehearsal pushes nothing and makes no release.
  assert.match(release, /if \(\$Rehearse\) \{\s+foreach \(\$why in @\(\$ciWhy, \$nightly\.Why\)/)
  const push = release.indexOf('git -C $repo push $Remote')
  const create = release.indexOf('$out = Quiet { gh @draft }')
  assert.ok(push > 0 && create > 0)
  assert.match(release.slice(release.lastIndexOf('if ($Rehearse)', push), push), /Publishing to a throwaway registry/)
  assert.match(release.slice(release.lastIndexOf('if ($Rehearse)', create), create), /printed, not made/)
  // The candidate is tested before the tag is pushed.
  assert.ok(release.indexOf("Passed 'The candidate passed every check") < push)
})

test('the image check people are shown names the same signer as the publish', () => {
  // tools/ci/publish-images.mjs's KEYLESS_IDENTITY: images.yml on main or a release tag.
  const github = readFileSync(file('tools/release/github.ps1'), 'utf8')
  assert.equal(/^\$script:KeylessIdentity = '([^']+)'$/m.exec(github)?.[1], KEYLESS_IDENTITY)
  assert.match(github, /--certificate-identity-regexp '" \+ \$script:KeylessIdentity \+ "'/)
  assert.ok(readFileSync(file('docs/releasing.md'), 'utf8').includes(`--certificate-identity-regexp '${KEYLESS_IDENTITY}'`), 'docs/releasing.md')
})

test("whether the tag was pushed is the remote's answer, whatever git push said", () => {
  // Windows PowerShell can turn git's stderr into an error after the tag
  // landed: then "Nothing was published" was printed and the tag deleted here.
  const release = readFileSync(file('tools/release.ps1'), 'utf8').replaceAll('\r\n', '\n')
  const push = release.slice(release.indexOf('git -C $repo push $Remote'))
  assert.match(push, /^git -C \$repo push \$Remote "refs\/tags\/\$tag" \}\n\s+\$state = Get-RemoteTagState \$tag \$head\n\s+\$created\.TagPushed = \(\$state -ne 'no'\)/)
  assert.match(release, /\$null = Quiet \{ git -C \$repo push \$Remote/, 'the push itself never throws')
  assert.doesNotMatch(release, /Check \(\$LASTEXITCODE -eq 0\) "Pushed the tag/)
})

test('scripts run with powershell -File get lists as one comma-separated argument, and the PowerShell is plain ASCII', () => {
  // powershell -File binds a list's second item to the next parameter: the
  // rehearsal's second registry landed in build-bundle's -Arch.
  const release = readFileSync(file('tools/release.ps1'), 'utf8')
  assert.match(release, /-Registries \(\$registries -join ','\)/)
  assert.match(readFileSync(file('deploy/windows/build-bundle.ps1'), 'utf8'), /\$Registries \| ForEach-Object \{ "\$_" -split ',' \}/)
  // Windows PowerShell reads a file without a byte-order mark in the system's
  // code page, so anything but ASCII prints garbled.
  for (const f of ['tools/release.ps1', 'tools/release/common.ps1', 'tools/release/github.ps1', 'tools/release/checks.ps1', 'tools/release/prepare.ps1', 'deploy/windows/build-bundle.ps1']) {
    const text = readFileSync(file(f), 'utf8')
    assert.ok(!/[^\x00-\x7f]/.test(text), `${f} has a character that isn't ASCII`)
  }
})

test("a function whose result is used doesn't return a program's output with it", () => {
  // A program's output inside a PowerShell function becomes part of its
  // result: Invoke-SecurityChecks returned image-checks' lines with its folder.
  for (const f of ['tools/release/checks.ps1', 'tools/release/github.ps1']) {
    const lines = readFileSync(file(f), 'utf8').split('\n')
    lines.forEach((l, i) => {
      if (!/^\s*& (node|go|docker|gh)\b/.test(l)) return
      let whole = l
      for (let j = i; /`\s*$/.test(lines[j]) && j + 1 < lines.length; j++) whole += lines[j + 1]
      assert.match(whole, /\| Out-(Host|Null)\s*$/, `${f}:${i + 1}: send a program's output to Out-Host (or assign it)`)
    })
  }
})

test("the release's gitleaks reads the commit's own .gitleaks.toml", () => {
  // Its clone has no files checked out: without --config, gitleaks fell back to
  // its defaults and flagged the tests' invented values the file allows.
  const checks = readFileSync(file('tools/release/checks.ps1'), 'utf8')
  assert.match(checks, /git -C \$repo show "\$\{commit\}:\.gitleaks\.toml"/)
  assert.match(checks, /\$script:gitleaksImage git \/repo @glConfig --log-opts=/)
  assert.match(readFileSync(file('.gitleaks.toml'), 'utf8'), /^\[\[allowlists\]\]$/m)
})
