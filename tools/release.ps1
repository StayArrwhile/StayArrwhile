<#
.SYNOPSIS
  Makes a StayArrwhile release: checks, the tag, the published image, the
  Windows zips, their tests, the signed checksums and a draft GitHub release.

.DESCRIPTION
  Three commands, all run on the release PC (Windows, Docker Desktop, gh
  signed in as a maintainer), from a checkout of the public repo:

    -Prepare   on work/release-vX.Y.Z, once its notes are written: writes the
               version everywhere it is named, pushes, opens the pull request.
    (default)  on main, after that pull request merged: the release.
    -Rehearse  on any branch: the whole release with nothing published.

  The release, in order (docs\releasing.md has the detail):

    1. Checks: Docker, a clean tree, main equal to the remote, the version
       and notes, a new tag, the previous release, the private folder.
    2. The secret scan of the commits since the previous release, and the
       owner's details for the privacy check.
    3. CI on GitHub for exactly this commit: CI's own run (Quick and Full)
       and the Nightly (everything, and the stress run) must both have
       passed. There is no way round it. With no Nightly yet, it starts one
       and waits; the Nightly's code scans go into the security report.
    4. Before anything is public: an amd64 candidate built here from this
       commit, smoke-tested, installed fresh and as an upgrade from the
       previous release, its security checks and the privacy check. The tag
       can't be moved once pushed, so whatever can fail, fails here.
    5. The tag, pushed. It starts .github/workflows/images.yml, which
       publishes the image to Docker Hub and ghcr.io (amd64 and arm64,
       signed keyless) as vX.Y.Z and X.Y.Z only. This waits for it, reads
       the digest from both registries, and checks the signature was made
       by that workflow at this tag. latest and X.Y don't move yet.
    6. The Windows zips from that exact image (deploy\windows\build-bundle.ps1
       -ImageRef): the small one, whose installer downloads the image by
       digest, and the -offline one with the image inside.
    7. The image released is the image tested: the published image is
       smoke-tested, installed fresh from each zip (the small one downloads
       it by digest) and as an upgrade, and checked again (security, privacy).
    8. SHA256SUMS of everything that ships, signed with the project's key,
       offline, on this PC (the owner's signing step).
    9. A draft pre-release on GitHub with every file, which the owner checks
       and publishes. Publishing it is what moves latest and X.Y to this
       image (images.yml runs on the published release); a draft that is
       never published leaves them where they were.

  Docker-heavy steps hold the build PC's lock (tools\ci\pc-lock.mjs); it is
  given back while this waits for GitHub. If anything fails before the tag
  is pushed, the tag, images and zips it made are removed and the command
  can simply be run again. After the push the tag stays (tags can't be moved
  or deleted): fix the cause and run again, or release the next patch.

  It never touches the real install (the container and volumes named
  stayarrwhile, port 6262, C:\StayArrwhile), the media share or the old *arr
  apps. Its test installs are named stayarr-rel-..., on free ports on
  127.0.0.1, with an empty volume in place of the share.

.PARAMETER Version
  The release, for example v0.4.5.
.PARAMETER Summary
  One line for the tag's message, after "StayArrwhile <version> (pre-release): ".
.PARAMETER Previous
  The release to test the upgrade from. Default: the newest tag before this one.
.PARAMETER PreviousBundle
  That release's zip. Default: dist\ in the main checkout, else downloaded
  from its GitHub release and checked against its signed checksums.
.PARAMETER PrivateDir
  The folder that holds the signing key (.dev\cosign.key and
  .dev\cosign.password.dpapi) and the keys the secret scan looks for
  (secrets.txt, .dev\tmdb.key). Else STAYARR_PRIVATE_DIR, else the first line
  of .dev\private-dir.txt in the main checkout.
.PARAMETER Prepare
  The release's pull request (above), then stop.
.PARAMETER Rehearse
  Everything except publishing, from any branch, under <version>-rehearsal:
  the image goes to a throwaway registry on this PC (both platforms), CI's verdicts are
  reported but not required, and the draft release's command is printed, not
  run. Nothing is left behind.
.PARAMETER SkipSigning
  Only with -Rehearse: don't sign the checksums.
.PARAMETER Preflight
  Only the pre-flight (tools\preflight.mjs) on the working tree, then stop.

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
  [string]$PreviousBundle = '',
  [string]$PrivateDir = '',
  [string]$Remote = 'origin',
  [switch]$Prepare,
  [switch]$Rehearse,
  [switch]$SkipSigning,
  [switch]$Preflight
)

