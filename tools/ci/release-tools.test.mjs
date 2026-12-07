// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// The release's own tests: tools/release/release.test.ps1 (the private
// folder, the version written everywhere it is named, the GitHub release's
// text starting with the link to the full notes, CI's, the Nightly's
// and the Release workflow's verdicts from a stand-in for gh, the registry
// read as anyone, the downloaded files' checks and the draft), run with
// whichever PowerShell is here: pwsh on GitHub's runners (Quick), Windows
// PowerShell on the release PC. Skipped where there is none (the CI image).
// Then what the scripts and workflows must keep true.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { KEYLESS_IDENTITY } from './publish-images.mjs'
import { findShell, runPs } from './pwsh.mjs'

const file = (p) => fileURLToPath(new URL(`../../${p}`, import.meta.url))
const read = (p) => readFileSync(file(p), 'utf8').replaceAll('\r\n', '\n')
const shell = findShell()

// The release command and what it dot-sources: everything that runs on the release PC.
const LOCAL = ['tools/release.ps1', 'tools/release/common.ps1', 'tools/release/github.ps1', 'tools/release/assets.ps1', 'tools/release/before-tag.ps1', 'tools/release/prepare.ps1']
// What runs on GitHub's runners.
const RUNNER = ['tools/release/build.ps1', 'tools/release/checks.ps1']

test('the release command: private folder, version, verdicts, files, draft (release.test.ps1)', { skip: !shell && 'no PowerShell here' }, () => {
  const r = runPs(shell, ['-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', file('tools/release/release.test.ps1')])
  assert.equal(r.status, 0, r.stdout + r.stderr)
  assert.match(r.stdout, /release tools: all passed/)
})

