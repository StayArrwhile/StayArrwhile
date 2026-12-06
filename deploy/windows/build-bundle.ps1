<#
.SYNOPSIS
  Packs StayArrwhile into one zip to copy to another PC with Docker Desktop.

.DESCRIPTION
  Run on the machine that has this repository. It uses the image
  stayarrwhile:<version> (building it if it is missing), saves it compressed,
  and puts it in dist\ with install.cmd, install.ps1 and the compose file.
  Nothing is pushed or uploaded anywhere.

  With -ImageRef (once the images are published, PUBLISH_IMAGES): the image
  is the published one, pulled by its exact digest, and two zips are made:
    stayarrwhile-<version>-windows-<arch>.zip          the installer, no image:
                                                        install.cmd downloads it
                                                        from Docker Hub or ghcr.io
                                                        by that digest
    stayarrwhile-<version>-windows-<arch>-offline.zip  the same with the image file
  Both carry the digest (bundle.json and image-digest.txt).

  A release's zips are made on GitHub's runners, under pwsh on Linux, by the
  Release workflow (tools/release/build.ps1); this runs on Windows as well.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File deploy\windows\build-bundle.ps1
.EXAMPLE
  powershell -ExecutionPolicy Bypass -File deploy\windows\build-bundle.ps1 -Arch arm64
.EXAMPLE
  powershell -ExecutionPolicy Bypass -File deploy\windows\build-bundle.ps1 -Version v0.4.6 -ImageRef docker.io/stayarrwhile/stayarrwhile@sha256:<the release's manifest list digest>
#>
[CmdletBinding()]
param(
  # Defaults to `git describe`, e.g. v0.2.4 on the tag.
  [string]$Version,
  [ValidateSet('amd64', 'arm64')][string]$Arch = 'amd64',
  [string]$OutDir,
  # The published image, by its exact digest (repo@sha256:...): the manifest
  # list's, as images.yml published it. Empty: the image built here, in the zip.
  [string]$ImageRef,
  # Where install.cmd downloads that digest from, in order. The release's
  # registries; a rehearsal (the Release workflow's) names its throwaway
  # registry instead. Comma-separated as well: powershell -File
  # passes a list as one argument.
  [string[]]$Registries = @('docker.io/stayarrwhile/stayarrwhile', 'ghcr.io/stayarrwhile/stayarrwhile')
)

$ErrorActionPreference = 'Stop'
# Forward slashes: Windows takes them, and the release's runs on GitHub's
# Linux runners build the zips with this script under pwsh.
$repo = (Resolve-Path (Join-Path $PSScriptRoot '../..')).Path
if (-not $OutDir) { $OutDir = Join-Path $repo 'dist' }

function Step([string]$text) { Write-Host ''; Write-Host "==> $text" -ForegroundColor Cyan }
function Fail([string]$text) { Write-Host "  $text" -ForegroundColor Red; exit 1 }
function Quiet([scriptblock]$command) { $ErrorActionPreference = 'Continue'; & $command 2>$null }