$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$stamp = (Get-Date).ToString('MMddHHmmss')
$started = Get-Date

. (Join-Path $PSScriptRoot 'release\common.ps1')
# Signing the checksums: cosign, the project's own key, offline.
. (Join-Path $PSScriptRoot 'security\signing.ps1')
# The privacy check: nothing that ships names the owner's setup.
. (Join-Path $PSScriptRoot 'security\bundle-pii.ps1')
. (Join-Path $PSScriptRoot 'release\github.ps1')
. (Join-Path $PSScriptRoot 'release\checks.ps1')
. (Join-Path $PSScriptRoot 'release\prepare.ps1')

# gitleaks, the official image, pinned by digest (deploy\tool-images.Dockerfile keeps it current).
$script:gitleaksImage = 'zricethezav/gitleaks:v8.30.1@sha256:c00b6bd0aeb3071cbcb79009cb16a60dd9e0a7c60e2be9ab65d25e6bc8abbb7f'

# What this run creates, for the clean-up.
$created = [ordered]@{
  Tag = ''; TagPushed = $false; Temp = ''; Worktree = ''; Registry = $false
  Installs = @(); Containers = @(); Volumes = @(); Images = @(); Files = @(); Dirs = @()
}
function Clean-Up([bool]$released) {
  Step 'Cleaning up'
  if ($script:numbers -and -not $script:numbers.HasExited) { Stop-Process -Id $script:numbers.Id -Force -ErrorAction SilentlyContinue }
  foreach ($n in $created.Installs) { Remove-TestInstall $n }
  foreach ($c in $created.Containers) { if ($c.StartsWith('stayarr-rel-')) { $null = Quiet { docker rm -f -v $c } } }
  foreach ($v in $created.Volumes) { if ($v.StartsWith('stayarr-rel-')) { $null = Quiet { docker volume rm $v } } }
  foreach ($i in $created.Images) { $null = Quiet { docker image rm $i } }
  if ($created.Registry) {
    $null = Quiet { docker rm -f -v stayarr-dryrun-registry }
    $null = Quiet { docker network rm stayarr-dryrun }
  }
  if ($created.Worktree -and (Test-Path $created.Worktree)) {
    $null = Quiet { git -C $repo worktree remove --force $created.Worktree }
    $null = Quiet { git -C $repo worktree prune }
  }
  if ($created.Temp -and (Test-Path $created.Temp)) {
    try { Remove-Item -Recurse -Force $created.Temp } catch { Say "Couldn't remove $($created.Temp): $($_.Exception.Message)" }
  }
  if (-not $released) {
    # Not released: take back the tag (if it never left this PC) and the files, so the run can be repeated.
    if ($created.Tag -and -not $created.TagPushed) { $null = Quiet { git -C $repo tag -d $created.Tag } }
    foreach ($x in $created.Files) { if (Test-Path -LiteralPath $x) { Remove-Item -Force -LiteralPath $x } }
    foreach ($d in $created.Dirs) { if (Test-Path -LiteralPath $d) { Remove-Item -Recurse -Force -LiteralPath $d } }
  }
  Drop-Lock
  Say 'Done.'
}

# --- the pre-flight on its own (-Preflight) -------------------------------------

if ($Preflight) {
  $code = 1
  try {
    Step 'Pre-flight only (-Preflight): the working tree as it is, nothing tagged or built'
    Take-Lock 'the pre-flight'
    $held = $env:E2E_LOCK_HELD
    $env:E2E_LOCK_HELD = '1'
    try { Push-Location $repo; & node (Join-Path $repo 'tools\preflight.mjs'); $code = $LASTEXITCODE } finally { Pop-Location; $env:E2E_LOCK_HELD = $held }
    if ($code -ne 0) { Write-Host '  The pre-flight failed: its summary above says which checks.' -ForegroundColor Red }
  } catch {
    Write-Host "  Pre-flight stopped: $($_.Exception.Message)" -ForegroundColor Red
  } finally {
    Drop-Lock
    Step-Times
  }
  exit $code
}

