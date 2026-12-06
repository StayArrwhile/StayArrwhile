<#
.SYNOPSIS
  The release's work on GitHub's runners: everything a release builds and
  tests. Run by .github/workflows/release.yml (pwsh, on Linux, with Docker);
  the release PC only downloads what it makes, signs and drafts
  (tools\release.ps1).

.DESCRIPTION
  -Stage candidate   before the tag, from the release commit: an amd64 image
                     built here, smoke-tested, packed into a Windows bundle,
                     installed fresh and as an upgrade from the previous
                     release, and put through the security checks. The tag
                     can't be moved once pushed, so whatever can fail, fails
                     here. Writes <Out>/candidate: the report, the bundle's
                     files without the image file, the image's binary and
                     config (for the privacy check on the release PC), and
                     candidate.json.
  -Stage assets      after the tag's Images run published vX.Y.Z: the image
                     read from both registries as anyone would read it, its
                     revision and its keyless signature checked, the Windows
                     zips built from its exact digest (the small one
                     downloads it, the offline one holds it), each installed
                     fresh and as an upgrade, the security checks again, and
                     "By the numbers". Writes <Out>/release (every file that
                     ships, and release.json: the digest, the files' SHA-256,
                     the numbers and the checks) and <Out>/privacy.
  -Rehearsal         publishes nothing: with -Stage assets, the candidate
                     (-CandidateImage, its image file) stands in for the
                     published image, from a throwaway registry inside the
                     runner. The keyless signature and the revision can't be
                     checked then (images.yml's dry run rehearses those).

  The test installs run the bundle's own install.ps1 under pwsh with the
  runner's Docker, named stayarr-rel-..., on free ports on 127.0.0.1, with an
  empty volume in place of the media share.

.EXAMPLE
  pwsh tools/release/build.ps1 -Stage candidate -Version v0.4.5 -Out $RUNNER_TEMP/out -CodeScans $RUNNER_TEMP/code-scans
#>
[CmdletBinding()]
param(
  [Parameter(Mandatory)][ValidateSet('candidate', 'assets')][string]$Stage,
  # The version the image says: vX.Y.Z, or vX.Y.Z-rehearsal in a rehearsal.
  [Parameter(Mandatory)][string]$Version,
  [Parameter(Mandatory)][string]$Out,
  # The release to test the upgrade from. Default: the newest tag before this one.
  [string]$Previous = '',
  # The Nightly's code scans (its security-<commit> artifact); '' in a rehearsal without one.
  [string]$CodeScans = '',
  [string]$CandidateImage = '',
  [switch]$Rehearsal
)

$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '../..')).Path
$stamp = (Get-Date).ToString('MMddHHmmss')
$Remote = 'origin'

. (Join-Path $PSScriptRoot 'common.ps1')
# Test-ReleaseSignature (the previous release's checksums) and the cosign image.
. (Join-Path $repo 'tools/security/signing.ps1')
. (Join-Path $PSScriptRoot 'github.ps1')
. (Join-Path $PSScriptRoot 'checks.ps1')

# The throwaway registry a rehearsal installs from (deploy/tool-images.Dockerfile keeps it current).
$script:RegistryImage = 'registry:2@sha256:a3d8aaa63ed8681a604f1dea0aa03f100d5895b6a58ace528858a7b332415373'

$created = [ordered]@{ Temp = (Join-Path ([IO.Path]::GetTempPath()) "stayarr-release-$stamp"); Installs = @(); Containers = @(); Volumes = @(); Images = @() }
New-Item -ItemType Directory -Force -Path $created.Temp, $Out | Out-Null

