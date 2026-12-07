<#
.SYNOPSIS
  Makes a StayArrwhile release: the checks, the tag, the signed checksums and
  a draft GitHub release. Everything is built and tested on GitHub's runners;
  this PC builds and runs nothing, and signs.

.DESCRIPTION
  Three commands, run on the release PC (Windows, gh signed in as a
  maintainer, Docker Desktop for the signing step only) from a checkout of
  the public repo:

    -Prepare   on work/release-vX.Y.Z, once its notes are written: writes the
               version everywhere it is named, pushes, opens the pull request.
    (default)  on main, after that pull request merged: the release.
    -Rehearse  on any pushed branch: the whole release with nothing published.

  The release, in order (docs\releasing.md has the detail):

    1. Checks: gh, Docker (for the signing), a clean tree, main equal to the
       remote, the version and notes (the GitHub release's text starting
       with the link to the full notes), a new tag, the previous release (the
       newest with a published release), the private folder; and before a
       new tag, the repo variable PUBLISH_IMAGES true and both registries
       readable by anyone (or, their own APIs say, not there yet).
    2. The secret scan of the commits since the previous release, and the
       owner's details for the privacy check.
    3. CI on GitHub for exactly this commit: CI's own run (Quick and Full)
       and the Nightly (everything, and the stress run) must both have
       passed. There is no way round it. With no Nightly yet, it starts one
       and waits; the Nightly's code scans go into the security report.
    4. The candidate, on GitHub's runners (.github/workflows/release.yml,
       on main): an amd64 image built from this commit, smoke-tested,
       installed fresh and as an upgrade from the previous release, its
       security checks; then the privacy check here, on its files. The tag
       can't be moved once pushed, so whatever can fail, fails here.
    5. The tag, pushed. It starts .github/workflows/images.yml, which
       publishes the image to Docker Hub and ghcr.io (amd64 and arm64,
       signed keyless) as vX.Y.Z and X.Y.Z only. This waits for it.
    6. The assets, on GitHub's runners (the Release workflow, on the tag):
       the published image read from both registries, its revision and
       keyless signature checked, the Windows zips built from its exact
       digest and each installed fresh and as an upgrade, the security
       checks again, "By the numbers".
    7. Here: the files downloaded into dist\, each checked against the
       SHA-256 the run recorded; the zips name the digest both registries
       hold for the tag (read here, as anyone would); the privacy check.
    8. SHA256SUMS of everything that ships, signed with the project's key,
       offline, on this PC (the owner's signing step).
    9. A draft pre-release on GitHub with every file, which the owner checks
       and publishes. Publishing it is what moves latest and X.Y to this
       image (images.yml runs on the published release).

  If anything fails before the tag is pushed, nothing was published: fix the
  cause and run it again. After the push the tag stays (tags can't be moved
  or deleted), and so do the files in dist\: run the same command again and
  it picks up from the tag (at the tag's own commit, if main has moved on
  past it), using the candidate that passed before the tag and finishing a
  draft an earlier run left half made.

.PARAMETER Version
  The release, for example v0.4.5.
.PARAMETER Summary
  One line for the tag's message, after "StayArrwhile <version> (pre-release): ".
.PARAMETER Previous
  The release to test the upgrade from. Default: the newest tag before this one.
.PARAMETER PrivateDir
  The folder that holds the signing key (.dev\cosign.key and
  .dev\cosign.password.dpapi) and the keys the secret scan looks for
  (secrets.txt, .dev\tmdb.key). Else STAYARR_PRIVATE_DIR, else the first line
  of .dev\private-dir.txt in the main checkout.
.PARAMETER Prepare
  The release's pull request (above), then stop.
.PARAMETER Rehearse
  Everything except publishing, from any pushed branch, under
  <version>-rehearsal: the Release workflow's rehearsal (the candidate
  stands in for the published image, from a throwaway registry inside the
  runner) and Images' dry run (both platforms, a throwaway registry and key)
  on GitHub's runners; CI's verdicts are reported but not required, and the
  draft release's command is printed, not run. Nothing is kept here.
