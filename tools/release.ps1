<#
.SYNOPSIS
  Cuts a StayArrwhile release with one command: checks, tag, image, Windows
  bundle, tests, secret scan, push, summary, clean-up.

.DESCRIPTION
  Run it on the build PC, in the main checkout, when everything for the
  release is committed and pushed:

    0. Takes the build PC's lock, the folder
       %LOCALAPPDATA%\StayArrwhile\locks\e2e.lock (one e2e, media or release
       run at a time), and gives it back at the end.
    1. Refuses unless the tree is clean, HEAD is on main and matches the
       remote, the version is bumped everywhere, the release notes exist and
       the tag is new.
    2. Scans the commits since the previous release for the keys in
       secrets.txt and .dev\tmdb.key. It never prints them.
    3. Makes sure CI is green for exactly this commit. A green Nightly
       (.github/workflows/nightly.yml) or an earlier run of this command
       leaves an image stayarrwhile-ci:<commit>; ci.yml's Full keeps only
       stayarrwhile-ci-full, which this doesn't reuse (F35 stage 1). If
       there is one for HEAD, it is reused. If not, it says why, runs the
       pre-flight first (tools\preflight.mjs: lint, unit tests and the
       browser specs for what changed, in minutes), then CI itself
       (deploy\ci.Dockerfile).
    4. Creates the annotated tag.
    5. Builds the image and the Windows bundle from a clean worktree at the
       tag (deploy\windows\build-bundle.ps1).
    6. Smoke-tests the image, then tests the bundle: a fresh install, and an
       upgrade from the previous release's bundle, both with
       -LocalMediaForTest under throwaway names and ports.
       Then the security checks (field notes F27): CI's code scans,
       gitleaks over the commits, Trivy, SBOMs, ZAP and the egress test on
       the image, judged by tools\secreport against
       deploy\security\allowlist.yaml; the report and the SBOMs go beside the
       bundle and into it; the SHA256SUMS of everything that ships is signed
       with the project's key (tools\security\signing.ps1; the owner makes it
       once with tools\signing-setup.ps1).
    7. Pushes the tag (only the tag).
    8. Prints the summary: zip path, size, SHA-256 and the checks passed.
    9. Removes everything it created except the release itself (the tag, the
       image stayarrwhile:<version> and dist\stayarrwhile-<version>-...).

  If anything fails before the push, the tag, image and bundle it made are
  removed too, so the run can simply be repeated.

  It never touches the real install (the container and volumes named
  stayarrwhile, port 6262, C:\StayArrwhile), the media share, the old *arr
  apps or the update gist. Its test installs use an empty Docker volume in
  place of the share. Nothing but the git remote is contacted.

.PARAMETER Version
  The release to cut, for example v0.2.3.

.PARAMETER Summary
  One line for the tag's message, after "StayArrwhile <version> (pre-release): ".

.PARAMETER Previous
  The release to test the upgrade from. Default: the newest tag before this one.

.PARAMETER Rehearse
  Run everything except the push, from any branch, under a throwaway tag
  (<version>-rehearsal), and leave nothing behind: no tag, image or bundle.
  For trying the release before it is merged.

.PARAMETER SkipCi
  Only with -Rehearse: don't check or run CI. For trying this command
  itself. A real release can't skip CI.

.PARAMETER Preflight
  Run only the pre-flight (tools\preflight.mjs) on the working tree, then
  stop: no version, tag or image needed. For before a commit or a push.

.PARAMETER SkipPreflight
  Don't run the pre-flight before running CI here (CI covers all of it,
  in about 16 minutes more).

.PARAMETER SkipSigning
  Only with -Rehearse: don't sign the checksums (for a PC without the key).
  A real release is always signed: without the key it stops and says to
  run tools\signing-setup.ps1 first.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File tools\release.ps1 -Version v0.2.3 -Summary "release hardening"
.EXAMPLE
  powershell -ExecutionPolicy Bypass -File tools\release.ps1 -Version v0.2.3 -Rehearse
.EXAMPLE
  powershell -ExecutionPolicy Bypass -File tools\release.ps1 -Preflight
#>
[CmdletBinding()]
param(
  [string]$Version = '',
  [string]$Summary = '',
  [string]$Previous = '',
  # The previous release's bundle. Default: dist\stayarrwhile-<previous>-windows-amd64.zip.
  [string]$PreviousBundle = '',
  [string]$Remote = 'origin',
  [switch]$Rehearse,
  [switch]$SkipCi,
  [switch]$Preflight,
  [switch]$SkipPreflight,
  [switch]$SkipSigning
)

$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$stamp = (Get-Date).ToString('MMddHHmmss')
$started = Get-Date

# --- small helpers -----------------------------------------------------------

$script:passed = New-Object System.Collections.Generic.List[string]
$script:steps = New-Object System.Collections.Generic.List[object]
function Step([string]$text) {
  $script:steps.Add([pscustomobject]@{ Name = $text; At = Get-Date })
  Write-Host ''; Write-Host "==> $text" -ForegroundColor Cyan
}
# How long each step took, for the summary (field notes item 66 measures them).
function Step-Times {
  for ($i = 0; $i -lt $script:steps.Count; $i++) {
    $end = if ($i + 1 -lt $script:steps.Count) { $script:steps[$i + 1].At } else { Get-Date }
    $s = [int]($end - $script:steps[$i].At).TotalSeconds
    Say ('  {0,2}:{1:00}  {2}' -f [math]::Floor($s / 60), ($s % 60), $script:steps[$i].Name)
  }
}
function Say([string]$text) { Write-Host "  $text" }
function Passed([string]$text) { $script:passed.Add($text); Write-Host "  ok   $text" -ForegroundColor Green }
function Stop-Release([string]$text, [string]$fix = '') {
  if ($fix) { throw "$text`n  $fix" }
  throw $text
}
function Check([bool]$ok, [string]$what, [string]$detail = '') {
  if ($ok) { Passed $what } else { Stop-Release "Failed: $what." $detail }
}
# Runs a command whose stderr isn't an error (git and docker chat there).
function Quiet([scriptblock]$command) { $ErrorActionPreference = 'Continue'; & $command 2>$null }
function Git-Out {
  $a = $args
  $out = Quiet { git -C $repo @a }
  return ((@($out) | ForEach-Object { "$_" }) -join "`n").Trim()
}
# The main checkout: where dist\ and the owner's secrets files are, also when
# this runs from a worktree.
function Main-Checkout { return ((Git-Out worktree list --porcelain) -split "`n")[0] -replace '^worktree ', '' }
function Free-Port {
  $l = New-Object System.Net.Sockets.TcpListener([System.Net.IPAddress]::Loopback, 0)
  $l.Start(); $port = $l.LocalEndpoint.Port; $l.Stop()
  return $port
}

