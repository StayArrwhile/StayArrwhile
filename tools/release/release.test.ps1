<#
  The release command's own tests (tools\release\*.ps1), with a stand-in for
  gh: nothing reaches GitHub, Docker or a registry. Run by
  tools/ci/release-tools.test.mjs (node --test, in Quick), or by itself:
    powershell -ExecutionPolicy Bypass -File tools\release\release.test.ps1
#>
$ErrorActionPreference = 'Stop'
$here = $PSScriptRoot
$repo = (Resolve-Path (Join-Path $here '..\..')).Path
$stamp = 'test'
$Version = 'v9.9.9'
$Remote = 'origin'
. (Join-Path $here 'common.ps1')
. (Join-Path $here 'github.ps1')
. (Join-Path $here 'prepare.ps1')

$script:failures = 0
function Expect([bool]$ok, [string]$what) {
  if ($ok) { Write-Host "  ok   $what" } else { Write-Host "  FAIL $what"; $script:failures++ }
}
function Expect-Throw([scriptblock]$block, [string]$pattern, [string]$what) {
  try { & $block; Expect $false "$what (it didn't stop)" } catch { Expect ($_.Exception.Message -match $pattern) "$what ($($_.Exception.Message.Split("`n")[0]))" }
}
# Quiet output from Passed/Say during the tests.
function Passed([string]$text) { $script:passed.Add($text) }
function Say([string]$text) { }
function Start-Sleep { }

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("stayarr-release-test-" + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
  # --- the private folder ----------------------------------------------------------
  Write-Host 'The private folder'
  $main = Join-Path $tmp 'main'
  $priv = Join-Path $tmp 'private'
  New-Item -ItemType Directory -Force -Path (Join-Path $main '.dev'), $priv | Out-Null
  $saved = $env:STAYARR_PRIVATE_DIR
  try {
    $env:STAYARR_PRIVATE_DIR = ''
    Expect-Throw { Resolve-PrivateDir '' $main } 'hasn''t said where' 'none named: it stops in plain words'
    Expect ((Resolve-PrivateDir $priv $main) -eq (Resolve-Path $priv).Path) '-PrivateDir names it'
    $env:STAYARR_PRIVATE_DIR = $priv
    Expect ((Resolve-PrivateDir '' $main) -eq (Resolve-Path $priv).Path) 'STAYARR_PRIVATE_DIR names it'
    $env:STAYARR_PRIVATE_DIR = ''
    [IO.File]::WriteAllText((Join-Path $main '.dev\private-dir.txt'), "# the release's private folder`n$priv`n")
    Expect ((Resolve-PrivateDir '' $main) -eq (Resolve-Path $priv).Path) '.dev\private-dir.txt names it (comments skipped)'
    Expect-Throw { Resolve-PrivateDir (Join-Path $tmp 'nowhere') $main } "doesn't exist" 'a folder that isn''t there stops it'
  } finally { $env:STAYARR_PRIVATE_DIR = $saved }

  # --- the version, everywhere it is named --------------------------------------------
  Write-Host 'The version'
  $copy = Join-Path $tmp 'copy'
  foreach ($f in @('Makefile', 'deploy\Dockerfile', 'internal\api\openapi.yaml', '.github\ISSUE_TEMPLATE\bug.yml', 'deploy\windows\README.md')) {
    $to = Join-Path $copy $f
    New-Item -ItemType Directory -Force -Path (Split-Path $to) | Out-Null
    Copy-Item (Join-Path $repo $f) $to
  }
  $before = [regex]::Match([IO.File]::ReadAllText((Join-Path $copy 'Makefile')), '(?m)^RELEASE\s*:=\s*(v\d+\.\d+\.\d+)').Groups[1].Value
  $changed = Set-ReleaseVersion $copy 'v9.9.9' $before
  Expect ($changed.Count -eq 5) "every file that names the version changed ($($changed -join ', '))"
  Expect ([IO.File]::ReadAllText((Join-Path $copy 'Makefile')) -match '(?m)^RELEASE\s*:=\s*v9\.9\.9\s*$') 'the Makefile'
  $df = [IO.File]::ReadAllText((Join-Path $copy 'deploy\Dockerfile'))
  Expect (([regex]::Matches($df, '(?m)^ARG VERSION=v9\.9\.9\s*$')).Count -ge 2 -and $df -notmatch 'ARG VERSION=(?!v9\.9\.9)') 'both of the Dockerfile''s VERSION arguments'
  Expect ([bool]((Get-Content (Join-Path $copy 'internal\api\openapi.yaml') -TotalCount 12) -match '^\s*version:\s*9\.9\.9\s*$')) 'the API description'
  Expect ([IO.File]::ReadAllText((Join-Path $copy '.github\ISSUE_TEMPLATE\bug.yml')) -match 'placeholder: v9\.9\.9') 'the bug form'
  Expect (-not ([IO.File]::ReadAllText((Join-Path $copy 'deploy\windows\README.md')).Contains($before))) 'the Windows bundle''s examples'
  Expect ((Set-ReleaseVersion $copy 'v9.9.9' $before).Count -eq 0) 'run again, it changes nothing'

  # --- CI's verdicts, from a stand-in for gh ---------------------------------------------
  Write-Host "CI's verdicts"
  $sha = 'a' * 40
  $script:ghRuns = @{}
  $script:ghRun = @{}
  $script:ghCalls = New-Object System.Collections.Generic.List[string]
  # A function named gh is called before the program of that name.
  function gh {
    $a = @($args)
    $script:ghCalls.Add(($a -join ' '))
    $global:LASTEXITCODE = 0
    if ($a[0] -eq 'run' -and $a[1] -eq 'list') {
      $wf = $a[[array]::IndexOf($a, '--workflow') + 1]
      $runs = @($script:ghRuns[$wf] | Where-Object { $_ })
      if (-not $runs.Count) { return '[]' }
      return ('[' + (($runs | ForEach-Object { $_ | ConvertTo-Json -Depth 5 -Compress }) -join ',') + ']')
    }
    if ($a[0] -eq 'run' -and $a[1] -eq 'view') {
      # A run is an object, or a script block for one that changes between looks.
      $r = $script:ghRun["$($a[2])"]
      if ($r -is [scriptblock]) { $r = & $r }
      return ($r | ConvertTo-Json -Depth 5 -Compress)
    }
    if ($a[0] -eq 'workflow' -and $a[1] -eq 'run') { return '' }
    $global:LASTEXITCODE = 1
  }
  $job = { param($name, $conclusion) [pscustomobject]@{ name = $name; conclusion = $conclusion } }
  $parts = @('Full, what changed', 'Full, race rest', 'Full, e2e 1/4', 'Full, security') | ForEach-Object { & $job $_ 'success' }
  $ok = @((& $job "Quick (GitHub's runners)" 'success'), (& $job 'Full (in parts)' 'success'), (& $job 'Full, the base image' 'success')) + $parts

  $script:ghRuns['ci.yml'] = @()
  Expect ((Get-CiVerdict $sha) -match "hasn't run") 'no CI run on the commit: not green'
  $script:ghRuns['ci.yml'] = @([pscustomobject]@{ databaseId = 1; status = 'completed'; conclusion = 'success'; event = 'push'; url = 'u1'; headBranch = 'main' })
  $script:ghRun['1'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u1'; jobs = $ok }
  Expect ((Get-CiVerdict $sha) -eq '') 'Quick and Full passed: green'
  Expect (@($script:ghCalls | Where-Object { $_ -like 'run list*--workflow ci.yml*--event push --branch main*' }).Count -ge 1) 'it asks for the push to main'
  $script:ghRun['1'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u1'; jobs = @((& $job "Quick (GitHub's runners)" 'success'), (& $job 'Full (in parts)' 'skipped')) }
  Expect ((Get-CiVerdict $sha) -match 'not passed: Full \(in parts\)') 'a skipped Full is not a pass, whatever the run says'
  $script:ghRuns['ci.yml'] = @([pscustomobject]@{ databaseId = 2; status = 'completed'; conclusion = 'failure'; event = 'push'; url = 'u2'; headBranch = 'main' })
  $script:ghRun['2'] = [pscustomobject]@{ status = 'completed'; conclusion = 'failure'; url = 'u2'; jobs = @((& $job "Quick (GitHub's runners)" 'failure')) }
  Expect ((Get-CiVerdict $sha) -match "didn't pass") 'a failed run: not green'
  $script:ghRuns['ci.yml'] = @([pscustomobject]@{ databaseId = 3; status = 'in_progress'; conclusion = ''; event = 'push'; url = 'u3'; headBranch = 'main' })
  Expect ((Get-CiVerdict $sha -NoWait) -match 'still running') 'still running, without waiting (a rehearsal): says so'
  # A work branch pushed at the same commit (Quick alone, Full not run there) is newer, but not main's verdict.
  $script:ghRuns['ci.yml'] = @(
    [pscustomobject]@{ databaseId = 4; status = 'completed'; conclusion = 'success'; event = 'push'; url = 'u4'; headBranch = 'work/x' },
    [pscustomobject]@{ databaseId = 1; status = 'completed'; conclusion = 'success'; event = 'push'; url = 'u1'; headBranch = 'main' })
  $script:ghRun['4'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u4'; jobs = @((& $job "Quick (GitHub's runners)" 'success'), (& $job 'Full (not run here)' 'skipped')) }
  $script:ghRun['1'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u1'; jobs = $ok }
  Expect ((Get-CiVerdict $sha) -eq '') 'a work branch at the same commit: main''s run still decides (green)'
  $script:ghRuns['ci.yml'] = @([pscustomobject]@{ databaseId = 4; status = 'completed'; conclusion = 'success'; event = 'push'; url = 'u4'; headBranch = 'work/x' })
  Expect ((Get-CiVerdict $sha) -match "hasn't run on .* as a push to main") 'a work branch''s run alone is not main''s'
  # Full's verdict passed with its base image and parts skipped (documentation only): not a release's Full.
  $script:ghRuns['ci.yml'] = @([pscustomobject]@{ databaseId = 5; status = 'completed'; conclusion = 'success'; event = 'push'; url = 'u5'; headBranch = 'main' })
  $docs = @((& $job "Quick (GitHub's runners)" 'success'), (& $job 'Full (in parts)' 'success'), (& $job 'Full, what changed' 'success'), (& $job 'Full, the base image' 'skipped'), (& $job 'Full, race rest' 'skipped'))
  $script:ghRun['5'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u5'; jobs = $docs }
  Expect ((Get-CiVerdict $sha) -match 'not passed: Full, the base image, Full, race rest') 'a documentation-only Full (base and parts skipped) is not a release''s Full'
  $script:ghRun['5'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u5'; jobs = @((& $job "Quick (GitHub's runners)" 'success'), (& $job 'Full (in parts)' 'success')) }
  Expect ((Get-CiVerdict $sha) -match 'not passed: Full, the base image') 'nor one with no base image at all'
  $script:ghRun['5'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u5'; jobs = ($ok | Where-Object { $_.name -ne 'Full, e2e 1/4' }) + @((& $job 'Full, e2e 1/4' 'cancelled')) }
  Expect ((Get-CiVerdict $sha) -match 'not passed: Full, e2e 1/4') 'a part that didn''t pass, whatever the verdict says'

  Write-Host 'The Nightly'
  $shards = @('app 1/4', 'app 2/4', 'app 3/4', 'app 4/4', 'rest') | ForEach-Object { & $job "Stress, $_" 'success' }
  $verdictOk = @((& $job 'Nightly (everything)' 'success')) + $shards
  $script:ghRuns['nightly.yml'] = @(
    [pscustomobject]@{ databaseId = 11; status = 'completed'; conclusion = 'success'; event = 'schedule'; url = 'n11' },
    [pscustomobject]@{ databaseId = 10; status = 'completed'; conclusion = 'success'; event = 'workflow_dispatch'; url = 'n10' })
  $script:ghRun['11'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'n11'; jobs = @((& $job 'Nightly (everything)' 'skipped')) }
  $script:ghRun['10'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'n10'; jobs = $verdictOk }
  $v = Get-NightlyVerdict $sha
  Expect ($v.RunId -eq 10) 'the run that ran everything counts, not a later one that skipped as already green'
  # A run that passed with its stress run off (or one shard short) is not the commit's Nightly.
  foreach ($case in @(
      @{ What = 'skipped'; Jobs = @((& $job 'Nightly (everything)' 'success'), (& $job 'Stress, ${{ matrix.shard }}' 'skipped')) },
      @{ What = 'missing'; Jobs = @((& $job 'Nightly (everything)' 'success')) },
      @{ What = 'one failed'; Jobs = @((& $job 'Nightly (everything)' 'success')) + $shards[1..4] + @((& $job 'Stress, app 1/4' 'failure')) })) {
    $script:ghRuns['nightly.yml'] = @([pscustomobject]@{ databaseId = 13; status = 'completed'; conclusion = 'success'; event = 'workflow_dispatch'; url = 'n13' })
    $script:ghRun['13'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'n13'; jobs = $case.Jobs }
    $v = Get-NightlyVerdict $sha
    Expect ($v.RunId -eq 0 -and $v.Why -match 'without its stress run') "a Nightly whose stress run is $($case.What) doesn't count"
  }
  # With -Dispatch, a whole one is started (stress on, and again over the stress-less pass).
  $script:ghCalls.Clear()
  $v = Get-NightlyVerdict $sha -Dispatch
  Expect (@($script:ghCalls | Where-Object { $_ -like 'workflow run nightly.yml*--ref main -f stress=true -f again=true' }).Count -eq 1) 'with -Dispatch, a whole Nightly is started over it'
  $script:ghCalls.Clear()
  $script:ghRuns['nightly.yml'] = @([pscustomobject]@{ databaseId = 12; status = 'completed'; conclusion = 'failure'; event = 'schedule'; url = 'n12' })
  $v = Get-NightlyVerdict $sha -Dispatch
  Expect ($v.RunId -eq 0 -and $v.Why -match 'failed') 'a failed Nightly stops the release'
  Expect (-not ($script:ghCalls | Where-Object { $_ -like 'workflow run*' })) 'and is not started again over it'
  $script:ghRuns['nightly.yml'] = @()
  $v = Get-NightlyVerdict $sha
  Expect ($v.RunId -eq 0 -and $v.Why -match 'No Nightly has passed') 'none, without -Dispatch (a rehearsal): not green, nothing started'
  Expect (-not ($script:ghCalls | Where-Object { $_ -like 'workflow run*' })) 'nothing was started'

  Write-Host 'Images: the tag''s own run, and a re-run of it'
  $script:ghRuns['images.yml'] = @([pscustomobject]@{ databaseId = 20; status = 'completed'; conclusion = 'failure'; event = 'push'; url = 'i20' })
  $script:ghRun['20'] = [pscustomobject]@{ status = 'completed'; conclusion = 'failure'; url = 'i20'; attempt = 1; jobs = @((& $job 'Images' 'failure')) }
  Expect-Throw { Wait-ImagesRun $sha 'v9.9.9' } 'Re-run failed jobs[\s\S]*keeps the tag''s identity[\s\S]*run this command again' 'a failed run: re-run its failed jobs (the same run, the tag''s identity), then the release again'
  # The owner re-ran its failed jobs: the same run, a later attempt, first still running, then passed.
  $script:ghRuns['images.yml'] = @([pscustomobject]@{ databaseId = 20; status = 'in_progress'; conclusion = ''; event = 'push'; url = 'i20' })
  $script:views = 0
  $script:ghRun['20'] = { $script:views++; if ($script:views -lt 3) { [pscustomobject]@{ status = 'in_progress'; conclusion = ''; url = 'i20'; attempt = 2; jobs = @() } } else { [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'i20'; attempt = 2; jobs = @((& $job 'Images' 'success')) } } }
  $script:passed.Clear()
  Wait-ImagesRun $sha 'v9.9.9'
  Expect (@($script:passed | Where-Object { $_ -match 'Images published v9\.9\.9 \(i20, attempt 2\)' }).Count -eq 1) 'the release picks up the re-run''s result (attempt 2), after waiting for it'
  # Only the tag's own run (a push) is read: a manual run on main isn't the tag's.
  Expect (@($script:ghCalls | Where-Object { $_ -like 'run list*--workflow images.yml*--event push*' }).Count -ge 1) 'it reads the tag push''s run only'

  Write-Host 'The previous release, also when the tag is already on HEAD'
  $git = Join-Path $tmp 'git'
  New-Item -ItemType Directory -Path $git | Out-Null
  $savedRepo = $repo
  try {
    $repo = $git
    foreach ($c in @(@('init', '-q'), @('-c', 'user.name=t', '-c', 'user.email=t@test.invalid', 'commit', '-q', '--allow-empty', '-m', 'one'))) { $null = Quiet { git -C $git @c } }
    $null = Quiet { git -C $git tag v9.9.8 }
    $null = Quiet { git -C $git -c user.name=t -c user.email=t@test.invalid commit -q --allow-empty -m two }
    Expect ((Get-PreviousTag 'v9.9.9') -eq 'v9.9.8') 'before the tag: the newest release HEAD contains'
    $null = Quiet { git -C $git tag v9.9.9 }
    Expect ((Get-PreviousTag 'v9.9.9') -eq 'v9.9.8') 'picking up after the tag was pushed: still the one before, not the tag itself'
  } finally { $repo = $savedRepo }

  Write-Host 'Did the tag land? The remote says, not git push'
  $bare = Join-Path $tmp 'remote.git'
  $savedRepo = $repo
  $savedRemote = $Remote
  try {
    $null = Quiet { git init -q --bare $bare }
    $repo = $git
    $Remote = 'test-remote'
    $null = Quiet { git -C $git remote add test-remote $bare }
    $head = Quiet { git -C $git rev-parse HEAD }
    Expect ((Get-RemoteTagState 'v9.9.7' $head) -eq 'no') 'not pushed: no'
    $null = Quiet { git -C $git -c user.name=t -c user.email=t@test.invalid tag -a v9.9.7 -m v9.9.7 }
    $null = Quiet { git -C $git push -q test-remote refs/tags/v9.9.7 }
    Expect ((Get-RemoteTagState 'v9.9.7' $head) -eq 'yes') 'an annotated tag on this commit: yes (its peeled commit)'
    $null = Quiet { git -C $git push -q test-remote refs/tags/v9.9.8 }
    Expect ((Get-RemoteTagState 'v9.9.8' $head) -eq 'other') 'on another commit: other'
    $Remote = 'nowhere'
    $null = Quiet { git -C $git remote add nowhere (Join-Path $tmp 'missing.git') }
    Expect ((Get-RemoteTagState 'v9.9.7' $head) -eq 'unknown') 'a remote that can''t be asked: unknown (kept as maybe pushed)'
  } finally { $repo = $savedRepo; $Remote = $savedRemote }

  Write-Host 'Reading the published image as anyone'
  $script:seen = @()
  $savedConfig = $env:DOCKER_CONFIG
  $env:DOCKER_CONFIG = Join-Path $tmp 'logged-in'
  function docker {
    $dir = $env:DOCKER_CONFIG
    $script:seen += [pscustomobject]@{ Dir = $dir; Exists = (Test-Path -LiteralPath $dir); Empty = -not (Get-ChildItem -Force -LiteralPath $dir -ErrorAction SilentlyContinue) }
    $global:LASTEXITCODE = 0
    return '{"digest": "sha256:' + ('e' * 64) + '"}'
  }
  try {
    $d = Get-ImageDigest 'ghcr.io/stayarrwhile/stayarrwhile:v9.9.9'
    Expect ($d -eq ('sha256:' + ('e' * 64))) 'the digest is read'
    $s = $script:seen[0]
    Expect ($s.Exists -and $s.Empty -and $s.Dir -ne (Join-Path $tmp 'logged-in')) 'with an empty Docker config of its own, not this PC''s logins'
    Expect ($env:DOCKER_CONFIG -eq (Join-Path $tmp 'logged-in')) 'this PC''s Docker config is back after'
    Expect (-not (Test-Path -LiteralPath $s.Dir)) 'and the empty one is gone'
    $null = Get-ImageRevision 'ghcr.io/stayarrwhile/stayarrwhile@sha256:x'
    Expect ($script:seen[1].Empty -and $script:seen[1].Dir -ne $env:DOCKER_CONFIG) 'the revision label is read as anyone too'
  } finally {
    $env:DOCKER_CONFIG = $savedConfig
    Remove-Item Function:\docker
  }

  Write-Host 'The image check people are shown'
  $line = Get-KeylessVerifyLine 'docker.io/stayarrwhile/stayarrwhile:v9.9.9'
  Expect ($line -eq ("cosign verify docker.io/stayarrwhile/stayarrwhile:v9.9.9 --certificate-identity-regexp '" + $script:KeylessIdentity + "' --certificate-oidc-issuer https://token.actions.githubusercontent.com")) 'the whole command, the identity in single quotes'
  $at = { param($ref) "https://github.com/StayArrwhile/StayArrwhile/.github/workflows/images.yml@$ref" }
  $id = [regex]$script:KeylessIdentity
  Expect ($id.IsMatch((& $at 'refs/tags/v9.9.9')) -and $id.IsMatch((& $at 'refs/heads/main'))) 'it takes a release tag and main'
  Expect (-not $id.IsMatch((& $at 'refs/heads/work/x')) -and -not $id.IsMatch((& $at 'refs/tags/v9.9.9x'))) 'not another branch, nor a tag that only starts like one'

  Write-Host 'The draft'
  $d = Get-DraftArgs 'v9.9.9' 'release\v9.9.9\notes.md' @('a.zip', 'b.zip')
  Expect (($d -join ' ') -eq 'release create v9.9.9 -R StayArrwhile/StayArrwhile --draft --prerelease --verify-tag --title StayArrwhile v9.9.9 - [Alpha] --notes-file release\v9.9.9\notes.md a.zip b.zip') 'a draft pre-release, from the tag, with the notes and every file'
} finally {
  Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
if ($script:failures) { Write-Host "release tools: $($script:failures) failed"; exit 1 }
Write-Host 'release tools: all passed'
exit 0