# Checks an image's keyless signature: made by images.yml at $ref (refs/tags/<tag>, or refs/heads/main).
function Test-KeylessImage([string]$refAtDigest, [string]$ref) {
  $identity = '^https://github\.com/StayArrwhile/StayArrwhile/\.github/workflows/images\.yml@' + [regex]::Escape($ref) + '$'
  $code = Invoke-Shown { docker run --rm $script:CosignImage verify $refAtDigest --certificate-identity-regexp $identity --certificate-oidc-issuer https://token.actions.githubusercontent.com }
  return ($code -eq 0)
}

# The published image's keyless signatures. The tag's own run (images.yml at
# the tag) must have signed the digest in at least one registry. A registry
# it couldn't reach then may hold the same digest copied there by a manual
# run (Run workflow on main, the tag: --republish-only), which signs it with
# main's identity: accepted there, since the digest, the same in both, is the
# one the tag's run signed. Returns the registries signed at the tag.
function Test-PublishedSignatures([string[]]$registries, [string]$digest, [string]$tag) {
  $atTag = @($registries | Where-Object { Test-KeylessImage "$_@$digest" "refs/tags/$tag" })
  Check ($atTag.Count -ge 1) "Signed keyless by images.yml at $tag ($($atTag -join ', '))" 'cosign verify failed in every registry: the tag''s own run never signed this digest, or its transparency log entry is missing.'
  foreach ($r in @($registries | Where-Object { $atTag -notcontains $_ })) {
    Check (Test-KeylessImage "$r@$digest" 'refs/heads/main') "${r}: the same digest, copied there and signed by images.yml on main (a manual run)" "cosign verify failed for ${r}: neither the tag's run nor main's signed it there."
  }
  return $atTag
}

# Takes an image off this runner by every name it has, so an installer must fetch it.
function Remove-LocalImage([string]$ref) {
  $id = Quiet { docker image inspect -f '{{.Id}}' $ref }
  if ($LASTEXITCODE -eq 0 -and "$id".Trim()) { $null = Quiet { docker image rm -f "$id".Trim() } }
}

# The files of a folder, with their SHA-256 and size, for release.json.
function Get-FileList([string]$dir) {
  return @(Get-ChildItem -File -LiteralPath $dir | Sort-Object Name | ForEach-Object {
      [ordered]@{ name = $_.Name; sha256 = (Get-FileHash -Algorithm SHA256 -LiteralPath $_.FullName).Hash.ToLower(); bytes = $_.Length }
    })
}
function Write-Json([string]$file, $value) {
  [IO.File]::WriteAllText($file, ($value | ConvertTo-Json -Depth 6) + "`n", (New-Object Text.UTF8Encoding $false))
}
# What passed, for the run's summary page.
function Write-Summary([string[]]$lines) {
  if ($env:GITHUB_STEP_SUMMARY) { [IO.File]::AppendAllText($env:GITHUB_STEP_SUMMARY, (($lines -join "`n") + "`n")) }
}

function Clean-Up {
  if ($script:numbers -and -not $script:numbers.HasExited) { Stop-Process -Id $script:numbers.Id -Force -ErrorAction SilentlyContinue }
  foreach ($n in $created.Installs) { Remove-TestInstall $n }
  foreach ($c in $created.Containers) { if ($c.StartsWith('stayarr-rel-')) { $null = Quiet { docker rm -f -v $c } } }
  foreach ($v in $created.Volumes) { if ($v.StartsWith('stayarr-rel-')) { $null = Quiet { docker volume rm $v } } }
}

$failed = $false
try {
  $head = Git-Out rev-parse HEAD
  $short = $head.Substring(0, 7)
  $tag = $Version
  Step "Release $tag, the $Stage$(if ($Rehearsal) { ' (a rehearsal: nothing is published)' }), on $short"
  # The newest earlier version with a published release (one given up after its tag is passed over).
  if (-not $Previous) { $Previous = Get-PreviousRelease $tag $head }
  Check ([bool]$Previous -and $Previous -ne $tag) "The previous release is $Previous"
  $schema = [int]((Get-ChildItem (Join-Path $repo 'internal/db/migrations/*.sql') | Sort-Object Name | Select-Object -Last 1).Name.Substring(0, 5))
  $prevZip = Get-PreviousBundle $Previous (Join-Path $created.Temp 'previous')
  if (-not $CodeScans -and -not $Rehearsal) { Stop-Release 'A release needs the Nightly''s code scans for its security report.' 'Pass the green Nightly''s run (nightly_run): tools\release.ps1 does.' }
  if ($CodeScans) { Check (Test-Path (Join-Path $CodeScans '*.json')) "The Nightly's code scans are here ($CodeScans)" }

  if ($Stage -eq 'candidate') {
    # --- the candidate, before the tag ----------------------------------------------
    Step "The candidate: an amd64 image built from $short"
    $image = "stayarrwhile:$tag"
    $asOf = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
    $code = Invoke-Shown { docker build --build-arg "VERSION=$tag" --build-arg "COMMIT=$short" --build-arg "PACKAGES_AS_OF=$asOf" -f (Join-Path $repo 'deploy/Dockerfile') -t $image $repo }
    Check ($code -eq 0) "Built the candidate $image (amd64)"
    $zips = Join-Path $created.Temp 'candidate'
    $code = Invoke-Shown { & $script:PowerShellExe -NoProfile -File (Join-Path $repo 'deploy/windows/build-bundle.ps1') -Version $tag -OutDir $zips }
    $bundle = Join-Path $zips "stayarrwhile-$tag-windows-amd64"
    Check ($code -eq 0 -and (Test-Path "$bundle.zip")) 'Packed the candidate into a Windows bundle'
    Test-ReleaseImage $image $tag $schema 'candidate'
    $null = Test-FreshInstall $bundle $tag $schema 'candidate'
    Test-Upgrade $prevZip $Previous $bundle $tag $schema 'candidate'
    $cand = Join-Path $Out 'candidate'
    $null = Invoke-SecurityChecks $image $tag $head $Previous $CodeScans (Join-Path $cand "stayarrwhile-$tag-security")
    # For the privacy check on the release PC: the bundle's files (its image
    # file aside: the check skips image files) and the image's binary and config.
    Copy-Item -Recurse -Path $bundle -Destination (Join-Path $cand 'bundle')
    $imageFile = Get-ChildItem -LiteralPath (Join-Path $cand 'bundle') -Filter '*.tar.gz' | Select-Object -First 1
    if ($Rehearsal -and $imageFile) {
      # The rehearsal's assets job installs it from a throwaway registry, standing in for the published image.
      New-Item -ItemType Directory -Force -Path (Join-Path $Out 'candidate-image') | Out-Null
      Move-Item -LiteralPath $imageFile.FullName -Destination (Join-Path $Out 'candidate-image/image.tar.gz')
    } elseif ($imageFile) {
      Remove-Item -Force -LiteralPath $imageFile.FullName
    }
    Save-ImageFiles $image (Join-Path $cand 'image')
    Passed 'The candidate passed every check: the release can be tagged'
    Write-Json (Join-Path $cand 'candidate.json') ([ordered]@{ version = $tag; commit = $head; previous = $Previous; passed = @($script:passed) })
    Write-Summary (@("### Release $tag, the candidate: passed", '', "Commit $head; upgrade tested from $Previous.", '') + @($script:passed | ForEach-Object { "- $_" }))
  } else {
    # --- the assets, from the published image ------------------------------------------
    if ($Rehearsal) {
      Step 'The candidate stands in for the published image, from a throwaway registry here'
      Check (Test-Path -LiteralPath $CandidateImage) "The candidate's image file is here"
      $code = Invoke-Shown { docker load -i $CandidateImage }
      Check ($code -eq 0) "Loaded stayarrwhile:$tag"
      $port = Free-Port
      $registryName = "stayarr-rel-registry-$stamp"
      $created.Containers += $registryName
      $null = Quiet { docker run -d --name $registryName -p "127.0.0.1:${port}:5000" $script:RegistryImage }
      Check ($LASTEXITCODE -eq 0) "Started a throwaway registry on localhost:$port"
      $registries = @("localhost:$port/dockerhub/stayarrwhile/stayarrwhile", "localhost:$port/ghcr/stayarrwhile/stayarrwhile")
      foreach ($r in $registries) {
        $null = Quiet { docker tag "stayarrwhile:$tag" "${r}:$tag" }
        $code = Invoke-Shown { docker push "${r}:$tag" }
        Check ($code -eq 0) "Pushed it to ${r}"
      }
      $digests = @(Quiet { docker image inspect -f '{{range .RepoDigests}}{{println .}}{{end}}' "stayarrwhile:$tag" } | Where-Object { "$_" -match '@sha256:' } | ForEach-Object { ("$_".Trim() -split '@')[1] } | Select-Object -Unique)
      Check ($digests.Count -eq 1) "Both name one digest ($($digests -join ', '))"
      $digest = $digests[0]
      Say 'Keyless signing and the revision label need the real publish: not checked in a rehearsal (images.yml''s dry run rehearses it).'
    } else {
      Step "The image Images published as $tag, read as anyone would read it"
      $registries = @($script:ImageRepos.hub, $script:ImageRepos.ghcr)
      $digest = Get-RegistryDigest $registries[0] $tag
      Check ($digest -match '^sha256:[0-9a-f]{64}$') "Docker Hub has $tag as $digest, and anyone can read it" "Docker Hub gave nothing for $tag to a read without a sign-in. Is the repository public, and did Images publish there (its log says if the Docker Hub secrets were missing)?"
      $ghcrDigest = Get-RegistryDigest $registries[1] $tag
      Check ($ghcrDigest -eq $digest) 'ghcr.io has the same image, and anyone can read it' "ghcr.io says '$ghcrDigest' to a read without a sign-in. If it's empty, make the package public: https://github.com/orgs/StayArrwhile/packages/container/package/stayarrwhile, Package settings, Change visibility. Then run the assets again."
      Check ((Get-RegistryRevision $registries[0] $digest) -eq $head) "The image says it was built from $short"
      $null = Test-PublishedSignatures $registries $digest $tag
    }

    Step "The Windows zips, from $($registries[0])@$($digest.Substring(0, 19))..."
    $name = "stayarrwhile-$tag-windows-amd64"
    $zips = Join-Path $created.Temp 'zips'
    $bundleDir = Join-Path $zips $name
    $code = Invoke-Shown { & $script:PowerShellExe -NoProfile -File (Join-Path $repo 'deploy/windows/build-bundle.ps1') -Version $tag -OutDir $zips -ImageRef "$($registries[0])@$digest" -Registries ($registries -join ',') }
    Check ($code -eq 0 -and (Test-Path "$bundleDir.zip") -and (Test-Path "$bundleDir-offline.zip")) "Built $name.zip (downloads the image) and $name-offline.zip (holds it)"
    $info = Get-Content (Join-Path $bundleDir 'bundle.json') -Raw | ConvertFrom-Json
    Check ($info.version -eq $tag -and $head.StartsWith($info.commit) -and $info.imageDigest -eq $digest) "The bundle says $tag, commit $($info.commit), image $($digest.Substring(0, 19))..."

    Step 'The image released is the image tested: the image, each zip, the upgrade, every check'
    $image = "stayarrwhile:$tag"
    Test-ReleaseImage $image $tag $schema 'published'
    # Off this runner, so the small zip's installer has to download it by its digest.
    Remove-LocalImage $image
    $text = Test-FreshInstall $bundleDir $tag $schema 'small-zip'
    Check ($text -match 'Downloaded from') 'The small zip''s installer downloaded the image by its digest'
    Remove-LocalImage $image
    $text = Test-FreshInstall "$bundleDir-offline" $tag $schema 'offline-zip'
    Check ($text -match 'Loading .*checksum matches') 'The offline zip''s installer loaded the image file inside it'
    Test-Upgrade $prevZip $Previous $bundleDir $tag $schema 'small-zip'
    $null = Quiet { docker image inspect $image }
    if ($LASTEXITCODE -ne 0) {
      $null = Quiet { docker pull "$($registries[0])@$digest" }
      $null = Quiet { docker tag "$($registries[0])@$digest" $image }
    }
    Check ("$(Quiet { docker image inspect -f '{{.Id}}' $image })".Trim() -ne '') "$image is the published image, here for the checks"

    # The README's "By the numbers", measured beside the security checks.
    $numbersOut = Join-Path $created.Temp 'numbers.txt'
    $numbersErr = Join-Path $created.Temp 'numbers.err'
    $created.Containers += "stayarr-rel-num-$stamp-1", "stayarr-rel-num-$stamp-2"
    $script:numbers = Start-Process -FilePath node -NoNewWindow -PassThru -RedirectStandardOutput $numbersOut -RedirectStandardError $numbersErr `
      -ArgumentList ('"' + (Join-Path $repo 'tools/by-the-numbers.mjs') + '" --image ' + $image + ' --name stayarr-rel-num-' + $stamp)
    $null = $script:numbers.Handle # Windows PowerShell 5.1 forgets the exit code unless the handle is read now
    $rel = Join-Path $Out 'release'
    New-Item -ItemType Directory -Force -Path $rel | Out-Null
    $reportBase = Join-Path $rel "stayarrwhile-$tag-security"
    $sec = Invoke-SecurityChecks $image $tag $head $Previous $CodeScans $reportBase
    $script:numbers.WaitForExit()
    Check ($script:numbers.ExitCode -eq 0) 'Measured "By the numbers" on the image' "$(Get-Content -Raw $numbersErr)"
    $numberRows = @(Get-Content $numbersOut | Where-Object { "$_".Trim() })

    Step 'The files that ship'
    # The report inside both zips; the SBOMs, the report and the digests beside them.
    foreach ($zip in @("$bundleDir.zip", "$bundleDir-offline.zip")) {
      Compress-Archive -Update -Path "$reportBase.md" -DestinationPath $zip
      Copy-Item -LiteralPath $zip -Destination $rel
    }
    foreach ($f in @('sbom-image.cdx.json', 'sbom-binary.cdx.json')) { Copy-Item (Join-Path $sec $f) (Join-Path $rel "$name-$f") }
    [IO.File]::WriteAllText((Join-Path $rel "$name-image-digest.txt"), ((@($registries | ForEach-Object { "$_@$digest" }) -join "`n") + "`n"))
    Save-ImageFiles $image (Join-Path $Out 'privacy')
    $files = Get-FileList $rel
    Passed "The $($files.Count) files that ship are ready"
    Write-Json (Join-Path $rel 'release.json') ([ordered]@{
        version = $tag; commit = $head; previous = $Previous; rehearsal = [bool]$Rehearsal
        digest = $digest; imageRefs = @($registries | ForEach-Object { "$_@$digest" })
        numbers = $numberRows; files = $files; passed = @($script:passed)
      })
    Write-Summary (@("### Release $tag, the assets: passed", '', "Image $($registries[0])@$digest, commit $head.", '', '| File | Bytes | SHA-256 |', '|---|---|---|') +
      @($files | ForEach-Object { "| $($_.name) | $($_.bytes) | ``$($_.sha256)`` |" }) + @('', 'By the numbers:', '') + $numberRows + @('') + @($script:passed | ForEach-Object { "- $_" }))
  }
  Say "Checks passed: $($script:passed.Count)"
  Step-Times
} catch {
  $failed = $true
  Write-Host ''
  Write-Host "::error::Release $Version, the $Stage, stopped: $($_.Exception.Message -replace "`n", ' ')"
  Write-Host "  $($script:passed.Count) checks had passed."
  Step-Times
} finally {
  Clean-Up
}
if ($failed) { exit 1 }
exit 0
