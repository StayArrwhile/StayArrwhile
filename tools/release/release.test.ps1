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
    if ($a[0] -eq 'run' -and $a[1] -eq 'view') { return ($script:ghRun["$($a[2])"] | ConvertTo-Json -Depth 5 -Compress) }
    if ($a[0] -eq 'workflow' -and $a[1] -eq 'run') { return '' }
    $global:LASTEXITCODE = 1
  }
  $job = { param($name, $conclusion) [pscustomobject]@{ name = $name; conclusion = $conclusion } }
  $ok = @((& $job "Quick (GitHub's runners)" 'success'), (& $job 'Full (in parts)' 'success'))

  $script:ghRuns['ci.yml'] = @()
  Expect ((Get-CiVerdict $sha) -match "hasn't run") 'no CI run on the commit: not green'
  $script:ghRuns['ci.yml'] = @([pscustomobject]@{ databaseId = 1; status = 'completed'; conclusion = 'success'; event = 'push'; url = 'u1' })
  $script:ghRun['1'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u1'; jobs = $ok }
  Expect ((Get-CiVerdict $sha) -eq '') 'Quick and Full passed: green'
  $script:ghRun['1'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u1'; jobs = @((& $job "Quick (GitHub's runners)" 'success'), (& $job 'Full (in parts)' 'skipped')) }
  Expect ((Get-CiVerdict $sha) -match 'not passed: Full \(in parts\)') 'a skipped Full is not a pass, whatever the run says'
  $script:ghRuns['ci.yml'] = @([pscustomobject]@{ databaseId = 2; status = 'completed'; conclusion = 'failure'; event = 'push'; url = 'u2' })
  $script:ghRun['2'] = [pscustomobject]@{ status = 'completed'; conclusion = 'failure'; url = 'u2'; jobs = @((& $job "Quick (GitHub's runners)" 'failure')) }
  Expect ((Get-CiVerdict $sha) -match "didn't pass") 'a failed run: not green'
  $script:ghRuns['ci.yml'] = @([pscustomobject]@{ databaseId = 3; status = 'in_progress'; conclusion = ''; event = 'push'; url = 'u3' })
  Expect ((Get-CiVerdict $sha -NoWait) -match 'still running') 'still running, without waiting (a rehearsal): says so'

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

  Write-Host 'The draft'
  $d = Get-DraftArgs 'v9.9.9' 'release\v9.9.9\notes.md' @('a.zip', 'b.zip')
  Expect (($d -join ' ') -eq 'release create v9.9.9 -R StayArrwhile/StayArrwhile --draft --prerelease --verify-tag --title StayArrwhile v9.9.9 - [Alpha] --notes-file release\v9.9.9\notes.md a.zip b.zip') 'a draft pre-release, from the tag, with the notes and every file'
} finally {
  Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
if ($script:failures) { Write-Host "release tools: $($script:failures) failed"; exit 1 }
Write-Host 'release tools: all passed'
exit 0