# --- the build PC's lock, the pre-flight and green CI --------------------------

# One e2e, media or release run at a time on this PC: they share fixed
# addresses, C:\stayarr-demo, Docker and the CPU. The lock is the folder
# %LOCALAPPDATA%\StayArrwhile\locks\e2e.lock (making a folder fails if it
# exists), with owner.txt inside; giving it back removes owner.txt, then
# the empty folder. A caller that already holds it says so with
# E2E_LOCK_HELD=1.
$lockDir = Join-Path $env:LOCALAPPDATA 'StayArrwhile\locks\e2e.lock'
$script:lockTaken = $false
function Take-Lock {
  if ($env:E2E_LOCK_HELD -eq '1') { Say "The caller holds $lockDir (E2E_LOCK_HELD=1)."; return }
  $made = $false
  $null = New-Item -ItemType Directory -Force -Path (Split-Path $lockDir)
  try { $null = New-Item -ItemType Directory -Path $lockDir -ErrorAction Stop; $made = $true } catch { $made = $false }
  if (-not $made) {
    $who = ''
    try { $who = ([IO.File]::ReadAllText((Join-Path $lockDir 'owner.txt'))).Trim() } catch { $who = '' }
    Stop-Release "$lockDir is held$(if ($who) { " by: $who" })." 'Another e2e, media or release run is using this PC. Wait until it is gone. If you hold it yourself, set E2E_LOCK_HELD=1.'
  }
  $script:lockTaken = $true
  [IO.File]::WriteAllText((Join-Path $lockDir 'owner.txt'), "tools\release.ps1 $(if ($Preflight) { '-Preflight' } else { $Version }) (pid $PID) $((Get-Date).ToString('s'))`r`n")
  Passed "Took the build PC's lock ($lockDir)"
}
function Drop-Lock {
  if ($script:lockTaken) {
    Remove-Item -Force -LiteralPath (Join-Path $lockDir 'owner.txt') -ErrorAction SilentlyContinue
    Remove-Item -Force -LiteralPath $lockDir -ErrorAction SilentlyContinue
    $script:lockTaken = $false
  }
}

# The pre-flight: lint, unit tests and the browser specs for what changed
# since the last release, in minutes (tools\preflight.mjs).
function Run-Preflight {
  Step 'Pre-flight: generated code, lint, unit tests, the web build, the browser specs for what changed'
  $held = $env:E2E_LOCK_HELD
  $env:E2E_LOCK_HELD = '1'
  try {
    Push-Location $repo
    try { & node (Join-Path $repo 'tools\preflight.mjs') } finally { Pop-Location }
    $code = $LASTEXITCODE
  } finally {
    $env:E2E_LOCK_HELD = $held
  }
  if ($code -ne 0) { Stop-Release 'The pre-flight failed.' 'Its summary above says which checks failed. Fix them, commit, and run this again.' }
  Passed 'The pre-flight passed'
}

# What a CI image says it passed: the full commit, or nothing if there is no such image.
function Ci-Green([string]$image) {
  $null = Quiet { docker image inspect $image }
  if ($LASTEXITCODE -ne 0) { return '' }
  return "$(Quiet { docker run --rm --entrypoint cat $image /ci-green })".Trim()
}
function Ci-Created([string]$image) {
  $at = Quiet { docker image inspect -f '{{.Created}}' $image }
  try { return ([datetime]"$at".Trim()).ToLocalTime().ToString('d MMM HH:mm') } catch { return '' }
}

# A throwaway password for the test installs' owner account. It exists only
# in this process and in containers this script removes.
$testPassword = 'release test ' + [guid]::NewGuid().ToString('N')

# The CI image that passed this commit (step 3).
$greenImage = ''

# Signing the checksums (field notes F27): cosign, the project's own key, offline.
. (Join-Path $PSScriptRoot 'security\signing.ps1')
# The bundle's privacy check (field notes item 110): nothing that ships names the owner's setup.
. (Join-Path $PSScriptRoot 'security\bundle-pii.ps1')

# gitleaks, the official image pinned by digest (field notes F27; the other
# scanners are pinned in deploy\ci.Dockerfile and tools\security\image-checks.mjs).
$gitleaksImage = 'zricethezav/gitleaks:v8.30.1@sha256:c00b6bd0aeb3071cbcb79009cb16a60dd9e0a7c60e2be9ab65d25e6bc8abbb7f'

