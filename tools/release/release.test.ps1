<#
  The release command's own tests (tools\release\*.ps1), with stand-ins for
  gh and the registries: nothing reaches GitHub, Docker or a registry. Run by
  tools/ci/release-tools.test.mjs (node --test, in Quick: pwsh on GitHub's
  runners, Windows PowerShell on the release PC), or by itself:
    powershell -ExecutionPolicy Bypass -File tools\release\release.test.ps1
#>
$ErrorActionPreference = 'Stop'
$here = $PSScriptRoot
$repo = (Resolve-Path (Join-Path $here '../..')).Path
$stamp = 'test'
$Version = 'v9.9.9'
$Remote = 'origin'
. (Join-Path $here 'common.ps1')
. (Join-Path $here 'github.ps1')
. (Join-Path $here 'assets.ps1')
. (Join-Path $here 'prepare.ps1')
. (Join-Path $here 'before-tag.ps1')

$script:failures = 0
function Expect([bool]$ok, [string]$what) {
  if ($ok) { Write-Host "  ok   $what" } else { Write-Host "  FAIL $what"; $script:failures++ }
}
function Expect-Throw([scriptblock]$block, [string]$pattern, [string]$what) {
  try { & $block; Expect $false "$what (it didn't stop)" } catch { Expect ($_.Exception.Message -match $pattern) "$what ($($_.Exception.Message.Split("`n")[0]))" }
}
# Quiet output from Passed/Say/Step during the tests.
function Passed([string]$text) { $script:passed.Add($text) }
function Say([string]$text) { }
function Step([string]$text) { }
function Start-Sleep { }

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("stayarr-release-test-" + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tmp | Out-Null
$created = [ordered]@{ Files = @() }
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
    [IO.File]::WriteAllText((Join-Path $main '.dev/private-dir.txt'), "# the release's private folder`n$priv`n")
    Expect ((Resolve-PrivateDir '' $main) -eq (Resolve-Path $priv).Path) '.dev\private-dir.txt names it (comments skipped)'
    Expect-Throw { Resolve-PrivateDir (Join-Path $tmp 'nowhere') $main } "doesn't exist" 'a folder that isn''t there stops it'
  } finally { $env:STAYARR_PRIVATE_DIR = $saved }

  # --- the version, everywhere it is named --------------------------------------------
  Write-Host 'The version'
  $copy = Join-Path $tmp 'copy'
  foreach ($f in @('Makefile', 'deploy/Dockerfile', 'internal/api/openapi.yaml', '.github/ISSUE_TEMPLATE/bug.yml', 'deploy/windows/README.md')) {
    $to = Join-Path $copy $f
    New-Item -ItemType Directory -Force -Path (Split-Path $to) | Out-Null
    Copy-Item (Join-Path $repo $f) $to
  }
  $before = [regex]::Match([IO.File]::ReadAllText((Join-Path $copy 'Makefile')), '(?m)^RELEASE\s*:=\s*(v\d+\.\d+\.\d+)').Groups[1].Value
  $changed = Set-ReleaseVersion $copy 'v9.9.9' $before
  Expect ($changed.Count -eq 5) "every file that names the version changed ($($changed -join ', '))"
  Expect ([IO.File]::ReadAllText((Join-Path $copy 'Makefile')) -match '(?m)^RELEASE\s*:=\s*v9\.9\.9\s*$') 'the Makefile'
  $df = [IO.File]::ReadAllText((Join-Path $copy 'deploy/Dockerfile'))
  Expect (([regex]::Matches($df, '(?m)^ARG VERSION=v9\.9\.9\s*$')).Count -ge 2 -and $df -notmatch 'ARG VERSION=(?!v9\.9\.9)') 'both of the Dockerfile''s VERSION arguments'
  Expect ([bool]((Get-Content (Join-Path $copy 'internal/api/openapi.yaml') -TotalCount 12) -match '^\s*version:\s*9\.9\.9\s*$')) 'the API description'
  Expect ([IO.File]::ReadAllText((Join-Path $copy '.github/ISSUE_TEMPLATE/bug.yml')) -match 'placeholder: v9\.9\.9') 'the bug form'
  Expect (-not ([IO.File]::ReadAllText((Join-Path $copy 'deploy/windows/README.md')).Contains($before))) 'the Windows bundle''s examples'
  Expect ((Set-ReleaseVersion $copy 'v9.9.9' $before).Count -eq 0) 'run again, it changes nothing'

  # --- the GitHub release's text: the link to the full notes first ----------------------
  Write-Host "The GitHub release's text starts with the link to the full notes, at the tag"
  $url = 'https://github.com/StayArrwhile/StayArrwhile/blob/v9.9.9/docs/release-notes-9.9.9.md'
  Expect ((Get-FullNotesUrl 'v9.9.9') -eq $url) 'the full notes'' address: this repo, pinned to the tag'
  $lead = "**Before you upgrade, read the [full release notes]($url): what changes on its own, and everything else in this release.**"
  $body = "## Added`n`n- Something new. (#1)`n`n## Fixed`n`n- Something mended. (#2)`n"
  Expect-Throw { Test-NotesLink $body 'v9.9.9' } "first line is '## Added', with no link[\s\S]*Start it with this line[\s\S]*\[full release notes\]\(https://github\.com/StayArrwhile/StayArrwhile/blob/v9\.9\.9/docs/release-notes-9\.9\.9\.md\)" 'missing: it stops, and gives the line to start with'
  Expect-Throw { Test-NotesLink ($lead.Replace('9.9.9', '9.9.8') + "`n`n" + $body) 'v9.9.9' } 'links https://github\.com/StayArrwhile/StayArrwhile/blob/v9\.9\.8/docs/release-notes-9\.9\.8\.md, not v9\.9\.9''s' 'a link to another version''s notes (copied from the last release): it stops, naming it'
  Expect-Throw { Test-NotesLink ($lead.Replace('/blob/v9.9.9/', '/blob/main/') + "`n`n" + $body) 'v9.9.9' } 'links https://github\.com/StayArrwhile/StayArrwhile/blob/main/' 'a link to main''s copy, not the tag''s: it stops'
  Expect-Throw { Test-NotesLink ($body + "`n" + $lead + "`n") 'v9.9.9' } "first line is '## Added'" 'the link below Added and Fixed: it stops (it comes first)'
  Expect-Throw { Test-NotesLink '' 'v9.9.9' } 'at the tag\. It is empty\.' 'empty: it stops'
  Expect-Throw { Test-NotesLink $body 'v9.9.9' 'Commit that on this branch, then run this again.' } 'run this again\.$' 'and ends with the next step where it runs'
  $script:passed.Clear()
  Test-NotesLink ($lead + "`n`n" + $body) 'v9.9.9'
  Expect (@($script:passed | Where-Object { $_ -eq "docs/releases/v9.9.9/notes.md starts with the link to the full notes, at the tag ($url)" }).Count -eq 1) 'the link to this version''s full notes at its tag, first: it passes'
  $script:passed.Clear()
  Test-NotesLink ([string][char]0xFEFF + "`r`n" + $lead + "`r`n`r`n" + $body.Replace("`n", "`r`n")) 'v9.9.9'
  Expect ($script:passed.Count -eq 1) 'and with a byte-order mark, a blank line before it and CRLF line ends'

  # --- CI's verdicts, from a stand-in for gh ---------------------------------------------
  Write-Host "CI's verdicts"
  $sha = 'a' * 40
  $script:ghRuns = @{}
  $script:ghRun = @{}
  $script:ghCalls = New-Object System.Collections.Generic.List[string]
  $script:ghRelease = $null
  $script:ghFail = @()
  # A function named gh is called before the program of that name.
  function gh {
    $a = @($args)
    $script:ghCalls.Add(($a -join ' '))
    $global:LASTEXITCODE = 0
    if (@($script:ghFail | Where-Object { ($a -join ' ') -like $_ }).Count) { $global:LASTEXITCODE = 1; return 'failed' }
    if ($a[0] -eq 'run' -and $a[1] -eq 'list') {
      $wf = $a[[array]::IndexOf($a, '--workflow') + 1]
      $runs = @($script:ghRuns[$wf] | Where-Object { $_ })
      # A run that names its commit (headSha) is listed for that commit only, as gh's --commit does.
      $at = [array]::IndexOf($a, '--commit')
      if ($at -ge 0) { $runs = @($runs | Where-Object { -not $_.headSha -or $_.headSha -eq $a[$at + 1] }) }
      if (-not $runs.Count) { return '[]' }
      return ('[' + (($runs | ForEach-Object { $_ | ConvertTo-Json -Depth 5 -Compress }) -join ',') + ']')
    }
    if ($a[0] -eq 'run' -and $a[1] -eq 'view') {
      # A run is an object, or a script block for one that changes between looks.
      $r = $script:ghRun["$($a[2])"]
      if ($r -is [scriptblock]) { $r = & $r }
      return ($r | ConvertTo-Json -Depth 5 -Compress)
    }
    if ($a[0] -eq 'workflow' -and $a[1] -eq 'run') { if ($script:onDispatch) { & $script:onDispatch }; return '' }
    if ($a[0] -eq 'release' -and $a[1] -eq 'view') {
      # One release per tag when $script:ghReleases names it, else the one release.
      $r = if ($script:ghReleases -and $script:ghReleases.ContainsKey("$($a[2])")) { $script:ghReleases["$($a[2])"] } else { $script:ghRelease }
      if ($null -eq $r) { $global:LASTEXITCODE = 1; return 'release not found' }
      # A string: gh failing with that message (not "not found": a hiccup).
      if ($r -is [string]) { $global:LASTEXITCODE = 1; return $r }
      return ($r | ConvertTo-Json -Depth 5 -Compress)
    }
    if ($a[0] -eq 'variable' -and $a[1] -eq 'get') {
      if ($null -eq $script:ghVariable) { $global:LASTEXITCODE = 1; return "variable $($a[2]) was not found" }
      return $script:ghVariable
    }
    if ($a[0] -eq 'api') {
      $r = $script:ghApi["$($a[1])"]
      if ($null -eq $r) { $global:LASTEXITCODE = 1; return 'gh: Not Found (HTTP 404)' }
      $global:LASTEXITCODE = $r.Code
      return $r.Text
    }
    if ($a[0] -eq 'secret' -and $a[1] -eq 'list') {
      $names = if ($a -contains '--env') { $script:ghEnvSecrets } else { $script:ghSecrets }
      if ($null -eq $names) { $global:LASTEXITCODE = 1; return 'HTTP 404' }
      return ('[' + ((@($names) | ForEach-Object { '{"name":"' + $_ + '"}' }) -join ',') + ']')
    }
    if ($a[0] -eq 'release' -and $a[1] -in @('create', 'edit', 'upload')) {
      $names = @($a | Where-Object { "$_" -like '*.zip' -or "$_" -like '*.txt' } | ForEach-Object { Split-Path $_ -Leaf })
      if ($a[1] -ne 'edit') { $script:ghRelease = [pscustomobject]@{ isDraft = $true; assets = @($names | ForEach-Object { [pscustomobject]@{ name = $_ } }) } }
      return 'https://github.com/StayArrwhile/StayArrwhile/releases/tag/untagged-1'
    }
    $global:LASTEXITCODE = 1
  }
  $newJob = { param($name, $conclusion) [pscustomobject]@{ name = $name; conclusion = $conclusion } }
  $parts = @('Full, what changed', 'Full, race rest', 'Full, e2e 1/4', 'Full, security') | ForEach-Object { & $newJob $_ 'success' }
  $ok = @((& $newJob "Quick (GitHub's runners)" 'success'), (& $newJob 'Full (in parts)' 'success'), (& $newJob 'Full, the base image' 'success')) + $parts

  $script:ghRuns['ci.yml'] = @()
  Expect ((Get-CiVerdict $sha) -match "hasn't run") 'no CI run on the commit: not green'
  $script:ghRuns['ci.yml'] = @([pscustomobject]@{ databaseId = 1; status = 'completed'; conclusion = 'success'; event = 'push'; url = 'u1'; headBranch = 'main' })
  $script:ghRun['1'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u1'; jobs = $ok }
  Expect ((Get-CiVerdict $sha) -eq '') 'Quick and Full passed: green'
  Expect (@($script:ghCalls | Where-Object { $_ -like 'run list*--workflow ci.yml*--event push --branch main*' }).Count -ge 1) 'it asks for the push to main'
  $script:ghRun['1'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u1'; jobs = @((& $newJob "Quick (GitHub's runners)" 'success'), (& $newJob 'Full (in parts)' 'skipped')) }
  Expect ((Get-CiVerdict $sha) -match 'not passed: Full \(in parts\)') 'a skipped Full is not a pass, whatever the run says'
  $script:ghRuns['ci.yml'] = @([pscustomobject]@{ databaseId = 2; status = 'completed'; conclusion = 'failure'; event = 'push'; url = 'u2'; headBranch = 'main' })
  $script:ghRun['2'] = [pscustomobject]@{ status = 'completed'; conclusion = 'failure'; url = 'u2'; jobs = @((& $newJob "Quick (GitHub's runners)" 'failure')) }
  Expect ((Get-CiVerdict $sha) -match "didn't pass") 'a failed run: not green'
  $script:ghRuns['ci.yml'] = @([pscustomobject]@{ databaseId = 3; status = 'in_progress'; conclusion = ''; event = 'push'; url = 'u3'; headBranch = 'main' })
  Expect ((Get-CiVerdict $sha -NoWait) -match 'still running') 'still running, without waiting (a rehearsal): says so'
  # A work branch pushed at the same commit (Quick alone, Full not run there) is newer, but not main's verdict.
  $script:ghRuns['ci.yml'] = @(
    [pscustomobject]@{ databaseId = 4; status = 'completed'; conclusion = 'success'; event = 'push'; url = 'u4'; headBranch = 'work/x' },
    [pscustomobject]@{ databaseId = 1; status = 'completed'; conclusion = 'success'; event = 'push'; url = 'u1'; headBranch = 'main' })
  $script:ghRun['4'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u4'; jobs = @((& $newJob "Quick (GitHub's runners)" 'success'), (& $newJob 'Full (not run here)' 'skipped')) }
  $script:ghRun['1'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u1'; jobs = $ok }
  Expect ((Get-CiVerdict $sha) -eq '') 'a work branch at the same commit: main''s run still decides (green)'
  $script:ghRuns['ci.yml'] = @([pscustomobject]@{ databaseId = 4; status = 'completed'; conclusion = 'success'; event = 'push'; url = 'u4'; headBranch = 'work/x' })
  Expect ((Get-CiVerdict $sha) -match "hasn't run on .* as a push to main") 'a work branch''s run alone is not main''s'
  # Full's verdict passed with its base image and parts skipped (documentation only): not a release's Full.
  $script:ghRuns['ci.yml'] = @([pscustomobject]@{ databaseId = 5; status = 'completed'; conclusion = 'success'; event = 'push'; url = 'u5'; headBranch = 'main' })
  $docs = @((& $newJob "Quick (GitHub's runners)" 'success'), (& $newJob 'Full (in parts)' 'success'), (& $newJob 'Full, what changed' 'success'), (& $newJob 'Full, the base image' 'skipped'), (& $newJob 'Full, race rest' 'skipped'))
  $script:ghRun['5'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u5'; jobs = $docs }
  Expect ((Get-CiVerdict $sha) -match 'not passed: Full, the base image, Full, race rest') 'a documentation-only Full (base and parts skipped) is not a release''s Full'
  $script:ghRun['5'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u5'; jobs = @((& $newJob "Quick (GitHub's runners)" 'success'), (& $newJob 'Full (in parts)' 'success')) }
  Expect ((Get-CiVerdict $sha) -match 'not passed: Full, the base image') 'nor one with no base image at all'
  $script:ghRun['5'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u5'; jobs = ($ok | Where-Object { $_.name -ne 'Full, e2e 1/4' }) + @((& $newJob 'Full, e2e 1/4' 'cancelled')) }
  Expect ((Get-CiVerdict $sha) -match 'not passed: Full, e2e 1/4') 'a part that didn''t pass, whatever the verdict says'

  Write-Host "CI's verdicts: main's tip documentation only (a README merge after the release's)"
  # Full's verdict as ci.yml's full-split reports a documentation-only change: its "Documentation only?" step ran.
  $step = { param($name, $conclusion) [pscustomobject]@{ name = $name; conclusion = $conclusion } }
  $docsFull = { param($conclusion) [pscustomobject]@{ name = 'Full (in parts)'; conclusion = $conclusion; steps = @((& $step 'Documentation only?' $conclusion), (& $step 'Every part passed?' 'skipped')) } }
  $docsJobs = @((& $newJob "Quick (GitHub's runners)" 'success'), (& $docsFull 'success'), (& $newJob 'Full, what changed' 'success'), (& $newJob 'Full, the base image' 'skipped'), (& $newJob 'Full, race rest' 'skipped'), (& $newJob 'Full, Windows PowerShell' 'skipped'))
  $onMain = { param($id, $commit, $status) [pscustomobject]@{ databaseId = $id; status = $(if ($status) { $status } else { 'completed' }); conclusion = 'success'; event = 'push'; url = "u$id"; headBranch = 'main'; headSha = $commit } }
  $dgit = Join-Path $tmp 'docs-git'
  New-Item -ItemType Directory -Path (Join-Path $dgit 'tools/ci') -Force | Out-Null
  $savedRepo = $repo
  try {
    $repo = $dgit
    $null = Quiet { git -C $dgit init -q }
    # CI's classifier, as the commits hold it.
    Copy-Item (Join-Path $savedRepo 'tools/ci/changes.mjs') (Join-Path $dgit 'tools/ci/changes.mjs')
    $commitFile = {
      param([string]$path, [string]$text)
      $to = Join-Path $dgit $path
      New-Item -ItemType Directory -Force -Path (Split-Path $to) | Out-Null
      [IO.File]::WriteAllText($to, $text)
      $null = Quiet { git -C $dgit add -A }
      $null = Quiet { git -C $dgit -c user.name=t -c user.email=t@test.invalid commit -q -m $path }
      return (Git-Out rev-parse HEAD)
    }
    $c0 = & $commitFile 'main.go' "package main`n"           # code: its run ran Full, and passed
    $c1 = & $commitFile 'README.md' "# StayArrwhile`n"       # documentation, a push of its own
    $c2 = & $commitFile 'docs/guide.md' "A guide.`n"         # documentation, in one push with the tip (no run of its own)
    $c3 = & $commitFile 'ROADMAP.md' "# The course ahead`n"  # main's tip, documentation
    $script:ghRuns['ci.yml'] = @((& $onMain 63 $c3), (& $onMain 61 $c1), (& $onMain 60 $c0))
    $script:ghRun['63'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u63'; jobs = $docsJobs }
    $script:ghRun['61'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u61'; jobs = $docsJobs }
    $script:ghRun['60'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u60'; jobs = $ok }
    $script:passed.Clear()
    Expect ((Get-CiVerdict $c3) -eq '') 'documentation only since the last commit whose Full passed: green'
    Expect (@($script:passed | Where-Object { $_ -match "documentation only since $($c0.Substring(0,7)).*u63.*u60" }).Count -eq 1) 'and it says so: since which commit, and both runs'
    # The tip's own Quick failed: it says that, not that Full's base image didn't run.
    $script:ghRun['63'] = [pscustomobject]@{ status = 'completed'; conclusion = 'failure'; url = 'u63'; jobs = @((& $newJob "Quick (GitHub's runners)" 'failure'), (& $docsFull 'failure')) }
    $why = Get-CiVerdict $c3
    Expect ($why -match "didn't pass \(failure; not passed: Quick \(GitHub's runners\), Full \(in parts\)\)" -and $why -notmatch 'base image') "the tip's Quick failed: not green, and only what failed is named ($why)"
    $script:ghRun['63'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u63'; jobs = $docsJobs }
    # A documentation run before it that failed (its Quick) is passed over: the tip's Quick checked the documentation as it is.
    $script:ghRun['61'] = [pscustomobject]@{ status = 'completed'; conclusion = 'failure'; url = 'u61'; jobs = @((& $newJob "Quick (GitHub's runners)" 'failure'), (& $docsFull 'failure')) }
    Expect ((Get-CiVerdict $c3) -eq '') 'a documentation run before it whose Quick failed is passed over'
    $script:ghRun['61'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u61'; jobs = $docsJobs }
    # The newest Full before it didn't pass.
    $script:ghRun['60'] = [pscustomobject]@{ status = 'completed'; conclusion = 'failure'; url = 'u60'; jobs = ($ok | Where-Object { $_.name -ne 'Full, e2e 1/4' }) + @((& $newJob 'Full, e2e 1/4' 'failure')) }
    $why = Get-CiVerdict $c3
    Expect ($why -match "documentation only, so its CI ran no Full, and the newest commit before it whose CI ran Full didn't pass\. CI on $($c0.Substring(0,7)) didn't pass .*Full, e2e 1/4") "the Full before it failed: not green ($why)"
    $script:ghRun['60'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u60'; jobs = $ok }
    # The newest Full before it still running: a rehearsal (no waiting) says so.
    $script:ghRuns['ci.yml'] = @((& $onMain 63 $c3), (& $onMain 61 $c1), (& $onMain 60 $c0 'in_progress'))
    Expect ((Get-CiVerdict $c3 -NoWait) -match "still running on $($c0.Substring(0,7))") 'the Full before it still running, without waiting: says so'
    # gh can't list a commit's runs on the way: it says so, rather than walking past it.
    $script:ghRuns['ci.yml'] = @((& $onMain 63 $c3), (& $onMain 61 $c1), (& $onMain 60 $c0))
    $script:ghFail = @("run list*--commit $c1*")
    $why = Get-CiVerdict $c3
    Expect ($why -match "gh couldn't list CI's runs on $($c1.Substring(0,7))" -and $why -notmatch 'none of') "gh failing on the way: says so, not that no Full ran ($why)"
    $script:ghFail = @()
    # No run before it ran Full.
    $script:ghRuns['ci.yml'] = @((& $onMain 63 $c3), (& $onMain 61 $c1))
    Expect ((Get-CiVerdict $c3) -match 'none of the 3 commits before it on main has a CI run that ran Full') 'no Full before it: not green'
    # A change that isn't documentation came in between with no run of its own (a push CI never ran): not green.
    $null = Quiet { git -C $dgit checkout -q $c1 }
    $c2b = & $commitFile 'tools/x.mjs' "export const x = 1`n"
    $c3b = & $commitFile 'ROADMAP.md' "# The course ahead, again`n"
    $script:ghRuns['ci.yml'] = @((& $onMain 73 $c3b), (& $onMain 61 $c1), (& $onMain 60 $c0))
    $script:ghRun['73'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'u73'; jobs = $docsJobs }
    $why = Get-CiVerdict $c3b
    Expect ($why -match "not all that changed since $($c0.Substring(0,7)), the newest commit before it whose CI ran Full, is documentation: tools/x\.mjs isn't documentation\.$") "code with no Full of its own in between: not green, and it names the file ($why)"
    Expect ($c2b -match '^[0-9a-f]{40}$' -and $c2 -ne $c2b) 'the code commit between is on a line of its own'
  } finally { $repo = $savedRepo }

  Write-Host 'The Nightly'
  $shards = @('app 1/4', 'app 2/4', 'app 3/4', 'app 4/4', 'rest') | ForEach-Object { & $newJob "Stress, $_" 'success' }
  $verdictOk = @((& $newJob 'Nightly (everything)' 'success')) + $shards
  $script:ghRuns['nightly.yml'] = @(
    [pscustomobject]@{ databaseId = 11; status = 'completed'; conclusion = 'success'; event = 'schedule'; url = 'n11' },
    [pscustomobject]@{ databaseId = 10; status = 'completed'; conclusion = 'success'; event = 'workflow_dispatch'; url = 'n10' })
  $script:ghRun['11'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'n11'; jobs = @((& $newJob 'Nightly (everything)' 'skipped')) }
  $script:ghRun['10'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'n10'; jobs = $verdictOk }
  $v = Get-NightlyVerdict $sha
  Expect ($v.RunId -eq 10) 'the run that ran everything counts, not a later one that skipped as already green'
  # A run that passed with its stress run off (or one shard short) is not the commit's Nightly.
  foreach ($case in @(
      @{ What = 'skipped'; Jobs = @((& $newJob 'Nightly (everything)' 'success'), (& $newJob 'Stress, ${{ matrix.shard }}' 'skipped')) },
      @{ What = 'missing'; Jobs = @((& $newJob 'Nightly (everything)' 'success')) },
      @{ What = 'one failed'; Jobs = @((& $newJob 'Nightly (everything)' 'success')) + $shards[1..4] + @((& $newJob 'Stress, app 1/4' 'failure')) })) {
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
  $script:ghRuns['images.yml'] = @([pscustomobject]@{ databaseId = 20; status = 'completed'; conclusion = 'failure'; event = 'push'; url = 'i20'; headBranch = 'v9.9.9' })
  $script:ghRun['20'] = [pscustomobject]@{ status = 'completed'; conclusion = 'failure'; url = 'i20'; attempt = 1; jobs = @((& $newJob 'Images' 'failure')) }
  Expect-Throw { Wait-ImagesRun $sha 'v9.9.9' } 'Re-run failed jobs[\s\S]*keeps the tag''s identity[\s\S]*run this command again' 'a failed run: re-run its failed jobs (the same run, the tag''s identity), then the release again'
  # The owner re-ran its failed jobs: the same run, a later attempt, first still running, then passed.
  $script:ghRuns['images.yml'] = @([pscustomobject]@{ databaseId = 20; status = 'in_progress'; conclusion = ''; event = 'push'; url = 'i20'; headBranch = 'v9.9.9' })
  $script:views = 0
  $script:ghRun['20'] = { $script:views++; if ($script:views -lt 3) { [pscustomobject]@{ status = 'in_progress'; conclusion = ''; url = 'i20'; attempt = 2; jobs = @() } } else { [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'i20'; attempt = 2; jobs = @((& $newJob 'Images' 'success')) } } }
  $script:passed.Clear()
  Wait-ImagesRun $sha 'v9.9.9'
  Expect (@($script:passed | Where-Object { $_ -match 'Images published v9\.9\.9 \(i20, attempt 2\)' }).Count -eq 1) 'the release picks up the re-run''s result (attempt 2), after waiting for it'
  # Only the tag's own run (a push) is read: a manual run on main isn't the tag's.
  Expect (@($script:ghCalls | Where-Object { $_ -like 'run list*--workflow images.yml*--event push*' }).Count -ge 1) 'it reads the tag push''s run only'

  Write-Host 'The Release workflow: its runs, started, waited for, or used again'
  $T = { param($v, $s, $n, $p) Get-ReleaseRunTitle $v $s @{ nightly_run = $n; previous = $p } }
  $rel = { param($id, $status, $conclusion, $title, $branch) [pscustomobject]@{ databaseId = $id; status = $status; conclusion = $conclusion; event = 'workflow_dispatch'; url = "r$id"; headBranch = $branch; displayTitle = $title } }
  $passedCandidate = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'r30'; attempt = 1; headSha = $sha; jobs = @((& $newJob 'Candidate' 'success'), (& $newJob 'Assets' 'skipped')) }
  # One that passed on this commit is used again: nothing is started.
  $script:ghRuns['release.yml'] = @((& $rel 31 'completed' 'success' (& $T 'v9.9.9' 'assets' '10' '') 'v9.9.9'), (& $rel 30 'completed' 'success' (& $T 'v9.9.9' 'candidate' '10' '') 'main'))
  $script:ghRun['30'] = $passedCandidate
  $script:ghCalls.Clear()
  Expect ((Invoke-ReleaseRun $sha 'main' 'v9.9.9' 'candidate' @{ nightly_run = '10' }) -eq 30) 'a candidate that passed on this commit is used again (its title and branch, not the assets run)'
  Expect (-not ($script:ghCalls | Where-Object { $_ -like 'workflow run*' })) 'and nothing is started'
  # None: it is started with the stage's inputs, found, and waited for.
  $script:ghRuns['release.yml'] = @()
  $script:onDispatch = { $script:ghRuns['release.yml'] = @(& $rel 32 'queued' '' (& $T 'v9.9.9' 'candidate' '10' 'v9.9.8') 'main') }
  $script:views = 0
  $script:ghRun['32'] = { $script:views++; if ($script:views -lt 2) { [pscustomobject]@{ status = 'in_progress'; conclusion = ''; url = 'r32'; attempt = 1; headSha = $sha; jobs = @() } } else { [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'r32'; attempt = 1; headSha = $sha; jobs = @((& $newJob 'Candidate' 'success')) } } }
  $script:ghCalls.Clear()
  Expect ((Invoke-ReleaseRun $sha 'main' 'v9.9.9' 'candidate' @{ nightly_run = '10'; previous = 'v9.9.8' }) -eq 32) 'none: one is started, found and waited for'
  Expect (@($script:ghCalls | Where-Object { $_ -eq 'workflow run release.yml -R StayArrwhile/StayArrwhile --ref main -f version=v9.9.9 -f stage=candidate -f nightly_run=10 -f previous=v9.9.8' }).Count -eq 1) 'started on main, with the version, the stage, the Nightly and the previous release'
  $script:onDispatch = $null
  # A failed one stops the release with its link and what to do; it isn't started over.
  $script:ghRuns['release.yml'] = @(& $rel 33 'completed' 'failure' (& $T 'v9.9.9' 'assets' '' '') 'v9.9.9')
  $script:ghRun['33'] = [pscustomobject]@{ status = 'completed'; conclusion = 'failure'; url = 'r33'; attempt = 1; headSha = $sha; jobs = @((& $newJob 'Assets' 'failure')) }
  $script:ghCalls.Clear()
  Expect-Throw { Invoke-ReleaseRun $sha 'v9.9.9' 'v9.9.9' 'assets' @{} 'release the next patch' } 'r33[\s\S]*release the next patch[\s\S]*Re-run failed jobs' 'a failed run: its link, the fix, and Re-run failed jobs'
  Expect (-not ($script:ghCalls | Where-Object { $_ -like 'workflow run*' })) 'a failed run is not started over'
  # A run whose stage job was skipped, or that built another commit, doesn't count.
  $script:ghRun['33'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'r33'; attempt = 1; headSha = $sha; jobs = @((& $newJob 'Assets' 'skipped')) }
  Expect-Throw { Invoke-ReleaseRun $sha 'v9.9.9' 'v9.9.9' 'assets' } "didn't pass" 'a passed run whose stage was skipped doesn''t count'
  $script:ghRun['33'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'r33'; attempt = 1; headSha = ('b' * 40); jobs = @((& $newJob 'Assets' 'success')) }
  Expect-Throw { Invoke-ReleaseRun $sha 'v9.9.9' 'v9.9.9' 'assets' } 'ran on bbbbbbb, not aaaaaaa' 'a run that built another commit doesn''t count'

  Write-Host 'Picking up after the tag: the candidate that passed before it, never a new one'
  $script:ghCalls.Clear()
  $script:ghRuns['release.yml'] = @((& $rel 41 'completed' 'failure' (& $T 'v9.9.9' 'candidate' '11' 'v9.9.8') 'main'), (& $rel 40 'completed' 'success' (& $T 'v9.9.9' 'candidate' '10' 'v9.9.8') 'main'))
  $script:ghRun['41'] = [pscustomobject]@{ status = 'completed'; conclusion = 'failure'; url = 'r41'; attempt = 1; headSha = $sha; jobs = @((& $newJob 'Candidate' 'failure')) }
  $script:ghRun['40'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'r40'; attempt = 1; headSha = $sha; jobs = @((& $newJob 'Candidate' 'success')) }
  Expect ((Get-PassedReleaseRun $sha 'main' 'v9.9.9' 'candidate') -eq 40) 'the candidate that passed on this commit is found, past a later one that failed'
  Expect (-not ($script:ghCalls | Where-Object { $_ -like 'workflow run*' })) 'and nothing is started'
  foreach ($case in @(
      @{ What = 'none at all'; Runs = @(); Run = $null },
      @{ What = 'only a failed one'; Runs = @(& $rel 41 'completed' 'failure' (& $T 'v9.9.9' 'candidate' '10' 'v9.9.8') 'main'); Run = $null },
      @{ What = 'one still running'; Runs = @(& $rel 42 'in_progress' '' (& $T 'v9.9.9' 'candidate' '10' 'v9.9.8') 'main'); Run = $null },
      @{ What = 'one on a work branch'; Runs = @(& $rel 43 'completed' 'success' (& $T 'v9.9.9' 'candidate' '10' 'v9.9.8') 'work/x'); Run = $null },
      @{ What = 'another version''s'; Runs = @(& $rel 44 'completed' 'success' (& $T 'v9.9.8' 'candidate' '10' 'v9.9.7') 'main'); Run = $null },
      @{ What = 'one whose Candidate job was skipped'; Runs = @(& $rel 45 'completed' 'success' (& $T 'v9.9.9' 'candidate' '10' 'v9.9.8') 'main'); Run = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'r45'; attempt = 1; headSha = $sha; jobs = @((& $newJob 'Candidate' 'skipped')) } },
      @{ What = 'one that built another commit'; Runs = @(& $rel 46 'completed' 'success' (& $T 'v9.9.9' 'candidate' '10' 'v9.9.8') 'main'); Run = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'r46'; attempt = 1; headSha = ('b' * 40); jobs = @((& $newJob 'Candidate' 'success')) } })) {
    $script:ghRuns['release.yml'] = $case.Runs
    if ($case.Run) { $script:ghRun["$($case.Runs[0].databaseId)"] = $case.Run }
    Expect ((Get-PassedReleaseRun $sha 'main' 'v9.9.9' 'candidate') -eq 0) "$($case.What): none passed (the release stops)"
  }

  Write-Host 'A run started with other inputs is never taken for this one'
  Expect ((Get-ReleaseRunTitle 'v9.9.9' 'candidate' @{ nightly_run = '10'; previous = 'v9.9.8' }) -eq 'Release v9.9.9, candidate (nightly 10, previous v9.9.8)') 'its name says its inputs, as release.yml''s run-name writes them'
  Expect ((Get-ReleaseRunTitle 'v9.9.9-rehearsal' 'rehearsal' @{}) -eq 'Release v9.9.9-rehearsal, rehearsal (nightly none, previous default)') 'and says when it had none'
  # A failed run started by hand with another Nightly: not this release's, so it doesn't stop it; one is started.
  $script:ghRuns['release.yml'] = @(& $rel 50 'completed' 'failure' (& $T 'v9.9.9' 'candidate' '9' 'v9.9.8') 'main')
  $script:ghRun['50'] = [pscustomobject]@{ status = 'completed'; conclusion = 'failure'; url = 'r50'; attempt = 1; headSha = $sha; jobs = @((& $newJob 'Candidate' 'failure')) }
  $script:onDispatch = { $script:ghRuns['release.yml'] = @((& $rel 51 'queued' '' (& $T 'v9.9.9' 'candidate' '10' 'v9.9.8') 'main'), (& $rel 50 'completed' 'failure' (& $T 'v9.9.9' 'candidate' '9' 'v9.9.8') 'main')) }
  $script:ghRun['51'] = [pscustomobject]@{ status = 'completed'; conclusion = 'success'; url = 'r51'; attempt = 1; headSha = $sha; jobs = @((& $newJob 'Candidate' 'success')) }
  $script:ghCalls.Clear()
  Expect ((Invoke-ReleaseRun $sha 'main' 'v9.9.9' 'candidate' @{ nightly_run = '10'; previous = 'v9.9.8' }) -eq 51) 'a failed run with other inputs: a new one is started and used'
  Expect (@($script:ghCalls | Where-Object { $_ -like 'workflow run release.yml*' }).Count -eq 1) 'started once'
  $script:onDispatch = $null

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

  Write-Host 'The previous release: the newest with a published release, passing over one given up'
  $git2 = Join-Path $tmp 'git2'
  New-Item -ItemType Directory -Path $git2 | Out-Null
  $savedRepo = $repo
  try {
    $repo = $git2
    $null = Quiet { git -C $git2 init -q }
    $commits = @{}
    foreach ($t in @('v1.0.0', 'v1.0.1', 'v1.0.2', 'v1.0.3')) {
      $null = Quiet { git -C $git2 -c user.name=t -c user.email=t@test.invalid commit -q --allow-empty -m $t }
      $null = Quiet { git -C $git2 tag $t }
      $commits[$t] = Git-Out rev-parse HEAD
    }
    $null = Quiet { git -C $git2 -c user.name=t -c user.email=t@test.invalid commit -q --allow-empty -m next }
    $published = [pscustomobject]@{ isDraft = $false; assets = @() }
    $script:ghReleases = @{ 'v1.0.0' = $published; 'v1.0.1' = $published; 'v1.0.2' = $null; 'v1.0.3' = [pscustomobject]@{ isDraft = $true; assets = @() } }
    Expect ((Get-PreviousRelease 'v1.0.4') -eq 'v1.0.1') 'v1.0.3 (a draft) and v1.0.2 (no release: given up after its tag) are passed over'
    Expect ((Get-PreviousRelease 'v1.0.3' $commits['v1.0.3']) -eq 'v1.0.1') 'from the release commit itself, not HEAD (picking up after main moved on)'
    $script:ghReleases['v1.0.2'] = $published
    Expect ((Get-PreviousRelease 'v1.0.4') -eq 'v1.0.2') 'published after all: it counts'
    $script:ghReleases = @{ 'v1.0.0' = $null; 'v1.0.1' = $null; 'v1.0.2' = $null; 'v1.0.3' = $null }
    Expect ((Get-PreviousRelease 'v1.0.4') -eq '') 'none published: none (the release says to pass -Previous)'
    # gh couldn't say: never taken for "no release" (which would pass over a real one).
    $script:ghReleases = @{ 'v1.0.3' = 'HTTP 502: Bad Gateway (https://api.github.com/graphql)'; 'v1.0.2' = $published }
    Expect-Throw { Get-PreviousRelease 'v1.0.4' } "Couldn't ask GitHub whether v1\.0\.3 has a published release" 'a gh hiccup on one stops it, rather than passing over that release'

    Write-Host 'Files read from a commit as it holds them, byte for byte (the notes have letters outside ASCII)'
    $notesText = "## Fixed`n`n- Pok$([char]0x00E9)mon the Movie 2000 keeps its year $([char]0x2014) and an arrow $([char]0x2192) too.`n"
    $notesBytes = (New-Object Text.UTF8Encoding $false).GetBytes($notesText)
    New-Item -ItemType Directory -Force -Path (Join-Path $git2 'release/v1.0.4') | Out-Null
    [IO.File]::WriteAllBytes((Join-Path $git2 'release/v1.0.4/notes.md'), $notesBytes)
    $null = Quiet { git -C $git2 -c core.autocrlf=false add release }
    $null = Quiet { git -C $git2 -c user.name=t -c user.email=t@test.invalid commit -q -m notes }
    $at = Git-Out rev-parse HEAD
    $read = Read-GitBlob $at 'release/v1.0.4/notes.md'
    Expect ($null -ne $read -and $read.Length -eq $notesBytes.Length -and [Convert]::ToBase64String($read) -eq [Convert]::ToBase64String($notesBytes)) "the notes' $($notesBytes.Length) bytes come back as they are (got $(if ($read) { $read.Length } else { 'none' }))"
    Expect ((Read-GitText $at 'release/v1.0.4/notes.md') -eq $notesText) 'and as text, read as UTF-8: e acute, the dash and the arrow intact'
    Expect ($null -eq (Read-GitBlob $at 'release/v1.0.4/no-such.md')) 'a file the commit lacks: none'
    Expect ((Read-GitText $at 'no/such/file') -eq '') 'as text: empty'
  } finally { $repo = $savedRepo; $script:ghReleases = $null }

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
    $t8 = Get-RemoteTag 'v9.9.8'
    Expect ($t8.State -eq 'yes' -and $t8.Commit -eq (Git-Out rev-parse 'v9.9.8^{commit}')) 'and which commit it names (picking up after main moved on reads it)'
    Expect ((Get-RemoteTag 'v9.9.5').State -eq 'no') 'a tag not there: no'
    $Remote = 'nowhere'
    $null = Quiet { git -C $git remote add nowhere (Join-Path $tmp 'missing.git') }
    Expect ((Get-RemoteTagState 'v9.9.7' $head) -eq 'unknown') 'a remote that can''t be asked: unknown (kept as maybe pushed)'
  } finally { $repo = $savedRepo; $Remote = $savedRemote }

  Write-Host 'Reading the published image as anyone: HTTPS, an anonymous token, no Docker'
  $script:web = New-Object System.Collections.Generic.List[object]
  $D = 'sha256:' + ('e' * 64)
  function Invoke-RestMethod { param($Uri, [switch]$UseBasicParsing, $TimeoutSec) $script:web.Add([pscustomobject]@{ Uri = $Uri; Headers = $null }); return [pscustomobject]@{ token = 'anonymous-token' } }
  function Invoke-WebRequest {
    param($Uri, $Method, $Headers, [switch]$UseBasicParsing, $TimeoutSec)
    $script:web.Add([pscustomobject]@{ Uri = $Uri; Method = $Method; Headers = $Headers })
    if ($Uri -like '*/manifests/missing') { throw 'The remote server returned an error: (404) Not Found.' }
    return [pscustomobject]@{ Headers = @{ 'Docker-Content-Digest' = $D } }
  }
  try {
    Expect ((Get-RegistryDigest 'docker.io/stayarrwhile/stayarrwhile' 'v9.9.9') -eq $D) 'Docker Hub: the digest is read'
    Expect ($script:web[0].Uri -eq 'https://auth.docker.io/token?service=registry.docker.io&scope=repository:stayarrwhile/stayarrwhile:pull') 'with an anonymous pull token from Docker Hub'
    Expect ($script:web[1].Uri -eq 'https://registry-1.docker.io/v2/stayarrwhile/stayarrwhile/manifests/v9.9.9' -and $script:web[1].Method -eq 'HEAD') 'a HEAD of the tag''s manifest'
    Expect ($script:web[1].Headers.Authorization -eq 'Bearer anonymous-token' -and $script:web[1].Headers.Accept -match 'image\.index\.v1\+json') 'that token only, asking for the manifest list'
    $script:web.Clear()
    Expect ((Get-RegistryDigest 'ghcr.io/stayarrwhile/stayarrwhile' 'v9.9.9') -eq $D) 'ghcr.io: the digest is read'
    Expect ($script:web[0].Uri -eq 'https://ghcr.io/token?scope=repository:stayarrwhile/stayarrwhile:pull' -and $script:web[1].Uri -eq 'https://ghcr.io/v2/stayarrwhile/stayarrwhile/manifests/v9.9.9') 'from ghcr.io''s own token and manifest'
    Expect ((Get-RegistryDigest 'ghcr.io/stayarrwhile/stayarrwhile' 'missing') -eq '') 'a tag it can''t read: empty (the release says what to check)'
  } finally {
    Remove-Item Function:\Invoke-RestMethod, Function:\Invoke-WebRequest
  }

  Write-Host 'Before the tag: Images will publish it, and anyone can read both registries'
  $script:ghVariable = 'true'
  Expect ((Get-PublishImagesWhy) -eq '') 'PUBLISH_IMAGES true: nothing to say'
  $script:ghVariable = 'false'
  Expect ((Get-PublishImagesWhy) -match "is 'false', not true") 'false: it says so'
  $script:ghVariable = $null
  Expect ((Get-PublishImagesWhy) -match "couldn't read the repo variable") 'unreadable: it says so'
  # Docker Hub's sign-in: its two secrets' names, the repo's or the registries Environment's.
  $script:ghSecrets = @('DOCKERHUB_USERNAME', 'DOCKERHUB_TOKEN', 'OTHER')
  $script:ghEnvSecrets = $null
  Expect ((Get-HubSecretsWhy) -eq '') 'both among the repo''s secrets: nothing to say'
  $script:ghSecrets = @('DOCKERHUB_USERNAME')
  Expect ((Get-HubSecretsWhy) -match 'DOCKERHUB_TOKEN missing') 'one missing: it names it'
  $script:ghEnvSecrets = @('DOCKERHUB_TOKEN')
  Expect ((Get-HubSecretsWhy) -eq '') 'the other in the registries Environment: both there'
  $script:ghSecrets = $null
  $script:ghEnvSecrets = $null
  Expect ((Get-HubSecretsWhy) -match "couldn't list the repo's secrets") 'none can be listed: it says so (never "there")'
  $script:ghSecrets = @('DOCKERHUB_USERNAME', 'DOCKERHUB_TOKEN')
  # The registries, from stand-ins: the token, the tag's manifest, Docker Hub's API (an error's message is its status here).
  $script:http = @{}
  function Get-HttpStatus($err) { return [int]"$($err.Exception.Message)" }
  function Invoke-RestMethod { param($Uri, [switch]$UseBasicParsing, $TimeoutSec) $c = $script:http['token']; if ($c -and $c -ne 200) { throw "$c" }; return [pscustomobject]@{ token = 't' } }
  function Invoke-WebRequest {
    param($Uri, $Method, $Headers, [switch]$UseBasicParsing, $TimeoutSec)
    $c = if ($Uri -like 'https://hub.docker.com/*') { $script:http['hubapi'] } else { $script:http['head'] }
    if ($c -ne 200) { throw "$c" }
    return [pscustomobject]@{ StatusCode = 200 }
  }
  try {
    $hubRepo = 'docker.io/stayarrwhile/stayarrwhile'
    $ghcrRepo = 'ghcr.io/stayarrwhile/stayarrwhile'
    foreach ($case in @(
        @{ Http = @{ head = 404 }; Repo = $hubRepo; Want = 'missing'; What = 'the repository answers anyone, no such tag yet' },
        @{ Http = @{ head = 200 }; Repo = $hubRepo; Want = 'present'; What = 'the tag is there already' },
        @{ Http = @{ head = 401; hubapi = 404 }; Repo = $hubRepo; Want = 'absent'; What = 'Docker Hub refuses (401), and its API has no such repository: the first publish' },
        @{ Http = @{ head = 401; hubapi = 200 }; Repo = $hubRepo; Want = 'unreadable'; Why = 'make it public'; What = 'Docker Hub refuses, and its API has the repository: private' },
        @{ Http = @{ head = 500 }; Repo = $hubRepo; Want = 'unreadable'; Why = 'answered 500'; What = 'a registry that errs' })) {
      $script:http = $case.Http
      $s = Get-RegistryReadState $case.Repo 'v9.9.9'
      Expect ($s.State -eq $case.Want -and (-not $case.Why -or $s.Why -match $case.Why)) "$($case.What): $($s.State) $($s.Why)"
    }
    $script:http = @{ token = 403 }
    $script:ghApi = @{ 'orgs/stayarrwhile' = @{ Code = 0; Text = '{}' } }
    Expect ((Get-RegistryReadState $ghcrRepo 'v9.9.9').State -eq 'absent') 'ghcr.io refuses (403), and GitHub has no such package: the first publish'
    $script:ghApi['orgs/stayarrwhile/packages/container/stayarrwhile'] = @{ Code = 0; Text = '{}' }
    Expect ((Get-RegistryReadState $ghcrRepo 'v9.9.9').Why -match 'make it public') 'the package is there, but private: unreadable, make it public'
    $script:ghApi['orgs/stayarrwhile/packages/container/stayarrwhile'] = @{ Code = 1; Text = 'gh: You need at least read:packages scope to list packages. (HTTP 403)' }
    Expect ((Get-RegistryReadState $ghcrRepo 'v9.9.9').Why -match 'gh auth refresh -h github.com -s read:packages') 'gh may not read packages: unreadable, and how to let it'
    $script:ghApi = @{}
    Expect ((Get-RegistryReadState $ghcrRepo 'v9.9.9').State -eq 'unreadable') 'no organisation to ask about: unreadable (never taken for absent)'
    # The whole check: plain-words stops before the tag; a rehearsal only says so.
    $script:ghVariable = 'false'
    $script:http = @{ head = 404 }
    Expect-Throw { Test-PublishReady 'v9.9.9' } "PUBLISH_IMAGES is 'false'" 'PUBLISH_IMAGES false: the release stops before the tag'
    $script:ghVariable = 'true'
    $script:http = @{ head = 200 }
    Expect-Throw { Test-PublishReady 'v9.9.9' } 'already has v9\.9\.9' 'a registry already has the version: it stops'
    $script:http = @{ head = 500 }
    Expect-Throw { Test-PublishReady 'v9.9.9' } "can't be read as anyone would read it" 'a registry that can''t be read: it stops'
    $script:http = @{ head = 404 }
    $script:ghSecrets = @('DOCKERHUB_USERNAME')
    Expect-Throw { Test-PublishReady 'v9.9.9' } 'DOCKERHUB_TOKEN missing[\s\S]*Nothing was tagged' 'a Docker Hub secret missing: it stops before the tag'
    $script:ghSecrets = @('DOCKERHUB_USERNAME', 'DOCKERHUB_TOKEN')
    $script:passed.Clear()
    Test-PublishReady 'v9.9.9'
    Expect ($script:passed.Count -eq 4) 'PUBLISH_IMAGES true, Docker Hub''s secrets there and both registries readable: four checks pass'
    $script:ghVariable = 'false'
    Test-PublishReady 'v9.9.9' -Report
    Expect $true 'a rehearsal reports, and goes on'
  } finally {
    Remove-Item Function:\Invoke-RestMethod, Function:\Invoke-WebRequest, Function:\Get-HttpStatus
    $script:ghVariable = $null
    $script:ghApi = @{}
  }

  Write-Host 'The image check people are shown'
  $line = Get-KeylessVerifyLine 'docker.io/stayarrwhile/stayarrwhile:v9.9.9'
  Expect ($line -eq ("cosign verify docker.io/stayarrwhile/stayarrwhile:v9.9.9 --certificate-identity-regexp '" + $script:KeylessIdentity + "' --certificate-oidc-issuer https://token.actions.githubusercontent.com")) 'the whole command, the identity in single quotes'
  $at = { param($ref) "https://github.com/StayArrwhile/StayArrwhile/.github/workflows/images.yml@$ref" }
  $id = [regex]$script:KeylessIdentity
  Expect ($id.IsMatch((& $at 'refs/tags/v9.9.9')) -and $id.IsMatch((& $at 'refs/heads/main'))) 'it takes a release tag and main'
  Expect (-not $id.IsMatch((& $at 'refs/heads/work/x')) -and -not $id.IsMatch((& $at 'refs/tags/v9.9.9x'))) 'not another branch, nor a tag that only starts like one'

  Write-Host 'The files the assets run made: whole, all there, naming the image'
  $files = Join-Path $tmp 'release'
  New-Item -ItemType Directory -Path $files | Out-Null
  $name = 'stayarrwhile-v9.9.9-windows-amd64'
  foreach ($zip in @($name, "$name-offline")) {
    $src = Join-Path $tmp "zip-$zip"
    New-Item -ItemType Directory -Path $src | Out-Null
    [IO.File]::WriteAllText((Join-Path $src 'bundle.json'), (@{ version = 'v9.9.9'; imageDigest = $D } | ConvertTo-Json))
    [IO.File]::WriteAllText((Join-Path $src 'install.ps1'), '# install')
    [IO.Compression.ZipFile]::CreateFromDirectory($src, (Join-Path $files "$zip.zip"))
  }
  foreach ($f in @('stayarrwhile-v9.9.9-security.md', 'stayarrwhile-v9.9.9-security.json', "$name-sbom-image.cdx.json", "$name-sbom-binary.cdx.json")) { [IO.File]::WriteAllText((Join-Path $files $f), "$f`n") }
  [IO.File]::WriteAllText((Join-Path $files "$name-image-digest.txt"), "docker.io/stayarrwhile/stayarrwhile@$D`nghcr.io/stayarrwhile/stayarrwhile@$D`n")
  $list = @(Get-ChildItem -File $files | Sort-Object Name | ForEach-Object { [pscustomobject]@{ name = $_.Name; sha256 = (Get-FileHash -Algorithm SHA256 $_.FullName).Hash.ToLower(); bytes = $_.Length } })
  $info = [pscustomobject]@{ version = 'v9.9.9'; commit = $sha; digest = $D; files = $list }
  $shipped = Test-ReleaseFiles $files $info 'v9.9.9' $sha
  Expect ($shipped.Count -eq 7 -and (Split-Path $shipped[0] -Leaf) -eq "$name.zip") 'every file is here, whole: the seven a release ships'
  Expect ((Test-ReleaseDigest $files $info 'v9.9.9' -Rehearsal) -eq $D) 'both zips'' bundle.json and the digest file name release.json''s image'
  $info.digest = 'sha256:' + ('f' * 64)
  Expect-Throw { Test-ReleaseDigest $files $info 'v9.9.9' -Rehearsal } 'bundle\.json names' 'a zip that names another image stops it'
  $info.digest = $D
  [IO.File]::WriteAllText((Join-Path $files 'stayarrwhile-v9.9.9-security.md'), "changed`n")
  Expect-Throw { Test-ReleaseFiles $files $info 'v9.9.9' $sha } 'SHA-256[\s\S]*Different: stayarrwhile-v9\.9\.9-security\.md' 'a file that isn''t what the run made stops it'
  [IO.File]::WriteAllText((Join-Path $files 'extra.txt'), "x`n")
  Expect-Throw { Test-ReleaseFiles $files $info 'v9.9.9' $sha } 'Not listed: extra\.txt' 'a file the run didn''t list stops it'
  Expect-Throw { Test-ReleaseFiles $files ([pscustomobject]@{ version = 'v9.9.9'; commit = ('b' * 40); files = $list }) 'v9.9.9' $sha } "release\.json is v9\.9\.9's" 'another commit''s files stop it'

  Write-Host 'The draft: made, or made whole after a run that stopped half way'
  $assetFiles = @((Join-Path $files "$name.zip"), (Join-Path $files "$name-image-digest.txt"))
  $script:ghRelease = $null
  $script:ghCalls.Clear()
  Publish-Draft 'v9.9.9' 'docs/releases/v9.9.9/notes.md' $assetFiles
  Expect (@($script:ghCalls | Where-Object { $_ -like 'release create v9.9.9 -R StayArrwhile/StayArrwhile --draft --prerelease --verify-tag --title StayArrwhile v9.9.9 - `[Alpha`] --notes-file docs/releases/v9.9.9/notes.md *' }).Count -eq 1) 'none yet: a draft pre-release, from the tag, with the notes and every file'
  # A draft is there already (an earlier run's create stopped half way): its text again, every file again.
  $script:ghRelease = [pscustomobject]@{ isDraft = $true; assets = @([pscustomobject]@{ name = "$name.zip" }) }
  $script:ghCalls.Clear()
  Publish-Draft 'v9.9.9' 'docs/releases/v9.9.9/notes.md' $assetFiles
  Expect (@($script:ghCalls | Where-Object { $_ -like 'release create*' }).Count -eq 0) 'a draft there already: not made again'
  Expect (@($script:ghCalls | Where-Object { $_ -like 'release edit v9.9.9 *--draft --prerelease*--notes-file docs/releases/v9.9.9/notes.md' }).Count -eq 1) 'its title and notes set again'
  Expect (@($script:ghCalls | Where-Object { $_ -like 'release upload v9.9.9 -R StayArrwhile/StayArrwhile --clobber *' }).Count -eq 1) 'every file uploaded again, replacing those there'
  $script:ghRelease = [pscustomobject]@{ isDraft = $false; assets = @() }
  Expect-Throw { Publish-Draft 'v9.9.9' 'notes.md' $assetFiles } 'already published' 'a published release stops it'
  $script:ghRelease = $null
  $script:ghFail = @('release upload*')
  $script:ghRelease = [pscustomobject]@{ isDraft = $true; assets = @() }
  Expect-Throw { Publish-Draft 'v9.9.9' 'notes.md' $assetFiles } 'files stay in dist.*run this command again' 'an upload that fails: the files stay, run it again'
  $script:ghFail = @()
} finally {
  Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
if ($script:failures) { Write-Host "release tools: $($script:failures) failed"; exit 1 }
Write-Host 'release tools: all passed'
exit 0