test('the release refuses without CI and the Nightly green, and has no way round it', () => {
  const release = read('tools/release.ps1')
  // No switch skips CI.
  assert.doesNotMatch(release, /\[switch\]\$Skip(Ci|Nightly|Preflight|Candidate)\b/)
  assert.match(release, /if \(\$ciWhy\) \{ Stop-Release \$ciWhy /)
  assert.match(release, /if \(-not \$nightly\.RunId\) \{\s+\$fix = [^\n]+\n\s+Stop-Release \$nightly\.Why \$fix/)
  // A Nightly is started only on main's newest commit: never for main's head when the release is an older commit.
  assert.match(release, /\$canStartNightly = \(-not \$Rehearse\) -and \(\$head -eq \(Git-Out rev-parse "\$Remote\/main"\)\)/)
  assert.match(release, /Get-NightlyVerdict \$head -Dispatch:\$canStartNightly /)
  // Only a rehearsal reports instead, and a rehearsal pushes nothing and makes no release.
  assert.match(release, /if \(\$Rehearse\) \{\s+foreach \(\$why in @\(\$ciWhy, \$nightly\.Why\)/)
  const push = release.indexOf('git -C $repo push $Remote')
  const draft = release.indexOf('Publish-Draft $tag $notes $assets')
  assert.ok(push > 0 && draft > 0)
  assert.match(release.slice(release.lastIndexOf('if ($Rehearse)', push), push), /The tag \(a rehearsal: none/)
  assert.match(release.slice(release.lastIndexOf('if ($Rehearse)', draft), draft), /printed, not made/)
  // The candidate passed on GitHub's runners, and its files the privacy check here, before the tag is pushed.
  const candidate = release.indexOf("Invoke-ReleaseRun $head 'main' $tag 'candidate'")
  assert.ok(candidate > 0 && candidate < push)
  assert.ok(release.indexOf("Passed 'The candidate passed every check") < push)
  assert.ok(release.indexOf('Test-ShippedPrivacy $candFiles') < push)
  // Picking up after the tag: the candidate that passed on this commit is required (and its
  // files checked again), never skipped, and none is started after the tag; none: it stops.
  const resume = release.slice(release.indexOf('} elseif ($resume) {'), release.indexOf('} else {', release.indexOf('} elseif ($resume) {')))
  assert.match(resume, /\$candRun = Get-PassedReleaseRun \$head 'main' \$tag 'candidate'\s+if \(-not \$candRun\) \{\s+Stop-Release /)
  assert.doesNotMatch(resume, /Invoke-ReleaseRun|Skipped/)
})

test("the GitHub release's text starts with the link to the full notes: -Prepare, a rehearsal and the release check it", () => {
  // The release page shows only docs/releases/vX.Y.Z/notes.md: without the link,
  // what changes on its own (only the full notes say it) was missing there.
  // Step 1 checks it in every mode (not inside a branch for one), as the commit holds it, before anything is pushed.
  const release = read('tools/release.ps1')
  const call = release.indexOf('\n  Test-NotesLink (& $at "docs/releases/$Version/notes.md") $Version $notesThen\n')
  assert.ok(call > release.indexOf("Step '1. Checks'"), 'tools/release.ps1 checks the link in step 1, for a rehearsal and a release alike')
  assert.ok(call < release.indexOf('    Test-PublishReady $tag\n') && call < release.indexOf('git -C $repo push $Remote'), 'before the tag')
  // -Prepare: before the version commit and the push, so the pull request can't open without it.
  const prepare = read('tools/release/prepare.ps1')
  const check = prepare.indexOf('\n  Test-NotesLink ([IO.File]::ReadAllText((Join-Path $repo "docs/releases/$version/notes.md"))) $version ')
  assert.ok(check > prepare.indexOf('function Invoke-Prepare') && check < prepare.indexOf('Set-ReleaseVersion $repo') && check < prepare.indexOf('git -C $repo push'), '-Prepare checks it before it pushes')
  // And every release's own text from v0.4.5 on, the first with the rule, so a pull request can't go green without it.
  const atLeast = (v, min) => {
    const [a, b] = [v, min].map((x) => x.slice(1).split('.').map(Number))
    const i = a.findIndex((n, j) => n !== b[j])
    return i < 0 || a[i] > b[i]
  }
  const versions = readdirSync(file('docs/releases')).filter((d) => /^v\d+\.\d+\.\d+$/.test(d) && atLeast(d, 'v0.4.5'))
  assert.ok(versions.length > 0, 'docs/releases/v0.4.5 is there')
  for (const v of versions) {
    const url = `https://github.com/StayArrwhile/StayArrwhile/blob/${v}/docs/release-notes-${v.slice(1)}.md`
    const first = read(`docs/releases/${v}/notes.md`).replace(/^\uFEFF/, '').split('\n').find((l) => l.trim())
    assert.ok(first?.includes(`](${url})`), `docs/releases/${v}/notes.md starts with the link to its full notes, ${url}`)
  }
})

test('nothing is built or run on the release PC: GitHub runs it, the PC signs', () => {
  for (const f of LOCAL) {
    // The code, without its comments and help.
    const text = read(f)
      .replace(/<#[\s\S]*?#>/g, '')
      .split('\n')
      .filter((l) => !/^\s*#/.test(l))
      .join('\n')
    // Docker only to say it runs, for the signing step (tools/security/signing.ps1 runs cosign, offline).
    assert.doesNotMatch(text, /\bdocker\s+(?!info\b)[a-z]/, `${f} runs docker`)
    assert.doesNotMatch(text, /publish-images\.mjs|build-bundle\.ps1|image-checks\.mjs|by-the-numbers|go run|pc-lock|preflight\.mjs|E2E_LOCK_HELD/, `${f} builds or tests here`)
  }
  const release = read('tools/release.ps1')
  for (const f of RUNNER) assert.ok(!release.includes(f.replace('tools/', '')), `tools/release.ps1 loads ${f}`)
  // The runners' part does what the PC used to.
  const build = read('tools/release/build.ps1')
  for (const step of ['docker build', 'build-bundle.ps1', 'Test-ReleaseImage', 'Test-FreshInstall', 'Test-Upgrade', 'Invoke-SecurityChecks', 'by-the-numbers.mjs', 'Test-KeylessImage']) {
    assert.ok(build.includes(step), `build.ps1 runs ${step}`)
  }
})

test('release.yml: the runners do the work, read no secret, write nothing; the PC reads what it makes', () => {
  const yml = read('.github/workflows/release.yml')
  assert.match(yml, /^on:\n {2}workflow_dispatch:\n/m)
  assert.doesNotMatch(yml, /secrets\.|: write\b|docker login|id-token/)
  // Each job checks what it may run where (main, the tag, or a rehearsal) before building.
  assert.match(yml, /run: sh tools\/release\/where\.sh candidate/)
  assert.match(yml, /run: sh tools\/release\/where\.sh assets/)
  // The names release.ps1 looks for: the run's title, its jobs, its artifacts.
  // Its name says its inputs too, so a run started with others is never taken for the release's.
  assert.match(yml, /^run-name: Release \$\{\{ inputs\.version \}\}, \$\{\{ inputs\.stage \}\} \(nightly \$\{\{ inputs\.nightly_run \|\| 'none' \}\}, previous \$\{\{ inputs\.previous \|\| 'default' \}\}\)$/m)
  const github = read('tools/release/github.ps1')
  assert.match(github, /return "Release \$version, \$stage \(nightly \$nightly, previous \$previous\)"/)
  assert.match(github, /\$script:ReleaseJobs = @\{ candidate = 'Candidate'; assets = 'Assets' \}/)
  assert.match(yml, /^ {2}candidate:\n {4}name: Candidate$/m)
  assert.match(yml, /^ {2}assets:\n {4}name: Assets$/m)
  const release = read('tools/release.ps1')
  for (const [artifact, wanted] of [
    ['candidate-${{ inputs.version }}', 'Save-RunArtifact $candRun "candidate-$tag"'],
    ['release-${{ inputs.version }}', 'Save-RunArtifact $assetsRun "release-$tag"'],
    ['release-privacy-${{ inputs.version }}', 'Save-RunArtifact $assetsRun "release-privacy-$tag"'],
  ]) {
    assert.ok(yml.includes(`name: ${artifact}\n`), `release.yml uploads ${artifact}`)
    assert.ok(release.includes(wanted), `release.ps1 downloads ${artifact}`)
  }
})

test("whether the tag was pushed is the remote's answer, whatever git push said", () => {
  // Windows PowerShell can turn git's stderr into an error after the tag
  // landed: then "Nothing was published" was printed and the tag deleted here.
  const release = read('tools/release.ps1')
  const push = release.slice(release.indexOf('git -C $repo push $Remote'))
  assert.match(push, /^git -C \$repo push \$Remote "refs\/tags\/\$tag" \}\n\s+\$state = Get-RemoteTagState \$tag \$head\n\s+\$created\.TagPushed = \(\$state -ne 'no'\)/)
  assert.match(release, /\$null = Quiet \{ git -C \$repo push \$Remote/, 'the push itself never throws')
  assert.doesNotMatch(release, /Check \(\$LASTEXITCODE -eq 0\) "Pushed the tag/)
})

test('once the tag is pushed, its files stay, and a draft an earlier run left is finished', () => {
  const release = read('tools/release.ps1')
  const cleanUp = release.slice(release.indexOf('function Clean-Up'), release.indexOf("Say 'Done.'"))
  assert.match(cleanUp, /if \(-not \$released -and -not \$created\.TagPushed\) \{[\s\S]*Remove-Item -Force -LiteralPath \$x/)
  // A tag with no release, or a draft, is picked up; a published release is not.
  assert.match(release, /if \(\$releaseState -eq 'published'\) \{ Stop-Release/)
  const assets = read('tools/release/assets.ps1')
  assert.match(assets, /if \(\$state -eq 'draft'\) \{[\s\S]*gh @edit[\s\S]*gh @upload/)
  assert.match(read('tools/release/github.ps1'), /'release', 'upload', \$tag, '-R', \$script:GhRepo, '--clobber'/)
  assert.doesNotMatch(assets + release, /run the command below by hand/)
})

test('the image check people are shown names the same signer as the publish', () => {
  // tools/ci/publish-images.mjs's KEYLESS_IDENTITY: images.yml on main or a release tag.
  const github = read('tools/release/github.ps1')
  assert.equal(/^\$script:KeylessIdentity = '([^']+)'$/m.exec(github)?.[1], KEYLESS_IDENTITY)
  assert.match(github, /--certificate-identity-regexp '" \+ \$script:KeylessIdentity \+ "'/)
  assert.ok(read('docs/releasing.md').includes(`--certificate-identity-regexp '${KEYLESS_IDENTITY}'`), 'docs/releasing.md')
})

test('scripts run with -File get lists as one comma-separated argument, and the PowerShell is plain ASCII', () => {
  // powershell -File binds a list's second item to the next parameter: the
  // rehearsal's second registry landed in build-bundle's -Arch.
  assert.match(read('tools/release/build.ps1'), /-Registries \(\$registries -join ','\)/)
  assert.match(read('deploy/windows/build-bundle.ps1'), /\$Registries \| ForEach-Object \{ "\$_" -split ',' \}/)
  // Windows PowerShell reads a file without a byte-order mark in the system's
  // code page, so anything but ASCII prints garbled.
  for (const f of [...LOCAL, ...RUNNER, 'deploy/windows/build-bundle.ps1']) {
    assert.ok(!/[^\x00-\x7f]/.test(read(f)), `${f} has a character that isn't ASCII`)
  }
})

test('every program the release runs goes through Quiet, Invoke-Shown or a function that allows its stderr', () => {
  // Windows PowerShell 5.1 turns a program's redirected stderr into errors
  // that $ErrorActionPreference = 'Stop' makes fatal: git push -u stopped
  // -Prepare after the branch had been pushed.
  const program = /^\s*(?:\$\w+\s*=\s*)?&?\s*(?:git|gh|docker|node|go|pwsh|powershell(?:\.exe)?)\s/
  for (const f of [...LOCAL, ...RUNNER]) {
    const lines = read(f).split('\n')
    let help = false
    lines.forEach((l, i) => {
      // Not in a comment, nor in the help block (<# ... #>) with its examples.
      if (/^\s*<#/.test(l)) help = true
      if (help) {
        if (/#>\s*$/.test(l)) help = false
        return
      }
      if (!program.test(l) || /^\s*#/.test(l)) return
      // Inside Quiet { ... } or Invoke-Shown { ... } opened on the line before.
      if (/(Quiet|Invoke-Shown) \{\s*$/.test(lines[i - 1] ?? '')) return
      // Or in a function that allows stderr first: $ErrorActionPreference = 'Continue' after its start.
      let j = i
      while (j > 0 && !/^function /.test(lines[j]) && !/\$ErrorActionPreference = 'Continue'/.test(lines[j])) j--
      assert.ok(/\$ErrorActionPreference = 'Continue'/.test(lines[j]), `${f}:${i + 1} runs a program outside Quiet or Invoke-Shown: ${l.trim()}`)
    })
  }
})

test("a function whose result is used doesn't return a program's output with it", () => {
  // A program's output inside a PowerShell function becomes part of its
  // result: Invoke-SecurityChecks returned image-checks' lines with its folder.
  for (const f of ['tools/release/checks.ps1', 'tools/release/github.ps1', 'tools/release/assets.ps1', 'tools/release/build.ps1']) {
    const lines = read(f).split('\n')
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
  // The file lives in .github/; commits from before the root was tidied have
  // it at the root, so that's read when .github/ has none.
  const checks = read('tools/release/checks.ps1')
  assert.match(checks, /git -C \$repo show "\$\{commit\}:\.github\/\.gitleaks\.toml"/)
  assert.match(checks, /git -C \$repo show "\$\{commit\}:\.gitleaks\.toml"/)
  assert.match(checks, /\$script:gitleaksImage git \/repo @glConfig --log-opts=/)
  assert.match(read('.github/.gitleaks.toml'), /^\[\[allowlists\]\]$/m)
  assert.ok(!existsSync(file('.gitleaks.toml')), 'one .gitleaks.toml, in .github/')
})

test('where.sh lets each stage run only where it belongs', { skip: spawnSync('sh', ['-c', 'true']).status !== 0 && 'no sh here' }, () => {
  const where = (env, job) => spawnSync('sh', [file('tools/release/where.sh'), job], { encoding: 'utf8', env: { ...process.env, NIGHTLY_RUN: '', ...env } })
  const ok = (env, job) => assert.equal(where(env, job).status, 0, `${JSON.stringify(env)} ${job}: ${where(env, job).stdout}`)
  const no = (env, job, why) => {
    const r = where(env, job)
    assert.equal(r.status, 1, `${JSON.stringify(env)} ${job}`)
    assert.match(r.stdout, why)
  }
  ok({ VERSION: 'v0.4.5-rehearsal', STAGE: 'rehearsal', REF: 'refs/heads/work/x' }, 'candidate')
  ok({ VERSION: 'v0.4.5', STAGE: 'candidate', REF: 'refs/heads/main', NIGHTLY_RUN: '123' }, 'candidate')
  ok({ VERSION: 'v0.4.5', STAGE: 'assets', REF: 'refs/tags/v0.4.5', NIGHTLY_RUN: '123' }, 'assets')
  no({ VERSION: 'v0.4.5', STAGE: 'rehearsal', REF: 'refs/heads/work/x' }, 'candidate', /ends in -rehearsal/)
  no({ VERSION: 'v0.4.5', STAGE: 'candidate', REF: 'refs/heads/work/x', NIGHTLY_RUN: '123' }, 'candidate', /runs on main/)
  no({ VERSION: 'v0.4.5', STAGE: 'assets', REF: 'refs/heads/main', NIGHTLY_RUN: '123' }, 'assets', /on its tag, refs\/tags\/v0\.4\.5/)
  no({ VERSION: 'v0.4.5', STAGE: 'candidate', REF: 'refs/heads/main' }, 'candidate', /needs the green Nightly/)
  no({ VERSION: 'v0.4.5-rehearsal', STAGE: 'candidate', REF: 'refs/heads/main', NIGHTLY_RUN: '123' }, 'candidate', /a rehearsal's version/)
  no({ VERSION: 'v0.4.5', STAGE: 'assets', REF: 'refs/tags/v0.4.5', NIGHTLY_RUN: '12; rm' }, 'assets', /a run's number/)
  no({ VERSION: '0.4.5', STAGE: 'rehearsal', REF: 'refs/heads/x' }, 'assets', /isn't a version/)
  // The whole value: a second line can't ride on a good first one.
  no({ VERSION: 'v0.4.5-rehearsal\nx', STAGE: 'rehearsal', REF: 'refs/heads/x' }, 'assets', /one line/)
  ok({ VERSION: 'v0.4.5-rehearsal', STAGE: 'rehearsal', REF: 'refs/heads/x', PREVIOUS: 'v0.4.4' }, 'assets')
  no({ VERSION: 'v0.4.5-rehearsal', STAGE: 'rehearsal', REF: 'refs/heads/x', PREVIOUS: 'v0.4.4\nx' }, 'assets', /one line/)
  no({ VERSION: 'v0.4.5-rehearsal', STAGE: 'rehearsal', REF: 'refs/heads/x', PREVIOUS: '$(id)' }, 'assets', /a release's tag/)
})

test("before the tag, which can't be taken back: Images will publish it, where anyone can read it", () => {
  const release = read('tools/release.ps1')
  const push = release.indexOf('git -C $repo push $Remote')
  const ready = release.indexOf('    Test-PublishReady $tag\n')
  assert.ok(ready > 0 && ready < push, 'Test-PublishReady runs before the push')
  assert.match(release.slice(release.lastIndexOf('if (', ready), ready), /if \(-not \$Rehearse -and -not \$resume\) \{/)
  assert.match(read('tools/release/before-tag.ps1'), /gh variable get PUBLISH_IMAGES/)
  // Picking up after main moved on: at the tag's own commit, if main holds it; its files read from that commit.
  assert.match(release, /merge-base --is-ancestor \$remoteTag\.Commit "\$Remote\/main"/)
  assert.match(release, /\$head = \$remoteTag\.Commit/)
  assert.match(release, /\$at = \{ param\(\$path\) Read-GitText \$head \$path \}/)
  assert.doesNotMatch(release, /\$Previous\.\.HEAD|Get-Content \(Join-Path \$repo 'Makefile'\)/)
  // The draft's notes are the commit's bytes: never through the console, whose code page (850) broke "e acute".
  assert.match(release, /\$notesBytes = Read-GitBlob \$head "docs\/releases\/\$Version\/notes\.md"[\s\S]{0,200}\[IO\.File\]::WriteAllBytes\(\$notes, \$notesBytes\)/)
  assert.doesNotMatch(release, /git -C \$repo show/)
  const common = read('tools/release/common.ps1')
  const blob = common.slice(common.indexOf('function Read-GitBlob'), common.indexOf('function Read-GitText'))
  assert.match(blob, /RedirectStandardOutput = \$true[\s\S]*StandardOutput\.BaseStream\.CopyTo/)
  // And Docker Hub's sign-in is checked before the tag, by its secrets' names.
  assert.match(read('tools/release/before-tag.ps1'), /'secret', 'list', '-R', \$script:GhRepo, '--json', 'name'/)
})

test("Windows PowerShell 5.1 runs the installer's, the release's and the privacy check's tests in CI", () => {
  const ci = read('.github/workflows/ci.yml')
  const job = ci.slice(ci.indexOf('\n  full-windows:'), ci.indexOf('\n  full-part:'))
  assert.match(job, /runs-on: windows-latest/)
  assert.ok(job.includes('shell: powershell\n        run: .\\tools\\ci\\windows-powershell.ps1'), 'Windows PowerShell 5.1 (shell: powershell) runs tools/ci/windows-powershell.ps1')
  assert.match(ci, /needs: \[quick, quick-pc, changes, full-base, full-part, full-windows\]/)
  const script = read('tools/ci/windows-powershell.ps1')
  for (const t of ['deploy/windows/image-source.test.ps1', 'deploy/windows/compose-settings.test.ps1', 'tools/release/release.test.ps1', 'tools/security/bundle-pii.test.ps1']) {
    assert.ok(script.includes(`'${t}'`), t)
  }
  assert.match(script, /Parser\]::ParseFile/)
})

test("a documentation-only tip: the release reads CI's own account of it, and CI's own classifier", () => {
  // ci.yml's Full verdict runs "Documentation only?" for a documentation-only
  // change and skips it otherwise: the release command reads that step by name.
  const ci = read('.github/workflows/ci.yml')
  const split = ci.slice(ci.indexOf('\n  full-split:'))
  assert.match(split, /- name: Documentation only\?\n\s+if: runner\.environment == 'github-hosted' && needs\.changes\.outputs\.docs_only == 'true'\n/)
  assert.match(split, /- name: Every part passed\?\n\s+if: runner\.environment == 'github-hosted' && needs\.changes\.outputs\.docs_only != 'true'\n/)
  const github = read('tools/release/github.ps1')
  assert.match(github, /"\$\(\$_\.name\)" -eq 'Full \(in parts\)'/)
  assert.match(github, /"\$\(\$_\.name\)" -eq 'Documentation only\?'/)
  // What changed since the last Full is judged by tools/ci/changes.mjs as that commit holds it, called as CI calls it.
  assert.match(github, /Read-GitBlob \$base 'tools\/ci\/changes\.mjs'/)
  assert.match(github, /node \$js --event push --base \$base --head \$head/)
  assert.match(read('tools/ci/changes.mjs'), /writeFileSync\(process\.env\.GITHUB_OUTPUT, `docs_only=\$\{docsOnly\}\\n`/)
})