.PARAMETER SkipSigning
  Only with -Rehearse: don't sign the checksums (no Docker needed then).

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File tools\release.ps1 -Version v0.4.5 -Prepare
.EXAMPLE
  powershell -ExecutionPolicy Bypass -File tools\release.ps1 -Version v0.4.5 -Summary "the first release built in the open"
.EXAMPLE
  powershell -ExecutionPolicy Bypass -File tools\release.ps1 -Version v0.4.5 -Rehearse
#>
[CmdletBinding()]
param(
  [string]$Version = '',
  [string]$Summary = '',
  [string]$Previous = '',
  [string]$PrivateDir = '',
  [string]$Remote = 'origin',
  [switch]$Prepare,
  [switch]$Rehearse,
  [switch]$SkipSigning
)

$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$stamp = (Get-Date).ToString('MMddHHmmss')
$started = Get-Date

. (Join-Path $PSScriptRoot 'release/common.ps1')
# Signing the checksums: cosign, the project's own key, offline.
. (Join-Path $PSScriptRoot 'security/signing.ps1')
# The privacy check: nothing that ships names the owner's setup.
. (Join-Path $PSScriptRoot 'security/bundle-pii.ps1')
. (Join-Path $PSScriptRoot 'release/github.ps1')
. (Join-Path $PSScriptRoot 'release/assets.ps1')
. (Join-Path $PSScriptRoot 'release/before-tag.ps1')
. (Join-Path $PSScriptRoot 'release/prepare.ps1')

# What this run creates, for the clean-up. Nothing is built here: a temp
# folder for the downloads, the tag, and the files put in dist\.
$created = [ordered]@{ Tag = ''; TagPushed = $false; Temp = ''; Files = @() }
function Clean-Up([bool]$released) {
  Step 'Cleaning up'
  if ($created.Temp -and (Test-Path $created.Temp)) {
    try { Remove-Item -Recurse -Force $created.Temp } catch { Say "Couldn't remove $($created.Temp): $($_.Exception.Message)" }
  }
  # Once the tag is pushed, the files in dist\ stay: the next run picks up from the tag.
  if (-not $released -and -not $created.TagPushed) {
    # Not released: take back the tag (it never left this PC) and the files, so the run can be repeated.
    if ($created.Tag) { $null = Quiet { git -C $repo tag -d $created.Tag } }
    foreach ($x in $created.Files) { if (Test-Path -LiteralPath $x) { Remove-Item -Force -LiteralPath $x } }
  }
  Say 'Done.'
}

if ($Version -notmatch '^v\d+\.\d+\.\d+$') { Write-Host "  '$Version' isn't a version like v0.4.5. Pass -Version." -ForegroundColor Red; exit 1 }

# --- the release's pull request (-Prepare) ---------------------------------------

if ($Prepare) {
  $code = 1
  try { Invoke-Prepare $Version; $code = 0 } catch { Write-Host ''; Write-Host "  Stopped: $($_.Exception.Message)" -ForegroundColor Red }
  exit $code
}

# --- the release ---------------------------------------------------------------------