Push-Location $repo
try {
  $commit = (Quiet { git rev-parse --short HEAD })
  # Default: the newest release tag, e.g. v0.2.4.
  if (-not $Version) {
    $Version = Quiet { git describe --tags --abbrev=0 --match 'v[0-9]*' }
    if (-not $Version) { Fail 'No release tag yet: tag the release first, or pass -Version.' }
  }
  $Version = "$Version".Trim()

  $image = "stayarrwhile:$Version"
  if ($Arch -eq 'arm64') { $image = "stayarrwhile:$Version-arm64" }

  # The published image's digest and where the installer downloads it from:
  # Docker Hub first, then ghcr.io, by the same digest (never a tag).
  $digest = ''
  $refs = @()
  if ($ImageRef) {
    if ($ImageRef -notmatch '^[a-z0-9][a-z0-9._:/-]*@(sha256:[0-9a-f]{64})$') { Fail "-ImageRef must name the image by its exact digest (repo@sha256:...), not '$ImageRef'." }
    $digest = $Matches[1]
    $refs = @($Registries | ForEach-Object { "$_" -split ',' } | ForEach-Object { $_.Trim() } | Where-Object { $_ } | ForEach-Object { "$_@$digest" })
    if (-not $refs.Count) { Fail '-Registries names no registry to download the image from.' }
    Step "Pulling the published image $ImageRef ($Arch)"
    docker pull --platform "linux/$Arch" $ImageRef
    if ($LASTEXITCODE -ne 0) { Fail "Couldn't pull $ImageRef." }
    docker tag $ImageRef $image
    if ($LASTEXITCODE -ne 0) { Fail "Couldn't tag $ImageRef as $image." }
  }

  Step "Image $image"
  $null = Quiet { docker image inspect $image }
  if ($LASTEXITCODE -ne 0) {
    # Build only from exactly that tag with no local changes, so the image
    # really is that release.
    $here = Quiet { git describe --tags --exact-match --dirty }
    if ("$here".Trim() -ne $Version) {
      Fail "$image isn't built, and this checkout isn't exactly $Version (it's '$here'). Build it from the tag: git switch --detach $Version, run this script, then git switch main."
    }
    Write-Host "  Not built yet; building it (several minutes)."
    # PACKAGES_AS_OF: a fresh apk upgrade, never a cached one (deploy/Dockerfile).
    $asOf = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
    $buildArgs = @('--build-arg', "VERSION=$Version", '--build-arg', "COMMIT=$commit", '--build-arg', "PACKAGES_AS_OF=$asOf", '-f', 'deploy/Dockerfile', '-t', $image)
    if ($Arch -eq 'arm64') {
      docker buildx build --platform linux/arm64 --load @buildArgs .
    } else {
      docker build @buildArgs .
    }
    if ($LASTEXITCODE -ne 0) { Fail 'The image build failed.' }
  }
  $imgArch = docker image inspect $image --format '{{.Architecture}}'
  if ($imgArch -ne $Arch) { Fail "$image is $imgArch, not $Arch." }
  $platform = "linux/$Arch"
  $reported = docker run --rm --platform $platform $image version
  if ($LASTEXITCODE -ne 0) { Fail "$image does not start." }
  if ($reported -notmatch [regex]::Escape($Version)) { Fail "$image reports '$reported', not $Version." }
  Write-Host "  $reported"

  $name = "stayarrwhile-$Version-windows-$Arch"
  $utf8 = New-Object Text.UTF8Encoding $false
  $offlineName = "$name-offline"
  $built = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')

  # One bundle folder and its zip: the installer and its files, with the
  # image file or (-ImageRef) without it.
  function New-Bundle([string]$folder, [bool]$withImage) {
    $dir = Join-Path $OutDir $folder
    $zip = "$dir.zip"
    Step "Packing $dir"
    if (Test-Path $dir) { Remove-Item -Recurse -Force $dir }
    if (Test-Path $zip) { Remove-Item -Force $zip }
    New-Item -ItemType Directory -Force -Path $dir | Out-Null

    $bundle = [ordered]@{ version = $Version; commit = "$commit"; arch = $Arch; image = $image }
    if ($withImage) {
      $tar = Join-Path $dir "$name.tar"
      $gz = "$tar.gz"
      # The published image's platform only (it was pulled for one).
      if ($ImageRef) { docker save --platform "linux/$Arch" -o $tar $image } else { docker save -o $tar $image }
      if ($LASTEXITCODE -ne 0) { Fail 'docker save failed.' }
      $in = [IO.File]::OpenRead($tar)
      $out = [IO.File]::Create($gz)
      $gzip = New-Object IO.Compression.GZipStream($out, [IO.Compression.CompressionLevel]::Optimal)
      try { $in.CopyTo($gzip) } finally { $gzip.Dispose(); $out.Dispose(); $in.Dispose() }
      Remove-Item -Force $tar
      $bundle.imageFile = (Split-Path $gz -Leaf)
      $bundle.imageSha256 = (Get-FileHash -Algorithm SHA256 $gz).Hash.ToLower()
    }
    if ($ImageRef) {
      # Where install.cmd downloads it when there is no image file: by digest.
      $bundle.imageDigest = $digest
      $bundle.imageRefs = $refs
      $bundle.offlineZip = "$offlineName.zip"
      [IO.File]::WriteAllText((Join-Path $dir 'image-digest.txt'), (($refs -join "`n") + "`n"), $utf8)
    }
    $bundle.built = $built

    foreach ($f in 'install.ps1', 'compose-settings.ps1', 'image-source.ps1', 'install.cmd', 'docker-compose.yml', 'README.md') {
      Copy-Item (Join-Path $PSScriptRoot $f) $dir
    }
    $notes = Join-Path $repo ("docs/release-notes-" + ($Version -replace '^v', '' -replace '-.*$', '') + '.md')
    if (Test-Path $notes) {
      # The notes link other notes in the repo ("[v0.4.1](release-notes-0.4.1.md)"),
      # which the zip doesn't hold: such a link keeps its words and loses the
      # link (F32's nit). Web links stay.
      $text = [IO.File]::ReadAllText($notes)
      $text = [regex]::Replace($text, '(?<!!)\[([^\]]+)\]\((?!https?:|mailto:|#)[^)\s]+\.md(?:#[^)]*)?\)', '$1')
      [IO.File]::WriteAllText((Join-Path $dir 'RELEASE-NOTES.md'), $text, $utf8)
    }
    # The pause/resume scripts for the old *arr apps, for side-by-side testing.
    Copy-Item -Recurse (Join-Path $PSScriptRoot 'arr-pause') (Join-Path $dir 'arr-pause')
    # Fill the music library from a chart or a curated list.
    Copy-Item -Recurse (Join-Path $PSScriptRoot 'music-lists') (Join-Path $dir 'music-lists')
    [IO.File]::WriteAllText((Join-Path $dir 'bundle.json'), ($bundle | ConvertTo-Json), $utf8)

    Compress-Archive -Path (Join-Path $dir '*') -DestinationPath $zip
    $mb = [math]::Round((Get-Item $zip).Length / 1MB, 1)
    Write-Host "  Bundle ready: $zip ($mb MB)" -ForegroundColor Green
  }

  if ($ImageRef) {
    # The installer, which downloads the published image by its digest, and
    # the same with the image file for a PC that can't download it.
    New-Bundle $name $false
    New-Bundle $offlineName $true
  } else {
    New-Bundle $name $true
  }
  Write-Host ''
  Write-Host '  Copy it to the other PC, unzip it, and double-click install.cmd.'
} finally {
  Pop-Location
}