# One signed-in web session against a test install.
function New-Api([int]$port) {
  return [pscustomobject]@{ Base = "http://127.0.0.1:$port"; Session = (New-Object Microsoft.PowerShell.Commands.WebRequestSession) }
}
function Invoke-Api($api, [string]$method, [string]$path, $body = $null) {
  $p = @{ Method = $method; Uri = ($api.Base + $path); WebSession = $api.Session; UseBasicParsing = $true; TimeoutSec = 60
    Headers = @{ Origin = $api.Base } }
  if ($null -ne $body) { $p.Body = ($body | ConvertTo-Json -Depth 6); $p.ContentType = 'application/json' }
  return Invoke-RestMethod @p
}
function New-Owner($api) {
  $null = Invoke-Api $api 'POST' '/api/v1/setup/owner' @{ displayName = 'Release Test'; username = 'releasetest'; email = 'release@test.invalid'; password = $testPassword }
}
function Enter-Owner($api) {
  $null = Invoke-Api $api 'POST' '/api/v1/auth/login' @{ username = 'releasetest'; password = $testPassword }
}
function Wait-Healthy([string]$container, [int]$seconds = 150) {
  $status = ''
  for ($i = 0; $i -lt ($seconds / 3); $i++) {
    $status = Quiet { docker inspect -f '{{.State.Health.Status}}' $container }
    if ($status -eq 'healthy' -or $status -eq 'unhealthy') { break }
    Start-Sleep -Seconds 3
  }
  return "$status"
}
function Error-Lines([string]$container) {
  $logs = Quiet { docker logs $container 2>&1 }
  return @($logs | Where-Object { "$_" -match '"level":"ERROR"|level=ERROR' }).Count
}
# -NonInteractive: any question (Read-Host) fails the run instead of waiting.
function Run-Script([string]$file, [string[]]$arguments, [switch]$NonInteractive) {
  $ErrorActionPreference = 'Continue'
  $ps = @('-NoProfile', '-ExecutionPolicy', 'Bypass')
  if ($NonInteractive) { $ps += '-NonInteractive' }
  $out = & powershell.exe @ps -File $file @arguments 2>&1 | ForEach-Object { "$_" }
  return [pscustomobject]@{ Code = $LASTEXITCODE; Text = ($out -join "`n") }
}

# --- what this run creates, for the clean-up ---------------------------------

$created = [ordered]@{
  Tag = ''; TagPushed = $false; Image = ''; BundleZip = ''; BundleDir = ''; Worktree = ''
  Temp = ''; Installs = @(); Containers = @(); Volumes = @(); Images = @(); Files = @()
}
function Remove-TestInstall([string]$name) {
  # Never the real install.
  if ($name -eq 'stayarrwhile' -or -not $name.StartsWith('stayarr-rel-')) { return }
  $null = Quiet { docker rm -f -v $name }
  $null = Quiet { docker volume rm "$name-config" "$name-media" }
  $null = Quiet { docker network rm "${name}_default" }
}
function Clean-Up([bool]$released) {
  Step 'Cleaning up'
  # A release stopped while "By the numbers" was still measuring.
  if ($script:numbers -and -not $script:numbers.HasExited) { Stop-Process -Id $script:numbers.Id -Force -ErrorAction SilentlyContinue }
  foreach ($n in $created.Installs) { Remove-TestInstall $n }
  foreach ($c in $created.Containers) { if ($c.StartsWith('stayarr-rel-')) { $null = Quiet { docker rm -f -v $c } } }
  foreach ($v in $created.Volumes) { if ($v.StartsWith('stayarr-rel-')) { $null = Quiet { docker volume rm $v } } }
  foreach ($i in $created.Images) { $null = Quiet { docker image rm $i } }
  if ($created.Worktree -and (Test-Path $created.Worktree)) {
    $null = Quiet { git -C $repo worktree remove --force $created.Worktree }
    $null = Quiet { git -C $repo worktree prune }
  }
  if ($created.Temp -and (Test-Path $created.Temp)) {
    try { Remove-Item -Recurse -Force $created.Temp } catch { Say "Couldn't remove $($created.Temp): $($_.Exception.Message)" }
  }
  if (-not $released) {
    # Not released: take back the tag, image and bundle, so the run can be repeated.
    if ($created.Tag -and -not $created.TagPushed) { $null = Quiet { git -C $repo tag -d $created.Tag } }
    if ($created.Image) { $null = Quiet { docker image rm $created.Image } }
    if ($created.BundleZip -and (Test-Path $created.BundleZip)) { Remove-Item -Force $created.BundleZip }
    if ($created.BundleDir -and (Test-Path $created.BundleDir)) { Remove-Item -Recurse -Force $created.BundleDir }
    foreach ($x in $created.Files) { if (Test-Path -LiteralPath $x) { Remove-Item -Force -LiteralPath $x } }
  }
  Drop-Lock
  Say 'Done.'
}

# --- the secret scan ---------------------------------------------------------

# The keys in the owner's secrets files, as search strings. Never printed,
# logged or passed on a command line.
function Get-SecretStrings([string]$root) {
  $found = New-Object System.Collections.Generic.List[object]
  foreach ($rel in @('secrets.txt', '.dev\tmdb.key')) {
    $file = Join-Path $root $rel
    if (-not (Test-Path $file)) { continue }
    $n = 0
    foreach ($line in [IO.File]::ReadAllLines($file)) {
      if ($line.TrimStart().StartsWith('#')) { continue }
      foreach ($token in ($line -split '[\s"''=,;]+')) {
        $t = $token.Trim(':')
        if ($t.Length -ge 16) { $n++; $found.Add([pscustomobject]@{ File = $rel; Number = $n; Value = $t }) }
      }
    }
  }
  return $found
}
# Returns "secrets.txt key 2 in commit abc1234" for each hit; values never leave this function.
function Find-SecretsInCommits([string]$range, $secrets, [string]$scratch) {
  $dump = Join-Path $scratch 'commits.patch'
  # Every commit's message and patch; a merge is shown against its first parent.
  $null = Quiet { git -C $repo log -p --diff-merges=first-parent --no-color --format='commit %H%n%B' "--output=$dump" $range }
  if (-not (Test-Path $dump)) { Stop-Release "Couldn't read the commits in $range for the secret scan." }
  $expected = [int](Git-Out rev-list --count $range)
  $hits = New-Object System.Collections.Generic.List[string]
  $commit = ''
  $script:scannedCommits = 0
  foreach ($line in [IO.File]::ReadLines($dump)) {
    if ($line.StartsWith('commit ') -and $line.Length -eq 47) { $commit = $line.Substring(7, 7); $script:scannedCommits++; continue }
    foreach ($s in $secrets) {
      if ($line.Contains($s.Value)) {
        $hit = "$($s.File) key $($s.Number) in commit $commit"
        if (-not $hits.Contains($hit)) { $hits.Add($hit) }
      }
    }
  }
  Remove-Item -Force $dump
  # The scan only means something if it read every commit.
  if ($expected -lt 1 -or $script:scannedCommits -ne $expected) {
    Stop-Release "The secret scan read $($script:scannedCommits) of the $expected commits in $range." 'It must read them all. Nothing was tagged.'
  }
  return $hits
}