if ($Version -notmatch '^v\d+\.\d+\.\d+$') { Write-Host "  '$Version' isn't a version like v0.4.5. Pass -Version (or -Preflight for the pre-flight alone)." -ForegroundColor Red; exit 1 }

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
try {
  Step "Release $Version$(if ($Rehearse) { ' (a rehearsal: nothing is published or kept)' })"

  # 1. Checks.
  Step '1. Checks'
  $null = Quiet { docker info }
  Check ($LASTEXITCODE -eq 0) 'Docker is running' 'Start Docker Desktop and run this again.'
  $null = Quiet { gh auth status }
  Check ($LASTEXITCODE -eq 0) 'gh is signed in to GitHub' 'Run gh auth login, then this again.'
  $dirty = Git-Out status --porcelain
  Check (-not $dirty) 'The working tree is clean' "Commit or remove these first:`n$dirty"
  $head = Git-Out rev-parse HEAD
  $short = $head.Substring(0, 7)
  $null = Quiet { git -C $repo fetch --quiet --tags $Remote }
  # A run that stopped after pushing the tag is picked up where it stopped:
  # the tag can't be moved, and it was only pushed once the candidate passed.
  $resume = $false
  if ($Rehearse) {
    Say "Rehearsing on '$(Git-Out rev-parse --abbrev-ref HEAD)' at $short."
  } else {
    Check ((Git-Out rev-parse --abbrev-ref HEAD) -eq 'main') 'HEAD is on main' 'Switch to main, after the release''s pull request merged (tools\release.ps1 -Prepare).'
    $remoteHead = Git-Out rev-parse "$Remote/main"
    Check ($head -eq $remoteHead) "main matches $Remote/main" "Local main is $short, $Remote/main is $($remoteHead.Substring(0,7)). Pull first."
    $remoteTag = Git-Out ls-remote --tags $Remote "refs/tags/$tag^{}"
    if ($remoteTag) {
      $null = Quiet { gh release view $tag -R $script:GhRepo --json tagName }
      $hasRelease = ($LASTEXITCODE -eq 0)
      if (($remoteTag -split '\s+')[0] -ne $head -or $hasRelease) {
        Stop-Release "The tag $tag is already on $Remote$(if ($hasRelease) { ', with its release' } else { ", on another commit" })." 'A version is released once. Release the next patch instead.'
      }
      $resume = $true
      Say "The tag $tag is already on $Remote at $short, with no release yet: picking up where an earlier run stopped."
    } else {
      Passed "The tag $tag is new on $Remote"
    }
  }
  if (-not $resume) {
    $null = Quiet { git -C $repo rev-parse -q --verify "refs/tags/$tag" }
    Check ($LASTEXITCODE -ne 0) "The tag $tag is new here" "It already exists. Remove a leftover with: git tag -d $tag"
  }
  Check ((Get-Content (Join-Path $repo 'Makefile') -Raw) -match "(?m)^RELEASE\s*:=\s*$([regex]::Escape($Version))\s*$") "Makefile says RELEASE := $Version" 'Run -Prepare: the version goes in through the release''s pull request.'
  Check ((Get-Content (Join-Path $repo 'deploy\Dockerfile') -Raw) -notmatch ('ARG VERSION=(?!' + [regex]::Escape($Version) + '\s)')) "deploy\Dockerfile's VERSION defaults say $Version"
  Check ([bool]((Get-Content (Join-Path $repo 'internal\api\openapi.yaml') -TotalCount 12) -match "^\s*version:\s*`"?$([regex]::Escape($plain))`"?\s*$")) "The API description says version $plain"
  foreach ($n in @("docs\release-notes-$plain.md", "release\$Version\notes.md")) { Check (Test-Path (Join-Path $repo $n)) "$n exists" }
  if (-not $Previous) { $Previous = Get-PreviousTag $tag }
  Check ([bool]$Previous -and $Previous -ne $tag) "The previous release is $Previous"
  $mainRoot = Main-Checkout
  $private = Resolve-PrivateDir $PrivateDir $mainRoot
  Passed "The private folder is $private"
  $schema = [int]((Get-ChildItem (Join-Path $repo 'internal\db\migrations\*.sql') | Sort-Object Name | Select-Object -Last 1).Name.Substring(0, 5))
  $created.Temp = Join-Path ([IO.Path]::GetTempPath()) "stayarr-release-$stamp"
  New-Item -ItemType Directory -Force -Path $created.Temp | Out-Null
  $outDir = if ($Rehearse) { Join-Path $created.Temp 'dist' } else { Join-Path $mainRoot 'dist' }
  New-Item -ItemType Directory -Force -Path $outDir | Out-Null

  # 2. Secrets and the owner's details (before anything is tagged).
  Step "2. The secret scan of the commits since $Previous"
  $secrets = Get-SecretStrings $private
  if ($secrets.Count -eq 0) {
    if (-not $Rehearse) { Stop-Release 'No keys were found to scan for.' "Expected secrets.txt or .dev\tmdb.key in $private. If there are none, create an empty secrets.txt there to say so." }
    Say 'No secrets.txt or .dev\tmdb.key in the private folder: nothing to scan for.'
  } else {
    $hits = Find-SecretsInCommits "$Previous..HEAD" $secrets $created.Temp
    if ($hits.Count -gt 0) { Stop-Release "A key from the secrets files is in the new commits: $($hits -join '; ')." 'Do not push. Remove it from history and change that key.' }
    Passed "None of the $($secrets.Count) keys is in the $($script:scannedCommits) commits since $Previous"
  }
  $secrets = $null
  $run = Run-Script (Join-Path $repo 'tools\security\bundle-pii.test.ps1') @() -NonInteractive
  Check ($run.Code -eq 0) "The privacy check's own tests pass (tools\security\bundle-pii.test.ps1)" $run.Text
  $detailsFile = Join-Path $mainRoot '.dev\owner-details.txt'
  if (-not (Test-Path -LiteralPath $detailsFile)) { $detailsFile = Join-Path $private '.dev\owner-details.txt' }
  if (-not (Test-Path -LiteralPath $detailsFile)) { Stop-Release 'There is no .dev\owner-details.txt for the privacy check.' 'Create it in the main checkout (git-ignored): one per line, what this PC cannot learn itself, such as the NAS share''s name and the media server''s address.' }
  $ownerDetails = Get-OwnerDetails -Repo $repo -ExtraFile $detailsFile
  Check (@($ownerDetails | Where-Object { $_.What -like '*owner-details*' }).Count -ge 1) "The privacy check knows $($ownerDetails.Count) of the owner's details" "$detailsFile has no details in it."

  # 3. CI on GitHub, for exactly this commit.
  Step "3. CI on GitHub for ${short}: CI's own run and the Nightly"
  $codeScans = ''
  $ciWhy = Get-CiVerdict $head -NoWait:$Rehearse
  $nightly = Get-NightlyVerdict $head -Dispatch:(-not $Rehearse) -NoWait:$Rehearse
  if ($Rehearse) {
    foreach ($why in @($ciWhy, $nightly.Why) | Where-Object { $_ }) { Say "A real release would stop here: $why" }
  } else {
    if ($ciWhy) { Stop-Release $ciWhy 'A release needs CI green on its exact commit. Fix the cause in a pull request; the release is the commit after it.' }
    if (-not $nightly.RunId) { Stop-Release $nightly.Why 'A release needs the Nightly green on its exact commit.' }
  }
  if ($nightly.RunId) {
    $codeScans = Join-Path $created.Temp 'nightly-scans'
    Check (Save-NightlyScans $nightly.RunId $head $codeScans) "Downloaded the Nightly's code scans (security-$short...)" 'The artifact may have expired (90 days): run the Nightly again with "again".'
  }

  # 4. Before the tag: a candidate built here from this commit, and every check on it.
  Step "4. Before anything is public: a candidate image built here from $short"
  $created.Worktree = Join-Path $created.Temp 'worktree'
  $null = Quiet { git -C $repo worktree add --detach $created.Worktree $head }
  Check ($LASTEXITCODE -eq 0) 'Checked the commit out into a clean worktree'
  if (-not $PreviousBundle) { $PreviousBundle = Join-Path $mainRoot "dist\stayarrwhile-$Previous-windows-amd64.zip" }
  if (-not (Test-Path $PreviousBundle)) {
    Say "The $Previous bundle isn't in dist\: downloading it from its GitHub release."
    $PreviousBundle = Get-PreviousBundle $Previous (Join-Path $created.Temp 'previous')
  }
  if ($resume) {
    Say 'Skipped: the candidate passed in the run that pushed the tag.'
  } else {
    Take-Lock 'the candidate'
    $image = "stayarrwhile:$tag"
    $null = Quiet { docker image inspect $image }
    if ($LASTEXITCODE -eq 0) { Stop-Release "An image $image already exists." "It isn't from this run. Remove it first: docker image rm $image" }
    $created.Images += $image
    $asOf = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
    Push-Location $created.Worktree
    try { docker build --build-arg "VERSION=$tag" --build-arg "COMMIT=$short" --build-arg "PACKAGES_AS_OF=$asOf" -f deploy/Dockerfile -t $image . } finally { Pop-Location }
    Check ($LASTEXITCODE -eq 0) "Built the candidate $image (amd64)"
    $candDir = Join-Path $created.Temp 'candidate'
    & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $created.Worktree 'deploy\windows\build-bundle.ps1') -Version $tag -OutDir $candDir
    $candBundle = Join-Path $candDir "stayarrwhile-$tag-windows-amd64"
    Check ($LASTEXITCODE -eq 0 -and (Test-Path "$candBundle.zip")) 'Packed the candidate into a Windows bundle'
    Test-ReleaseImage $image $tag $schema 'candidate'
    $null = Test-FreshInstall $candBundle $tag $schema 'candidate'
    Test-Upgrade $PreviousBundle $Previous $candBundle $tag $schema 'candidate'
    $null = Invoke-SecurityChecks $image $tag $head $Previous $codeScans (Join-Path $created.Temp 'candidate-security')
    Test-ShippedPrivacy @("$candBundle.zip") $image $ownerDetails
    Passed 'The candidate passed every check: the release can be tagged'
    # The published image takes this name from here on.
    $null = Quiet { docker image rm $image }
    Remove-Item -Recurse -Force $candDir
    Drop-Lock
  }

  # 5. The tag and the published image (a rehearsal: a throwaway registry here).
  if ($Rehearse) {
    Step '5. Publishing to a throwaway registry on this PC (a rehearsal publishes nothing)'
    Take-Lock 'the rehearsal''s publish'
    $created.Registry = $true
    $port = Free-Port
    $report = Join-Path $created.Temp 'published.json'
    Push-Location $created.Worktree
    try { & node tools/ci/publish-images.mjs --dry-run --track release --version $tag --commit $head --port $port --keep --report $report } finally { Pop-Location }
    Check ($LASTEXITCODE -eq 0 -and (Test-Path $report)) 'Built, ran, signed (a throwaway key) and published it there, and again with the same digest'
    $published = Get-Content -Raw $report | ConvertFrom-Json
    $digest = $published.digest
    $registries = @($published.repos | Where-Object { $_ -like '*dockerhub*' }) + @($published.repos | Where-Object { $_ -like '*ghcr*' })
    # What the tests pull from the throwaway registry goes with it.
    foreach ($r in $registries) { $created.Images += "$r@$digest" }
    Say 'Keyless signing needs GitHub: not checked in a rehearsal.'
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
    $registries = @($script:ImageRepos.hub, $script:ImageRepos.ghcr)
    # Both read as anyone (an empty Docker config): a login on this PC mustn't hide a private package.
    $digest = Get-ImageDigest "$($script:ImageRepos.hub):$tag"
    Check ($digest -match '^sha256:[0-9a-f]{64}$') "Docker Hub has $tag as $digest, and anyone can read it" "Docker Hub gave nothing for $tag to a read without a login. Is the repository public, and did Images publish there (its log says if the Docker Hub secrets were missing)?"
    $ghcrDigest = Get-ImageDigest "$($script:ImageRepos.ghcr):$tag"
    Check ($ghcrDigest -eq $digest) "ghcr.io has the same image, and anyone can read it" "ghcr.io says '$ghcrDigest' to a read without a login. If it's empty, make the package public: https://github.com/orgs/StayArrwhile/packages/container/package/stayarrwhile, Package settings, Change visibility. Then run this again."
    Check ((Get-ImageRevision "$($script:ImageRepos.hub)@$digest") -eq $head) "The image says it was built from $short"
    foreach ($r in $registries) { Check (Test-KeylessImage "$r@$digest" $tag) "${r}: signed keyless by images.yml at $tag" 'cosign verify failed: the signature or its transparency log entry is missing.' }
  }

  # 6. The Windows zips, from exactly that image.
  Step "6. The Windows zips, from $($registries[0])@$($digest.Substring(0, 19))..."
  Take-Lock 'the zips and their tests'
  $name = "stayarrwhile-$tag-windows-amd64"
  $bundleDir = Join-Path $outDir $name
  $created.Dirs += $bundleDir, "$bundleDir-offline"
  $created.Files += "$bundleDir.zip", "$bundleDir-offline.zip"
  & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $created.Worktree 'deploy\windows\build-bundle.ps1') -Version $tag -OutDir $outDir -ImageRef "$($registries[0])@$digest" -Registries ($registries -join ',')
  Check ($LASTEXITCODE -eq 0 -and (Test-Path "$bundleDir.zip") -and (Test-Path "$bundleDir-offline.zip")) "Built $name.zip (downloads the image) and $name-offline.zip (holds it)"
  $info = Get-Content (Join-Path $bundleDir 'bundle.json') -Raw | ConvertFrom-Json
  Check ($info.version -eq $tag -and $head.StartsWith($info.commit) -and $info.imageDigest -eq $digest) "The bundle says $tag, commit $($info.commit), image $($digest.Substring(0, 19))..."

  # 7. The image released is the image tested.
  Step '7. The image released is the image tested: the published image, each zip, the upgrade, every check'
  $image = "stayarrwhile:$tag"
  $created.Images += $image
  Test-ReleaseImage $image $tag $schema 'published'
  # Off this PC again, so the small zip's installer has to download it by its digest.
  foreach ($r in $registries) { $null = Quiet { docker image rm "$r@$digest" } }
  $null = Quiet { docker image rm $image }
  $text = Test-FreshInstall $bundleDir $tag $schema 'small-zip'
  Check ($text -match 'Downloaded from') 'The small zip''s installer downloaded the image by its digest'
  $null = Quiet { docker image rm $image }
  foreach ($r in $registries) { $null = Quiet { docker image rm "$r@$digest" } }
  $text = Test-FreshInstall "$bundleDir-offline" $tag $schema 'offline-zip'
  Check ($text -match 'Loading .*checksum matches') 'The offline zip''s installer loaded the image file inside it'
  Test-Upgrade $PreviousBundle $Previous $bundleDir $tag $schema 'small-zip'

  # The image the checks below read: the published one, by its digest.
  $null = Quiet { docker image inspect $image }
  if ($LASTEXITCODE -ne 0) {
    $null = Quiet { docker pull "$($registries[0])@$digest" }
    $null = Quiet { docker tag "$($registries[0])@$digest" $image }
  }
  Check ((Quiet { docker image inspect -f '{{.Id}}' $image }) -ne $null) "$image is the published image, here for the checks"

  # The README's "By the numbers", measured beside the security checks.
  $numbersOut = Join-Path $created.Temp 'numbers.txt'
  $numbersErr = Join-Path $created.Temp 'numbers.err'
  $created.Containers += "stayarr-rel-num-$stamp-1", "stayarr-rel-num-$stamp-2"
  $script:numbers = Start-Process -FilePath node -NoNewWindow -PassThru -RedirectStandardOutput $numbersOut -RedirectStandardError $numbersErr `
    -ArgumentList @("`"$(Join-Path $repo 'tools\by-the-numbers.mjs')`"", '--image', $image, '--name', "stayarr-rel-num-$stamp")
  $null = $script:numbers.Handle # Windows PowerShell 5.1 forgets the exit code unless the handle is read now
  $reportBase = Join-Path $outDir "stayarrwhile-$tag-security"
  $created.Files += "$reportBase.md", "$reportBase.json"
  $sec = Invoke-SecurityChecks $image $tag $head $Previous $codeScans $reportBase
  $script:numbers.WaitForExit()
  Check ($script:numbers.ExitCode -eq 0) 'Measured "By the numbers" on the image' "$(Get-Content -Raw $numbersErr)"
  $numberRows = @(Get-Content $numbersOut)
  # The SBOMs and the report go beside the zips; the report also inside both.
  foreach ($f in @('sbom-image.cdx.json', 'sbom-binary.cdx.json')) {
    Copy-Item (Join-Path $sec $f) "$bundleDir-$f"
    $created.Files += "$bundleDir-$f"
  }
  foreach ($zip in @("$bundleDir.zip", "$bundleDir-offline.zip")) { Compress-Archive -Update -Path "$reportBase.md" -DestinationPath $zip }
  $digestFile = "$bundleDir-image-digest.txt"
  [IO.File]::WriteAllText($digestFile, ((@($registries | ForEach-Object { "$_@$digest" }) -join "`n") + "`n"))
  $created.Files += $digestFile
  $shipped = @("$bundleDir.zip", "$bundleDir-offline.zip", "$reportBase.md", "$reportBase.json", "$bundleDir-sbom-image.cdx.json", "$bundleDir-sbom-binary.cdx.json", $digestFile)
  Test-ShippedPrivacy $shipped $image $ownerDetails
  Drop-Lock

  # 8. Checksums, signed offline: the owner's signing step.
  $signed = Write-SignedSums $shipped "$bundleDir-SHA256SUMS.txt" $private -Unsigned:$SkipSigning
  $assets = $shipped + @($signed.Sums) + @(if ($signed.Signature) { $signed.Signature })

  # 9. The draft release (a rehearsal prints the command).
  $notes = Join-Path $repo "release\$Version\notes.md"
  $draft = Get-DraftArgs $tag $notes $assets
  if ($Rehearse) {
    Step '9. The draft release (a rehearsal: printed, not made)'
    $quoted = @($draft | ForEach-Object { if ("$_" -match '\s') { '"' + $_ + '"' } else { "$_" } })
    Say ('gh ' + ($quoted -join ' '))
  } else {
    Step '9. The draft release on GitHub'
    $out = Quiet { gh @draft }
    Check ($LASTEXITCODE -eq 0) "Made the draft pre-release $tag with its $($assets.Count) files: $("$out".Trim())" "gh release create failed. The tag and images stand; run the command below by hand:`n  gh $($draft -join ' ')"
    $released = $true
  }

  # Summary.
  $took = [int]((Get-Date) - $started).TotalMinutes
  Write-Host ''
  Write-Host "  $(if ($Rehearse) { "Rehearsal of $Version passed" } else { "StayArrwhile $Version is ready as a draft" }) ($took min)." -ForegroundColor Green
  Say "Commit:   $head"
  Say "Tag:      $tag$(if ($Rehearse) { ' (never made)' })"
  Say "Image:    $($registries[0])@$digest"
  Say "Files ($($assets.Count)):"
  foreach ($a in $assets) { Say ('  {0}  {1,12:N0} bytes  {2}' -f (Get-FileHash -Algorithm SHA256 $a).Hash.ToLower(), (Get-Item $a).Length, (Split-Path $a -Leaf)) }
  Say 'By the numbers, for the README (the last line is for the note under it):'
  foreach ($l in $numberRows) { Say "  $l" }
  Say "Checks passed: $($script:passed.Count)"
  foreach ($p in $script:passed) { Say "  - $p" }
  Say 'Time per step (minutes:seconds):'
  Step-Times
  if (-not $Rehearse) {
    Say ''
    Say 'Next (docs\releasing.md, "After"):'
    Say '  1. Check the draft on GitHub, then publish it. That moves latest and X.Y to this image: check that'
    Say '     Actions, Images, "Images (latest)" passed on the published release.'
    Say '  2. The after-release pull request: the README''s version and install text, ROADMAP.md, THIRD-PARTY.md from the SBOMs, release\<version>\assets.txt.'
    Say '  3. The update gist, if your installs check one.'
    Say "  Anyone can check the image: $(Get-KeylessVerifyLine "$($script:ImageRepos.hub):$tag")"
  }
} catch {
  $failed = $true
  Write-Host ''
  Write-Host "  Release stopped: $($_.Exception.Message)" -ForegroundColor Red
  $pushed = 'Nothing was published.'
  if ($created.TagPushed) { $pushed = "The tag $tag was pushed before this, so it stays: once the cause is fixed (for Images, Re-run failed jobs on the tag's own run), run this again: it picks up from the tag. Or release the next patch." }
  Write-Host "  $($script:passed.Count) checks had passed. $pushed" -ForegroundColor Yellow
  Say 'Time per step (minutes:seconds):'
  Step-Times
} finally {
  # A pushed tag is never removed; the next run picks it up (its zips are made again).
  Clean-Up $released
}
if ($failed) { exit 1 }
exit 0