if ($SkipSigning -and -not $Rehearse) { Write-Host '  Signing can only be skipped in a rehearsal (-Rehearse -SkipSigning).' -ForegroundColor Red; exit 1 }
$released = $false
$failed = $false
$plain = $Version.Substring(1)
$tag = if ($Rehearse) { "$Version-rehearsal" } else { $Version }
$runs = [ordered]@{}
try {
  Step "Release $Version$(if ($Rehearse) { ' (a rehearsal: nothing is published or kept)' })"

  # 1. Checks.
  Step '1. Checks'
  # Each program asked for first: one that isn't installed leaves $LASTEXITCODE as an older command left it.
  $ok = Test-Program 'gh'
  if ($ok) { $null = Quiet { gh auth status }; $ok = ($LASTEXITCODE -eq 0) }
  Check $ok 'gh is signed in to GitHub' 'Install gh (https://cli.github.com) and run gh auth login, then this again.'
  if (-not $SkipSigning) {
    $ok = Test-Program 'docker'
    if ($ok) { $null = Quiet { docker info }; $ok = ($LASTEXITCODE -eq 0) }
    Check $ok 'Docker is running, for the signing step (cosign, in a container with no network)' 'Start Docker Desktop and run this again. Nothing is built here; only the signing uses it.'
  }
  $dirty = Git-Out status --porcelain
  Check (-not $dirty) 'The working tree is clean' "Commit or remove these first:`n$dirty"
  $head = Git-Out rev-parse HEAD
  $short = $head.Substring(0, 7)
  $branch = Git-Out rev-parse --abbrev-ref HEAD
  $null = Quiet { git -C $repo fetch --quiet --tags $Remote }
  # A run that stopped after pushing the tag is picked up where it stopped:
  # the tag can't be moved, and it was only pushed once the candidate passed.
  $resume = $false
  if ($Rehearse) {
    Check ((Git-Out rev-parse "$Remote/$branch") -eq $head) "'$branch' is pushed: $Remote has it at $short" "GitHub's runners build what $Remote has. Push it first: git push $Remote $branch"
  } else {
    Check ($branch -eq 'main') 'HEAD is on main' 'Switch to main, after the release''s pull request merged (tools\release.ps1 -Prepare).'
    $remoteHead = Git-Out rev-parse "$Remote/main"
    Check ($head -eq $remoteHead) "main matches $Remote/main" "Local main is $short, $Remote/main is $($remoteHead.Substring(0,7)). Pull first."
    $remoteTag = Get-RemoteTag $tag
    if ($remoteTag.State -eq 'unknown') { Stop-Release "Couldn't ask $Remote whether the tag $tag is there." 'Check the network and gh auth status, then run this again.' }
    if ($remoteTag.State -eq 'yes') {
      if ($remoteTag.Commit -ne $head) {
        # main has moved on since the tag was pushed: picked up at the tag's
        # own commit, as long as main holds it. Everything below reads that commit.
        $null = Quiet { git -C $repo merge-base --is-ancestor $remoteTag.Commit "$Remote/main" }
        if ($LASTEXITCODE -ne 0) { Stop-Release "The tag $tag is already on $Remote, on $($remoteTag.Commit.Substring(0,7)), which main doesn't hold." 'A version is released once. Release the next patch instead.' }
        $head = $remoteTag.Commit
        $short = $head.Substring(0, 7)
        Say "main has moved on since the tag was pushed: picking up at the tag's commit, $short (main holds it)."
      }
      $releaseState = Get-ReleaseState $tag
      if ($releaseState -eq 'published') { Stop-Release "$tag is already released." 'A version is released once. Release the next patch instead.' }
      if ($releaseState -eq 'unknown') { Stop-Release "Couldn't ask GitHub whether $tag has a release." 'Check gh auth status, then run this again.' }
      $resume = $true
      Say "The tag $tag is already on $Remote at $short, $(if ($releaseState -eq 'draft') { 'with a draft release' } else { 'with no release yet' }): picking up where an earlier run stopped."
    } else {
      Passed "The tag $tag is new on $Remote"
    }
  }
  if (-not $resume) {
    $null = Quiet { git -C $repo rev-parse -q --verify "refs/tags/$tag" }
    Check ($LASTEXITCODE -ne 0) "The tag $tag is new here" "It already exists. Remove a leftover with: git tag -d $tag"
  }
  # The release commit's own files: main may have moved on past it (picking
  # up after the tag). Read as the UTF-8 they are, never through the console.
  $at = { param($path) Read-GitText $head $path }
  Check ((& $at 'Makefile') -match "(?m)^RELEASE\s*:=\s*$([regex]::Escape($Version))\s*$") "Makefile says RELEASE := $Version" 'Run -Prepare: the version goes in through the release''s pull request.'
  Check ((& $at 'deploy/Dockerfile') -notmatch ('ARG VERSION=(?!' + [regex]::Escape($Version) + '\s)')) "deploy\Dockerfile's VERSION defaults say $Version"
  Check ([bool](@((& $at 'internal/api/openapi.yaml') -split "`n" | Select-Object -First 12) -match "^\s*version:\s*`"?$([regex]::Escape($plain))`"?\s*$")) "The API description says version $plain"
  foreach ($n in @("docs/release-notes-$plain.md", "docs/releases/$Version/notes.md")) {
    $null = Quiet { git -C $repo cat-file -e "${head}:$n" }
    Check ($LASTEXITCODE -eq 0) "$n exists"
  }
  $notesThen = 'On main that takes a pull request: the release is the commit after it.'
  if ($Rehearse) { $notesThen = "Commit that on $branch and push it, then run this again." }
  if ($resume) { $notesThen = "The tag $tag can't be moved: leave it unpublished and release the next patch." }
  Test-NotesLink (& $at "docs/releases/$Version/notes.md") $Version $notesThen
  if (-not $Previous) { $Previous = Get-PreviousRelease $tag $head }
  Check ([bool]$Previous -and $Previous -ne $tag) "The previous release is $Previous (the newest with a published release)" 'No earlier version has a published release here: pass -Previous.'
  if (-not $Rehearse -and -not $resume) {
    # Before the tag, which can't be taken back: Images will publish it, where anyone can read it.
    Test-PublishReady $tag
  } elseif ($Rehearse) {
    Test-PublishReady $Version -Report
  }
  $mainRoot = Main-Checkout
  $private = Resolve-PrivateDir $PrivateDir $mainRoot
  Passed "The private folder is $private"
  $created.Temp = Join-Path ([IO.Path]::GetTempPath()) "stayarr-release-$stamp"
  New-Item -ItemType Directory -Force -Path $created.Temp | Out-Null
  $outDir = if ($Rehearse) { Join-Path $created.Temp 'dist' } else { Join-Path $mainRoot 'dist' }
  New-Item -ItemType Directory -Force -Path $outDir | Out-Null
  # The release's notes as its commit has them, byte for byte, for the draft.
  $notes = Join-Path $created.Temp 'notes.md'
  $notesBytes = Read-GitBlob $head "docs/releases/$Version/notes.md"
  Check ($null -ne $notesBytes) "docs/releases/$Version/notes.md read from $short"
  [IO.File]::WriteAllBytes($notes, $notesBytes)

  # 2. Secrets and the owner's details (before anything is tagged).
  Step "2. The secret scan of the commits since $Previous"
  $secrets = Get-SecretStrings $private
  if ($secrets.Count -eq 0) {
    if (-not $Rehearse) { Stop-Release 'No keys were found to scan for.' "Expected secrets.txt or .dev\tmdb.key in $private. If there are none, create an empty secrets.txt there to say so." }
    Say 'No secrets.txt or .dev\tmdb.key in the private folder: nothing to scan for.'
  } else {
    $hits = Find-SecretsInCommits "$Previous..$head" $secrets $created.Temp
    if ($hits.Count -gt 0) { Stop-Release "A key from the secrets files is in the new commits: $($hits -join '; ')." 'Do not push. Remove it from history and change that key.' }
    Passed "None of the $($secrets.Count) keys is in the $($script:scannedCommits) commits since $Previous"
  }
  $secrets = $null
  $run = Run-Script (Join-Path $repo 'tools/security/bundle-pii.test.ps1') @() -NonInteractive
  Check ($run.Code -eq 0) "The privacy check's own tests pass (tools\security\bundle-pii.test.ps1)" $run.Text
  $detailsFile = Join-Path $mainRoot '.dev/owner-details.txt'
  if (-not (Test-Path -LiteralPath $detailsFile)) { $detailsFile = Join-Path $private '.dev/owner-details.txt' }
  if (-not (Test-Path -LiteralPath $detailsFile)) { Stop-Release 'There is no .dev\owner-details.txt for the privacy check.' 'Create it in the main checkout (git-ignored): one per line, what this PC cannot learn itself, such as the NAS share''s name and the media server''s address.' }
  $ownerDetails = Get-OwnerDetails -Repo $repo -ExtraFile $detailsFile
  Check (@($ownerDetails | Where-Object { $_.What -like '*owner-details*' }).Count -ge 1) "The privacy check knows $($ownerDetails.Count) of the owner's details" "$detailsFile has no details in it."

  # 3. CI on GitHub, for exactly this commit.
  Step "3. CI on GitHub for ${short}: CI's own run and the Nightly"
  $ciWhy = Get-CiVerdict $head -NoWait:$Rehearse
  # A Nightly can only be started on main's newest commit: picking up at an
  # older one (main moved on after the tag), none is started for it.
  $canStartNightly = (-not $Rehearse) -and ($head -eq (Git-Out rev-parse "$Remote/main"))
  $nightly = Get-NightlyVerdict $head -Dispatch:$canStartNightly -NoWait:$Rehearse
  if ($Rehearse) {
    foreach ($why in @($ciWhy, $nightly.Why) | Where-Object { $_ }) { Say "A real release would stop here: $why" }
  } else {
    if ($ciWhy) { Stop-Release $ciWhy 'A release needs CI green on its exact commit, or, when that is documentation only, on the newest commit before it that ran Full (docs/releasing.md, step 3). Fix the cause in a pull request; the release is the commit after it.' }
    if (-not $nightly.RunId) {
      $fix = if ($canStartNightly) { 'A release needs the Nightly green on its exact commit.' } else { "main has moved on past $short, and a Nightly runs only on main's newest commit, so none can be started for it here: the Nightly that passed it before the tag must still be there (Actions, Nightly)." }
      Stop-Release $nightly.Why $fix
    }
  }
  $inputs = @{ nightly_run = $(if ($nightly.RunId) { "$($nightly.RunId)" } else { '' }); previous = $Previous }

  # 4. Before the tag: the candidate, built and tested on GitHub's runners.
  $candRun = 0
  if ($Rehearse) {
    Step "4. The rehearsal on GitHub's runners, on ${branch}: the Release workflow's rehearsal, and Images' dry run"
    $since = (Get-Date).ToUniversalTime().AddMinutes(-1)
    $null = Quiet { gh workflow run images.yml -R $script:GhRepo --ref $branch -f "tag=$tag" -f dry_run=true }
    Check ($LASTEXITCODE -eq 0) "Started Images' dry run on $branch (both platforms, a throwaway registry and key)"
    $candRun = Invoke-ReleaseRun $head $branch $tag 'rehearsal' $inputs
    $runs.release = $candRun
    $dry = $null
    for ($i = 0; $i -lt 40 -and -not $dry; $i++) {
      $dry = @(Get-Runs 'images.yml' $head 'workflow_dispatch' $branch | Where-Object { ([datetime]$_.createdAt).ToUniversalTime() -ge $since }) | Select-Object -First 1
      if (-not $dry) { Start-Sleep -Seconds 15 }
    }
    if (-not $dry) { Stop-Release "Images' dry run never showed up on $short." 'Look in Actions, Images.' }
    $done = Get-Run $dry.databaseId
    if ($done.status -ne 'completed') { $done = Wait-Run $dry.databaseId 'Images'' dry run (both platforms; arm64 under emulation)' }
    Check ($done.conclusion -eq 'success' -and (Get-JobConclusion $done 'Images (dry run, publishes nothing)') -eq 'success') "Images' dry run passed: built, ran, signed and published both platforms to a throwaway registry, again with the same digest, and moved X.Y and latest ($($done.url))" "Read its log: $($done.url)"
    $runs.images = $dry.databaseId
  } elseif ($resume) {
    # Picking up after the tag: the candidate that let it be pushed must be
    # there, passed, on this commit. Never one started now, after the tag.
    Step '4. The candidate that passed before the tag was pushed'
    $candRun = Get-PassedReleaseRun $head 'main' $tag 'candidate'
    if (-not $candRun) {
      Stop-Release "The tag $tag is on $Remote at $short, but no Release candidate run on main passed this commit." `
        ("This command pushes a tag only after its candidate passed, so this tag didn't come from it, or that run is gone. " +
        'Nothing more is done for it: leave it unpublished, and release the next patch with this command.')
    }
    $runs.candidate = $candRun
  } else {
    Step "4. Before anything is public: the candidate, built from $short on GitHub's runners"
    $candRun = Invoke-ReleaseRun $head 'main' $tag 'candidate' $inputs 'If the cause is in the code, fix it in a pull request: the release is the commit after it.'
    $runs.candidate = $candRun
  }
  if ($candRun) {
    $candDir = Join-Path $created.Temp 'candidate'
    Save-RunArtifact $candRun "candidate-$tag" $candDir
    $candInfo = Get-Content -Raw (Join-Path $candDir 'candidate.json') | ConvertFrom-Json
    Check ($candInfo.version -eq $tag -and $candInfo.commit -eq $head) "The candidate is $tag at $short ($(@($candInfo.passed).Count) checks passed on the runner)"
    $candFiles = @(Get-ChildItem -File -Recurse -LiteralPath (Join-Path $candDir 'bundle') | ForEach-Object { $_.FullName }) +
      @(Get-ChildItem -File -LiteralPath $candDir -Filter "stayarrwhile-$tag-security.*" | ForEach-Object { $_.FullName })
    Test-ShippedPrivacy $candFiles (Join-Path $candDir 'image') $ownerDetails
    if (-not $Rehearse -and -not $resume) { Passed 'The candidate passed every check: the release can be tagged' }
  }

  # 5. The tag, and the image Images publishes from it.
  if ($Rehearse) {
    Step '5. The tag (a rehearsal: none; Images'' dry run stood in for the publish)'
  } else {
    Step "5. The tag $tag, and the image GitHub publishes from it"
    if ($resume) {
      Say "The tag $tag was pushed by an earlier run."
    } else {
      $subject = "StayArrwhile $Version"
      if ($Summary) { $subject = "StayArrwhile $Version (pre-release): $Summary" }
      $null = Quiet { git -C $repo tag -a $tag -m $subject -m "See docs/release-notes-$plain.md." $head }
      Check ($LASTEXITCODE -eq 0) "Created the annotated tag $tag on $short"
      $created.Tag = $tag
      # Whether the tag left this PC is the remote's to say, not git push's exit
      # code: Windows PowerShell can turn git's chatter on stderr into an error
      # after the tag has landed, and a landed tag must never be taken back here.
      $null = Quiet { git -C $repo push $Remote "refs/tags/$tag" }
      $state = Get-RemoteTagState $tag $head
      $created.TagPushed = ($state -ne 'no')
      if ($state -eq 'unknown') { Stop-Release "Couldn't ask $Remote whether the tag $tag arrived." "Check: git ls-remote --tags $Remote $tag. Either way, run this again: it picks up from the tag if it's there." }
      Check ($state -eq 'yes') "Pushed the tag $tag (it can't be moved or deleted now)" "After git push, $Remote has $(if ($state -eq 'no') { 'no such tag' } else { 'it on another commit' })."
    }
    $created.TagPushed = $true
    Wait-ImagesRun $head $tag
  }

  # 6. The assets, built and tested on GitHub's runners from the published image.
  if ($Rehearse) {
    Step "6. The rehearsal's files (its assets job, from the candidate in a throwaway registry)"
    $assetsRun = $candRun
  } else {
    Step "6. The assets, on GitHub's runners, from the image $tag names"
    $assetsRun = Invoke-ReleaseRun $head $tag $tag 'assets' $inputs 'The tag stays: if the cause is in the tagged code, release the next patch.'
    $runs.assets = $assetsRun
  }
  $relDir = Join-Path $created.Temp 'release'
  Save-RunArtifact $assetsRun "release-$tag" $relDir
  $privDir = Join-Path $created.Temp 'release-privacy'
  Save-RunArtifact $assetsRun "release-privacy-$tag" $privDir

  # 7. Here: the files are the run's, name the published image, and name nothing of the owner's.
  Step '7. The files: their digests, the image they name, the privacy check'
  $info = Get-Content -Raw (Join-Path $relDir 'release.json') | ConvertFrom-Json
  $downloaded = Test-ReleaseFiles $relDir $info $tag $head
  $digest = Test-ReleaseDigest $relDir $info $tag -Rehearsal:$Rehearse
  Test-ShippedPrivacy $downloaded $privDir $ownerDetails
  $shipped = @()
  foreach ($f in $downloaded) {
    $to = Join-Path $outDir (Split-Path $f -Leaf)
    Copy-Item -Force -LiteralPath $f -Destination $to
    $created.Files += $to
    $shipped += $to
  }
  Passed "The $($shipped.Count) files are in $outDir"

  # 8. Checksums, signed offline: the owner's signing step.
  $signed = Write-SignedSums $shipped (Join-Path $outDir "stayarrwhile-$tag-windows-amd64-SHA256SUMS.txt") $private -Unsigned:$SkipSigning
  $assets = $shipped + @($signed.Sums) + @(if ($signed.Signature) { $signed.Signature })

  # 9. The draft release (a rehearsal prints the command).
  if ($Rehearse) {
    Step '9. The draft release (a rehearsal: printed, not made)'
    $draft = Get-DraftArgs $tag $notes $assets
    $quoted = @($draft | ForEach-Object { if ("$_" -match '\s') { '"' + $_ + '"' } else { "$_" } })
    Say ('gh ' + ($quoted -join ' '))
  } else {
    Step '9. The draft release on GitHub'
    Publish-Draft $tag $notes $assets
    $released = $true
  }

  # Summary.
  $took = [int]((Get-Date) - $started).TotalMinutes
  Write-Host ''
  Write-Host "  $(if ($Rehearse) { "Rehearsal of $Version passed" } else { "StayArrwhile $Version is ready as a draft" }) ($took min)." -ForegroundColor Green
  Say "Commit:   $head"
  Say "Tag:      $tag$(if ($Rehearse) { ' (never made)' })"
  Say "Image:    $(@($info.imageRefs)[0])"
  foreach ($k in $runs.Keys) { Say "Run:      $k, https://github.com/$($script:GhRepo)/actions/runs/$($runs[$k])" }
  Say "Files ($($assets.Count)):"
  foreach ($a in $assets) { Say ('  {0}  {1,12:N0} bytes  {2}' -f (Get-FileHash -Algorithm SHA256 $a).Hash.ToLower(), (Get-Item $a).Length, (Split-Path $a -Leaf)) }
  Say 'By the numbers, for the README (measured on the runner; the last line is for the note under it):'
  foreach ($l in @($info.numbers)) { Say "  $l" }
  Say "Checks passed on GitHub's runners: $(@($info.passed).Count); here: $($script:passed.Count)"
  foreach ($p in $script:passed) { Say "  - $p" }
  Say 'Time per step (minutes:seconds):'
  Step-Times
  if (-not $Rehearse) {
    Say ''
    Say 'Next (docs\releasing.md, "After"):'
    Say '  1. Check the draft on GitHub, then publish it. That moves latest and X.Y to this image: check that'
    Say '     Actions, Images, "Images (latest)" passed on the published release.'
    Say '  2. The after-release pull request: the README''s version and install text, ROADMAP.md, docs\THIRD-PARTY.md from the SBOMs, docs\releases\<version>\assets.txt.'
    Say '  3. The update gist, if your installs check one.'
    Say "  Anyone can check the image: $(Get-KeylessVerifyLine "$($script:ImageRepos.hub):$tag")"
  }
} catch {
  $failed = $true
  Write-Host ''
  Write-Host "  Release stopped: $($_.Exception.Message)" -ForegroundColor Red
  $pushed = 'Nothing was published.'
  if ($created.TagPushed) { $pushed = "The tag $tag was pushed before this, so it stays, with any files in dist\: once the cause is fixed (for Images, Re-run failed jobs on the tag's own run), run this again: it picks up from the tag. Or release the next patch." }
  Write-Host "  $($script:passed.Count) checks had passed. $pushed" -ForegroundColor Yellow
  foreach ($k in $runs.Keys) { Say "Run: $k, https://github.com/$($script:GhRepo)/actions/runs/$($runs[$k])" }
  Say 'Time per step (minutes:seconds):'
  Step-Times
} finally {
  # A pushed tag is never removed; the next run picks it up.
  Clean-Up $released
}
if ($failed) { exit 1 }
exit 0