# --- the pre-flight on its own (-Preflight) ------------------------------------

if ($Preflight) {
  $code = 1
  try {
    Step 'Pre-flight only (-Preflight): the working tree as it is, nothing tagged or built'
    Take-Lock
    Run-Preflight
    $code = 0
  } catch {
    Write-Host ''
    Write-Host "  Pre-flight stopped: $($_.Exception.Message)" -ForegroundColor Red
  } finally {
    Drop-Lock
    Step-Times
  }
  exit $code
}

# --- the release -------------------------------------------------------------

$released = $false
$failed = $false
try {
  Step "Release $Version$(if ($Rehearse) { ' (rehearsal: nothing is pushed or kept)' })"
  if ($Version -notmatch '^v\d+\.\d+\.\d+$') { Stop-Release "'$Version' isn't a version like v0.2.3." 'Pass -Version, or -Preflight for the pre-flight alone.' }
  Take-Lock
  if ($SkipCi -and -not $Rehearse) { Stop-Release 'CI can only be skipped in a rehearsal (-Rehearse -SkipCi).' }
  if ($SkipSigning -and -not $Rehearse) { Stop-Release 'Signing can only be skipped in a rehearsal (-Rehearse -SkipSigning).' }
  $plain = $Version.Substring(1)
  $tag = $Version
  if ($Rehearse) { $tag = "$Version-rehearsal" }

  # 1. Preconditions.
  $null = Quiet { docker info }
  Check ($LASTEXITCODE -eq 0) 'Docker is running' 'Start Docker Desktop and run this again.'
  $dirty = Git-Out status --porcelain
  Check (-not $dirty) 'The working tree is clean' "Commit or remove these first:`n$dirty"
  $head = Git-Out rev-parse HEAD
  $branch = Git-Out rev-parse --abbrev-ref HEAD
  if (-not $Rehearse) {
    Check ($branch -eq 'main') 'HEAD is on main' "It is on '$branch'. Merge the release into main first."
    $null = Quiet { git -C $repo fetch --quiet --tags $Remote }
    Check ($LASTEXITCODE -eq 0) "Fetched $Remote"
    $remoteHead = Git-Out rev-parse "$Remote/main"
    Check ($head -eq $remoteHead) "main matches $Remote/main" "Local main is $($head.Substring(0,7)), $Remote/main is $($remoteHead.Substring(0,7)). Push or pull first."
  } else {
    Say "Rehearsing on '$branch' at $($head.Substring(0,7))."
  }
  $null = Quiet { git -C $repo rev-parse -q --verify "refs/tags/$tag" }
  Check ($LASTEXITCODE -ne 0) "The tag $tag is new here" "It already exists. Remove a leftover with: git tag -d $tag"
  if (-not $Rehearse) {
    $onRemote = Git-Out ls-remote --tags $Remote "refs/tags/$tag"
    Check (-not $onRemote) "The tag $tag is new on $Remote"
  }

  $makefile = Get-Content (Join-Path $repo 'Makefile') -Raw
  Check ($makefile -match "(?m)^RELEASE\s*:=\s*$([regex]::Escape($Version))\s*$") "Makefile says RELEASE := $Version"
  $dockerfile = Get-Content (Join-Path $repo 'deploy\Dockerfile') -Raw
  Check ($dockerfile -notmatch ('ARG VERSION=(?!' + [regex]::Escape($Version) + '\s)')) "deploy\Dockerfile's VERSION defaults say $Version"
  $openapi = Get-Content (Join-Path $repo 'internal\api\openapi.yaml') -TotalCount 12
  Check ([bool]($openapi -match "^\s*version:\s*`"?$([regex]::Escape($plain))`"?\s*$")) "The API description says version $plain"
  $notes = Join-Path $repo "docs\release-notes-$plain.md"
  Check (Test-Path $notes) "docs\release-notes-$plain.md exists"

  if (-not $Previous) { $Previous = Git-Out describe --tags --abbrev=0 --match 'v[0-9]*' HEAD }
  Check ([bool]$Previous -and $Previous -ne $tag) "The previous release is $Previous"
  $mainRoot = Main-Checkout
  if (-not $PreviousBundle) { $PreviousBundle = Join-Path $mainRoot "dist\stayarrwhile-$Previous-windows-amd64.zip" }
  Check (Test-Path $PreviousBundle) "The $Previous bundle is here for the upgrade test" "Not found: $PreviousBundle. Pass -PreviousBundle."
  $schema = [int]((Get-ChildItem (Join-Path $repo 'internal\db\migrations\*.sql') | Sort-Object Name | Select-Object -Last 1).Name.Substring(0, 5))

  $created.Temp = Join-Path ([IO.Path]::GetTempPath()) "stayarr-release-$stamp"
  New-Item -ItemType Directory -Force -Path $created.Temp | Out-Null

  # 2. Secrets (before anything is tagged).
  Step "Scanning the commits since $Previous for the owner's keys"
  $secrets = Get-SecretStrings $mainRoot
  if ($secrets.Count -eq 0) {
    if (-not $Rehearse) { Stop-Release 'No keys were found to scan for.' "Expected secrets.txt or .dev\tmdb.key in $mainRoot. If this PC has neither, there is nothing to leak: create an empty secrets.txt to say so." }
    Say 'No secrets.txt or .dev\tmdb.key on this PC: nothing to scan for.'
  } else {
    $hits = Find-SecretsInCommits "$Previous..HEAD" $secrets $created.Temp
    if ($hits.Count -gt 0) { Stop-Release "A key from the secrets files is in the new commits: $($hits -join '; ')." 'Do not push. Remove it from history and change that key.' }
    Passed "None of the $($secrets.Count) keys in secrets.txt and .dev\tmdb.key is in the $($script:scannedCommits) commits since $Previous"
  }
  $secrets = $null

  # The owner's details the bundle may not name (field notes item 110),
  # learnt now so a missing details file stops the run before anything is
  # tagged. Never printed: only how many.
  $run = Run-Script (Join-Path $repo 'tools\security\bundle-pii.test.ps1') @() -NonInteractive
  Check ($run.Code -eq 0) "The privacy check's own tests pass (tools\security\bundle-pii.test.ps1)" $run.Text
  $detailsFile = Join-Path $mainRoot '.dev\owner-details.txt'
  if (-not (Test-Path -LiteralPath $detailsFile)) {
    Stop-Release "There is no $detailsFile for the bundle's privacy check." 'Create it (it is git-ignored): one per line, what this PC cannot learn itself, such as the NAS share''s name and server and the media server''s address. See docs\releasing.md.'
  }
  $ownerDetails = Get-OwnerDetails -Repo $repo -ExtraFile $detailsFile
  Check (@($ownerDetails | Where-Object { $_.What -like '*owner-details*' }).Count -ge 1) "The privacy check knows $($ownerDetails.Count) of the owner's details (the user name, the history's e-mails, this PC's addresses, .dev\owner-details.txt)" "$detailsFile has no details in it."

  # 3. CI for exactly this commit: reused when Nightly (or an earlier run
  # of this command) passed it, else the pre-flight and then CI here.
  Step 'CI'
  $short = $head.Substring(0, 7)
  $ciFrom = $head
  if ($SkipCi) {
    Say 'Skipped (-SkipCi, rehearsal only): this run says nothing about CI.'
  } else {
    $ciFrom = ''
    foreach ($image in @("stayarrwhile-ci:$head", 'stayarrwhile-ci:latest')) {
      if ((Ci-Green $image) -eq $head) { $ciFrom = $head; $greenImage = $image; break }
    }
    if ($ciFrom -eq $head) {
      Say "CI passed this exact commit on this PC ($image, built $(Ci-Created $image)): reused, not run again."
    } else {
      # Say plainly why it can't be reused.
      $exact = Ci-Green "stayarrwhile-ci:$head"
      $latest = Ci-Green 'stayarrwhile-ci:latest'
      if ($exact) {
        Say "Green CI can't be reused: stayarrwhile-ci:$short says '$exact', not exactly this commit."
      } else {
        Say "Green CI can't be reused: no CI image on this PC has passed $short."
        Say "  Only Nightly leaves one on the runner: it may still be running, may have failed, or not have run on it (gh workflow run nightly.yml --ref main). Its results are at GitHub Actions."
      }
      if ($latest) { Say "  The newest CI image (stayarrwhile-ci:latest, built $(Ci-Created 'stayarrwhile-ci:latest')) passed '$latest'." }
      if ($SkipPreflight) { Say 'The pre-flight is skipped (-SkipPreflight).' } else { Run-Preflight }
      Step 'CI, here (deploy\ci.Dockerfile from a clean clone)'
    }
  }
  if ("$ciFrom".Trim() -ne $head) {
    Say 'Running CI now (about 16 minutes).'
    # From a clean clone of this commit: exactly what is committed, with a
    # real .git folder (CI reads git inside the build, and a linked
    # worktree's .git is only a pointer to a Windows path).
    $ciSrc = Join-Path $created.Temp 'ci-src'
    $null = Quiet { git clone --quiet --no-checkout $repo $ciSrc }
    $null = Quiet { git -C $ciSrc checkout --quiet --detach $head }
    $cloned = Quiet { git -C $ciSrc rev-parse HEAD }
    Check ("$cloned".Trim() -eq $head) 'Cloned this commit for CI'
    Push-Location $ciSrc
    try { docker build -f deploy/ci.Dockerfile --progress=plain -t stayarrwhile-ci -t "stayarrwhile-ci:$head" . } finally { Pop-Location }
    if ($LASTEXITCODE -ne 0) {
      $null = Quiet { docker image rm "stayarrwhile-ci:$head" }
      Stop-Release 'CI failed.' 'The failing step is above. Fix it, commit, and run this again.'
    }
    # Kept as stayarrwhile-ci:<commit>, so a later run of this commit reuses it.
    $ciFrom = Ci-Green "stayarrwhile-ci:$head"
    $greenImage = "stayarrwhile-ci:$head"
  }
  if (-not $SkipCi) {
    Check ("$ciFrom".Trim() -eq $head) "CI is green for $($head.Substring(0,7))" "The CI image says '$("$ciFrom".Trim())'. A build from a clean checkout of HEAD records exactly the commit."
  }

  # 4. The tag.
  Step "Tagging $tag"
  $subject = "StayArrwhile $Version"
  if ($Summary) { $subject = "StayArrwhile $Version (pre-release): $Summary" }
  $null = Quiet { git -C $repo tag -a $tag -m $subject -m "See docs/release-notes-$plain.md." $head }
  Check ($LASTEXITCODE -eq 0) "Created the annotated tag $tag on $($head.Substring(0,7))"
  $created.Tag = $tag

  # 5. Image and bundle, from a clean worktree at the tag.
  Step 'Building the image and the Windows bundle from a clean worktree at the tag'
  $created.Worktree = Join-Path $created.Temp 'worktree'
  $null = Quiet { git -C $repo worktree add --detach $created.Worktree $tag }
  Check ($LASTEXITCODE -eq 0) 'Checked the tag out into a clean worktree'
  $outDir = Join-Path $mainRoot 'dist'
  if ($Rehearse) { $outDir = Join-Path $created.Temp 'dist' }
  $name = "stayarrwhile-$tag-windows-amd64"
  $created.Image = "stayarrwhile:$tag"
  $created.BundleDir = Join-Path $outDir $name
  $created.BundleZip = "$($created.BundleDir).zip"
  $null = Quiet { docker image inspect $created.Image }
  if ($LASTEXITCODE -eq 0) { Stop-Release "An image $($created.Image) already exists." "It isn't from this run. Remove it first: docker image rm $($created.Image)" }
  & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $created.Worktree 'deploy\windows\build-bundle.ps1') -Version $tag -OutDir $outDir
  Check ($LASTEXITCODE -eq 0 -and (Test-Path $created.BundleZip)) "Built $($created.Image) and $name.zip"
  $bundleInfo = Get-Content (Join-Path $created.BundleDir 'bundle.json') -Raw | ConvertFrom-Json
  Check ($bundleInfo.version -eq $tag -and $bundleInfo.commit -and $head.StartsWith($bundleInfo.commit)) "The bundle says $tag, commit $($bundleInfo.commit)"

  # 6a. Smoke test of the image.
  Step 'Smoke-testing the image'
  $image = $created.Image
  $reported = Quiet { docker run --rm $image version }
  Check ("$reported" -match [regex]::Escape($tag)) "It reports '$("$reported".Trim())'"
  $null = Quiet { docker run --rm $image check-tools }
  Check ($LASTEXITCODE -eq 0) 'Its bundled tools (ffmpeg, ffprobe, alass) run'
  $smoke = "stayarr-rel-smoke-$stamp"
  $smokePort = Free-Port
  $created.Containers += $smoke
  $created.Volumes += "$smoke-config"
  $null = docker run -d --name $smoke -p "127.0.0.1:${smokePort}:6262" -v "${smoke}-config:/config" $image
  Check ($LASTEXITCODE -eq 0) "Started it as $smoke on port $smokePort"
  Check ((Wait-Healthy $smoke) -eq 'healthy') 'It reports healthy'
  $uid = Quiet { docker exec $smoke id -u }
  Check ("$uid".Trim() -ne '0' -and "$uid".Trim() -ne '') "It runs as a non-root user (uid $("$uid".Trim()))"
  $api = New-Api $smokePort
  $page = Invoke-WebRequest -UseBasicParsing -Uri "$($api.Base)/" -TimeoutSec 60
  Check ($page.StatusCode -eq 200 -and $page.Content -match 'StayArrwhile') 'The web app is served'
  $setup = Invoke-Api $api 'GET' '/api/v1/setup/status'
  Check ($null -ne $setup) 'First-run setup answers'
  New-Owner $api
  $status = Invoke-Api $api 'GET' '/api/v1/system/status'
  Check ($status.version -eq $tag) "It says version $($status.version)"
  Check ([int]$status.schema -eq $schema) "Its database is at schema $($status.schema)"
  $null = Quiet { docker restart $smoke }
  Check ((Wait-Healthy $smoke) -eq 'healthy') 'It comes back healthy after a restart'
  $api = New-Api $smokePort
  Enter-Owner $api
  $status = Invoke-Api $api 'GET' '/api/v1/system/status'
  Check ($status.version -eq $tag) 'The owner can still sign in after the restart'
  Check ((Error-Lines $smoke) -eq 0) 'Its log has no ERROR lines'

  # 6b. The bundle: a fresh install.
  Step 'Testing the bundle: a fresh install'
  $fresh = "stayarr-rel-fresh-$stamp"
  $freshPort = Free-Port
  $created.Installs += $fresh
  $installArgs = @('-InstallDir', (Join-Path $created.Temp 'fresh-install'), '-Name', $fresh, '-Port', "$freshPort", '-Unattended', '-LocalMediaForTest', '-NoBrowser')
  $run = Run-Script (Join-Path $created.BundleDir 'install.ps1') $installArgs
  Check ($run.Code -eq 0) 'install.ps1 finished' $run.Text
  Check ((Wait-Healthy $fresh 30) -eq 'healthy') 'The fresh install is healthy'
  $api = New-Api $freshPort
  New-Owner $api
  $status = Invoke-Api $api 'GET' '/api/v1/system/status'
  Check ($status.version -eq $tag -and [int]$status.schema -eq $schema) "It runs $($status.version), schema $($status.schema)"
  Check ((Error-Lines $fresh) -eq 0) 'Its log has no ERROR lines'

  # 6c. The bundle: an upgrade from the previous release.
  Step "Testing the bundle: an upgrade from $Previous"
  $prevImage = "stayarrwhile:$Previous"
  $null = Quiet { docker image inspect $prevImage }
  if ($LASTEXITCODE -ne 0) { $created.Images += $prevImage } # loaded by the old installer below: ours to remove
  $prevDir = Join-Path $created.Temp 'previous-bundle'
  Expand-Archive -Path $PreviousBundle -DestinationPath $prevDir
  $upg = "stayarr-rel-upg-$stamp"
  $upgPort = Free-Port
  $created.Installs += $upg
  $upgArgs = @('-InstallDir', (Join-Path $created.Temp 'upgrade-install'), '-Name', $upg, '-Port', "$upgPort", '-Unattended', '-LocalMediaForTest', '-NoBrowser')
  $run = Run-Script (Join-Path $prevDir 'install.ps1') $upgArgs
  Check ($run.Code -eq 0) "Installed $Previous from its own bundle" $run.Text
  $api = New-Api $upgPort
  New-Owner $api
  $before = Invoke-Api $api 'GET' '/api/v1/system/status'
  Check ($before.version -eq $Previous) "It runs $($before.version) with an owner account"
  # As the owner upgrades: install.cmd with no -Unattended. It must ask
  # nothing, so a question here fails the run (field notes item 110).
  $ownerArgs = @($upgArgs | Where-Object { $_ -ne '-Unattended' })
  $run = Run-Script (Join-Path $created.BundleDir 'install.ps1') $ownerArgs -NonInteractive
  Check ($run.Code -eq 0) "install.ps1 from the $tag bundle finished over it, asking nothing (no -Unattended)" $run.Text
  Check ((Wait-Healthy $upg 30) -eq 'healthy') 'The upgraded install is healthy'
  $api = New-Api $upgPort
  Enter-Owner $api
  $after = Invoke-Api $api 'GET' '/api/v1/system/status'
  Check ($after.version -eq $tag -and [int]$after.schema -eq $schema) "The same owner signs in; it runs $($after.version), schema $($after.schema)"
  $backups = Invoke-Api $api 'GET' '/api/v1/system/backups'
  $pre = @($backups.items | Where-Object { $_.kind -eq 'pre-update' })
  Check ($pre.Count -ge 1) "A backup was taken before the update ($(if ($pre.Count) { $pre[0].note }))"
  Check ((Error-Lines $upg) -eq 0) 'Its log has no ERROR lines'
  $run = Run-Script (Join-Path $created.BundleDir 'install.ps1') $upgArgs
  Check ($run.Code -eq 0 -and $run.Text -match 'Already on') 'Running the installer again says it is already on this version' $run.Text

  # 6d. Security (field notes F27): CI's code scans, gitleaks over the
  # commits, then the image's checks, judged together by tools\secreport.
  Step 'Security checks (F27): code scans, gitleaks, Trivy, SBOMs, ZAP, the egress test'
  $sec = Join-Path $created.Temp 'security'
  New-Item -ItemType Directory -Force -Path $sec | Out-Null
  # The README's "By the numbers" (field notes items 78 and 79), measured on
  # this image beside the security checks and read after them: its two
  # sizes, and memory at rest in two fresh containers idle for two minutes.
  $numbersName = "stayarr-rel-num-$stamp"
  $created.Containers += "$numbersName-1", "$numbersName-2"
  $numbersOut = Join-Path $created.Temp 'numbers.txt'
  $numbersErr = Join-Path $created.Temp 'numbers.err'
  $script:numbers = Start-Process -FilePath node -NoNewWindow -PassThru -RedirectStandardOutput $numbersOut -RedirectStandardError $numbersErr `
    -ArgumentList @("`"$(Join-Path $repo 'tools\by-the-numbers.mjs')`"", '--image', $created.Image, '--name', $numbersName)
  # Windows PowerShell 5.1 forgets the exit code of a process started this way unless its handle is read now.
  $null = $script:numbers.Handle
  $required = @('gitleaks', 'trivy-image', 'zap', 'egress')
  if ($SkipCi) {
    Say 'No code scans (-SkipCi): the report says they did not run.'
  } else {
    # The green CI image keeps its scans in /security (deploy/ci-security.sh).
    $box = "stayarr-rel-sec-$stamp"
    $created.Containers += $box
    $null = Quiet { docker create --name $box $greenImage }
    $null = Quiet { docker cp "${box}:/security/." $sec }
    $null = Quiet { docker rm -f $box }
    $codeScans = @('govulncheck', 'osv', 'npm-audit', 'npm-audit-dev', 'trivy-fs', 'hadolint')
    $missing = @($codeScans | Where-Object { -not (Test-Path (Join-Path $sec "$_.json")) })
    Check ($missing.Count -eq 0) "CI's code scans are in $greenImage" "Missing: $($missing -join ', '). It was built before F27's checks: run CI again on this commit."
    $required = $codeScans + $required
  }
  # gitleaks over the commits since the last release, from a clone (a
  # worktree's .git points at a Windows path a container can't follow).
  $glSrc = Join-Path $created.Temp 'gitleaks-src'
  $null = Quiet { git clone --quiet --no-checkout $repo $glSrc }
  $null = Quiet {
    docker run --rm -v "${glSrc}:/repo:ro" -v "${sec}:/out" -e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory -e GIT_CONFIG_VALUE_0='*' `
      $gitleaksImage git /repo --log-opts="$Previous..$head" --redact --no-banner --exit-code 0 --report-format json --report-path /out/gitleaks.json
  }
  Check (Test-Path (Join-Path $sec 'gitleaks.json')) "gitleaks read the commits $Previous..$($head.Substring(0,7))"
  & node (Join-Path $repo 'tools\security\image-checks.mjs') --image $created.Image --out $sec --repo $repo
  Check ($LASTEXITCODE -eq 0) "The image's checks ran (Trivy, SBOMs, ZAP, the egress test)" 'The step that stopped is above.'
  $script:numbers.WaitForExit()
  Check ($script:numbers.ExitCode -eq 0) 'Measured "By the numbers" on the image' "$(Get-Content -Raw $numbersErr)"
  $numberRows = @(Get-Content $numbersOut)
  foreach ($l in $numberRows) { Say $l }
  $reportBase = Join-Path $outDir "stayarrwhile-$tag-security"
  if ($Rehearse) { $reportBase = Join-Path $mainRoot "dist\stayarrwhile-$tag-security" }
  New-Item -ItemType Directory -Force -Path (Split-Path $reportBase) | Out-Null
  Push-Location $repo
  try {
    & go run ./tools/secreport -in $sec -allowlist (Join-Path $repo 'deploy\security\allowlist.yaml') -require ($required -join ',') `
      -version $tag -commit $head -md "$reportBase.md" -json "$reportBase.json"
    $verdict = $LASTEXITCODE
  } finally { Pop-Location }
  Check ($verdict -eq 0) "The security report has no open findings ($reportBase.md)" 'Fix each open finding, or list it in deploy\security\allowlist.yaml with a reason and an expiry date.'
  # The SBOMs and the report go with the bundle.
  foreach ($f in @('sbom-image.cdx.json', 'sbom-binary.cdx.json')) {
    Copy-Item (Join-Path $sec $f) "$($created.BundleDir)-$f"
    $created.Files += "$($created.BundleDir)-$f"
  }
  Compress-Archive -Update -Path "$reportBase.md", "$($created.BundleDir)-sbom-image.cdx.json", "$($created.BundleDir)-sbom-binary.cdx.json" -DestinationPath $created.BundleZip
  Passed 'The report and both SBOMs are beside the bundle and inside it'

  $zip = Get-Item $created.BundleZip
  $sha = (Get-FileHash -Algorithm SHA256 $zip.FullName).Hash.ToLower()
  # Checksums of everything that ships (sha256sum's format, so
  # `sha256sum -c` checks them). Signing them waits for the owner's choice
  # of key (field notes F27).
  $sums = "$($created.BundleDir)-SHA256SUMS.txt"
  # The image's digest, in a file of its own, so the signed checksums vouch for the image too.
  $digestFile = "$($created.BundleDir)-image-digest.txt"
  $imageId = "$(Quiet { docker image inspect -f '{{.Id}}' $created.Image })".Trim()
  Check ($imageId -match '^sha256:[0-9a-f]{64}$') "The image's digest is $imageId"
  [IO.File]::WriteAllText($digestFile, "$($created.Image) $imageId`n")
  $created.Files += $digestFile
  $shipped = @($created.BundleZip, "$reportBase.md", "$reportBase.json") + @($created.Files)

  # 6d'. Privacy (field notes item 110): nothing that ships names the
  # owner's setup. The zip is opened; the image is checked by its own
  # binary (the web app is inside it) and its config, not its tarball.
  Step "Checking that nothing that ships names the owner's setup"
  $piiImage = Join-Path $created.Temp 'pii-image'
  New-Item -ItemType Directory -Force -Path $piiImage | Out-Null
  $box = "stayarr-rel-pii-$stamp"
  $created.Containers += $box
  $null = Quiet { docker create --name $box $created.Image }
  $null = Quiet { docker cp "${box}:/usr/local/bin/stayarrwhile" (Join-Path $piiImage 'stayarrwhile') }
  $null = Quiet { docker rm -f $box }
  Check (Test-Path (Join-Path $piiImage 'stayarrwhile')) "Copied the binary out of $($created.Image)"
  [IO.File]::WriteAllText((Join-Path $piiImage 'image-config.json'), "$(Quiet { docker image inspect $created.Image })")
  $piiHits = Find-OwnerDetails -Paths ($shipped + @($piiImage)) -Details $ownerDetails
  Check ($piiHits.Count -eq 0) "None of the $($shipped.Count) files that ship, nor the image's binary and config, names the owner's setup ($($ownerDetails.Count) details and the 192.168 and C:\Users rules)" "Found ($($piiHits.Count)): $($piiHits -join '; '). Use a neutral example (//nas/share/Media, 192.0.2.x, C:\Users\you)."
  # One write, LF only, ending in LF: Add-Content's final line used to end in
  # CRLF, so `sha256sum -c` read the last name with a \r (field notes 77).
  $sumsText = (($shipped | ForEach-Object { '{0}  {1}' -f (Get-FileHash -Algorithm SHA256 $_).Hash.ToLower(), (Split-Path $_ -Leaf) }) -join "`n") + "`n"
  [IO.File]::WriteAllText($sums, $sumsText, [Text.Encoding]::ASCII)
  Check (-not ([IO.File]::ReadAllBytes($sums) -contains 13)) "The checksums file has Unix line endings only ($(Split-Path $sums -Leaf))"
  $created.Files += $sums
  Passed "Wrote the checksums of the $($shipped.Count) files that ship ($(Split-Path $sums -Leaf))"
  # 6e. Sign them (cosign, the project's own key, offline: tools\security\signing.ps1).
  $signature = ''
  if ($SkipSigning) {
    Say 'Not signed (-SkipSigning, rehearsal only).'
  } else {
    $keys = Get-SigningPaths $mainRoot
    if (-not (Test-Path -LiteralPath $keys.Key) -or -not (Test-Path -LiteralPath $keys.Password)) {
      Stop-Release 'There is no signing key on this PC.' 'Run tools\signing-setup.ps1 first: once, yourself, in your own terminal (it asks for the key''s password).'
    }
    $pub = Join-Path $repo 'deploy\cosign.pub'
    Check (Test-Path -LiteralPath $pub) 'The public key deploy\cosign.pub is committed' 'Commit the deploy\cosign.pub that tools\signing-setup.ps1 wrote, then run this again.'
    $signature = Protect-ReleaseFile -File $sums -KeyPath $keys.Key -Password (Read-SigningPassword $keys.Password)
    $created.Files += $signature
    Check (Test-ReleaseSignature -File $sums -Bundle $signature -PublicKey $pub) "Signed the checksums, and the signature checks with deploy\cosign.pub ($(Split-Path $signature -Leaf))"
  }

  # 7. Push the tag.
  if ($Rehearse) {
    Step 'Rehearsal: not pushing'
  } else {
    Step "Pushing the tag $tag to $Remote"
    git -C $repo push $Remote "refs/tags/$tag"
    Check ($LASTEXITCODE -eq 0) "Pushed $tag"
    $created.TagPushed = $true
    $released = $true
  }

  # 8. Summary.
  $took = [int]((Get-Date) - $started).TotalMinutes
  Write-Host ''
  Write-Host "  $(if ($Rehearse) { "Rehearsal of $Version passed" } else { "StayArrwhile $Version is released" }) ($took min)." -ForegroundColor Green
  Say "Commit:   $head"
  Say "Tag:      $tag$(if ($Rehearse) { ' (removed again below)' })"
  Say "Image:    $($created.Image)$(if ($Rehearse) { ' (removed again below)' })"
  Say "Bundle:   $($zip.FullName)$(if ($Rehearse) { ' (removed again below)' })"
  Say ("Size:     {0:N1} MB ({1:N0} bytes)" -f ($zip.Length / 1MB), $zip.Length)
  Say "SHA-256:  $sha"
  Say "Security: $reportBase.md"
  Say "By the numbers, for the README's table (the last line is for the note under it):"
  foreach ($l in $numberRows) { Say "  $l" }
  Say "Checksums: $sums$(if ($signature) { "`n  Signature: $signature" } else { ' (not signed: -SkipSigning)' })"
  Say "Checks passed: $($script:passed.Count)"
  foreach ($p in $script:passed) { Say "  - $p" }
  Say 'Time per step (minutes:seconds):'
  Step-Times
  if (-not $Rehearse) {
    Say ''
    Say 'Not done by this command, on purpose: the update gist and the real install.'
  }
} catch {
  $failed = $true
  Write-Host ''
  Write-Host "  Release stopped: $($_.Exception.Message)" -ForegroundColor Red
  $pushed = 'Nothing was pushed.'
  if ($created.TagPushed) { $pushed = "The tag $($created.Tag) was pushed before this, so the release stands." }
  Write-Host "  $($script:passed.Count) checks had passed. $pushed" -ForegroundColor Yellow
  Say 'Time per step (minutes:seconds):'
  Step-Times
} finally {
  Clean-Up $released
}
if ($failed) { exit 1 }
exit 0
