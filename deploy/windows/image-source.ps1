# Where install.ps1 gets the StayArrwhile image. Dot-sourced by install.ps1;
# tested by image-source.test.ps1 with a stand-in for docker (no registry is
# ever contacted by the tests).
#
# In order:
#   1. the image file beside the installer (the offline zip, or any bundle
#      made before the images were published): its checksum is checked
#      against bundle.json, then docker load;
#   2. the image already on this PC by the release's exact digest (a re-run);
#   3. Docker Hub by that exact digest, then ghcr.io by the same digest.
#      Never by a tag: the digest names the release's own content, and Docker
#      checks every byte it downloads against it. bundle.json's imageRefs
#      list them; the signed SHA256SUMS vouch for the zip that holds it.
# The image is then tagged as before (bundle.json's image, stayarrwhile:vX.Y.Z),
# so docker-compose.yml, .env and upgrades don't change.

# [registry[:port]/]repo@sha256:<64 hex>: an exact digest, never a tag alone.
$imageDigestRef = '^[a-z0-9][a-z0-9._:/-]*@sha256:[0-9a-f]{64}$'

# The registry a reference names, in words.
function Get-RegistryName([string]$ref) {
  if ($ref -like 'ghcr.io/*') { return 'GitHub (ghcr.io)' }
  # A first part with a dot or a port, or localhost, is a registry's address.
  $first = ($ref -split '/')[0]
  if ($ref -like 'docker.io/*' -or ($first -notmatch '[.:]' -and $first -ne 'localhost')) { return 'Docker Hub' }
  return $first
}

# Why a docker pull failed, from its output: a kind and plain words.
function Get-PullFailure([string]$text) {
  if ($text -match 'toomanyrequests|429|rate limit') { return @('rate', 'it is limiting downloads from your address for now (a rate limit)') }
  if ($text -match 'proxyconnect') { return @('proxy', 'the proxy this PC uses refused the connection') }
  if ($text -match 'no such host|dial tcp|i/o timeout|network is unreachable|connection refused|connection reset|TLS handshake|lookup [^ ]+ on') {
    return @('network', "this PC couldn't reach it (no internet, a firewall or a proxy)")
  }
  if ($text -match 'manifest unknown|not found|does not exist') { return @('missing', "it doesn't have this release's image") }
  if ($text -match 'unauthorized|denied|authentication required') { return @('denied', 'it refused the download') }
  if ($text -match 'no space left') { return @('disk', 'Docker Desktop ran out of disk space') }
  $last = @($text -split "`r?`n" | Where-Object { $_.Trim() }) | Select-Object -Last 1
  return @('other', "it failed: $last")
}

# What to do next, for the failures seen.
function Get-PullAdvice([string[]]$kinds, [string]$offlineZip) {
  $offline = "or download the offline zip ($offlineZip) from the same release page, unzip it and run its install.cmd: it holds the image and needs no download."
  if ($kinds -contains 'disk') { return 'Free some space for Docker Desktop (Settings > Resources > Disk image size), then run install.cmd again.' }
  if (@($kinds | Where-Object { $_ -ne 'rate' }).Count -eq 0) { return "Try again in an hour or so, $offline" }
  if (@($kinds | Where-Object { $_ -notin 'network', 'proxy' }).Count -eq 0) {
    return "Check this PC is online (and, behind a proxy, Docker Desktop's Settings > Resources > Proxies), then run install.cmd again, $offline"
  }
  return "Run install.cmd again later, $offline"
}

# The real docker, returning its exit code and its output (stdout and stderr).
$script:ImageDocker = {
  param([string[]]$DockerArgs)
  $ErrorActionPreference = 'Continue'
  $out = & docker @DockerArgs 2>&1 | ForEach-Object { "$_" }
  [pscustomobject]@{ Code = $LASTEXITCODE; Text = (@($out) -join "`n") }
}

<#
  Gets the bundle's image onto this PC and tags it as $Bundle.image.
  Returns @{ Ok; Source; Message; Fix }: Source is 'file', 'local' or the
  reference it was pulled from; on failure Message and Fix say what happened
  and what to do. $Docker stands in for docker in the tests; $Say prints.
#>
function Get-BundleImage {
  param($Bundle, [string]$BundleDir, [scriptblock]$Docker = $script:ImageDocker, [scriptblock]$Say = { param($t) Write-Host "  $t" })
  $fail = { param($m, $f) [pscustomobject]@{ Ok = $false; Source = ''; Message = $m; Fix = $f } }

  # 1. The image file beside the installer.
  if ($Bundle.imageFile) {
    $file = Join-Path $BundleDir $Bundle.imageFile
    if (Test-Path -LiteralPath $file) {
      $expected = "$($Bundle.imageSha256)".ToLower()
      $actual = (Get-FileHash -Algorithm SHA256 -LiteralPath $file).Hash.ToLower()
      if ($expected -and $actual -ne $expected) {
        return (& $fail "$($Bundle.imageFile) is damaged (its checksum doesn't match)." 'Copy the bundle again; the copy was probably cut short.')
      }
      & $Say "Loading $($Bundle.imageFile) (its checksum matches)."
      $r = & $Docker @('load', '-i', $file)
      if ($r.Code -ne 0) { return (& $fail 'Docker could not load the image.' 'Check Docker Desktop has free disk space (Settings > Resources).') }
      return [pscustomobject]@{ Ok = $true; Source = 'file'; Message = ''; Fix = '' }
    }
    if (-not $Bundle.imageRefs) {
      return (& $fail "$($Bundle.imageFile) is missing from the bundle folder." 'Copy the whole bundle folder again.')
    }
  }

  $refs = @($Bundle.imageRefs | Where-Object { $_ })
  if (-not $refs.Count) {
    return (& $fail "bundle.json names neither an image file nor where to download the image." 'Download the release zip again.')
  }
  foreach ($ref in $refs) {
    if ($ref -notmatch $imageDigestRef) {
      return (& $fail "bundle.json names the image as $ref, not by an exact digest." 'Download the release zip again; a bundle from the release page always names the digest.')
    }
  }

  # 2. Already here (a re-run, or an upgrade to the same release).
  foreach ($ref in $refs) {
    if ((& $Docker @('image', 'inspect', $ref)).Code -eq 0) {
      $null = & $Docker @('tag', $ref, $Bundle.image)
      & $Say "The image is already on this PC ($($Bundle.imageDigest))."
      return [pscustomobject]@{ Ok = $true; Source = 'local'; Message = ''; Fix = '' }
    }
  }

  # 3. Download by digest: Docker Hub, then ghcr.io.
  $why = @()
  $kinds = @()
  foreach ($ref in $refs) {
    $where = Get-RegistryName $ref
    & $Say "Downloading the image from $where by its exact digest (about 75 MB)..."
    $r = & $Docker @('pull', $ref)
    if ($r.Code -eq 0) {
      $t = & $Docker @('tag', $ref, $Bundle.image)
      if ($t.Code -ne 0) { return (& $fail 'Docker downloaded the image but could not name it.' 'Run install.cmd again.') }
      & $Say "Downloaded from $where; Docker checked it against the digest."
      return [pscustomobject]@{ Ok = $true; Source = $ref; Message = ''; Fix = '' }
    }
    $f = Get-PullFailure $r.Text
    $kinds += $f[0]
    $why += "$($where): $($f[1])"
    & $Say "$where didn't work: $($f[1])."
  }
  $offlineZip = $(if ($Bundle.offlineZip) { $Bundle.offlineZip } else { 'the ...-offline.zip' })
  return (& $fail ("Docker couldn't download the image. " + ($why -join '; ') + '.') (Get-PullAdvice $kinds $offlineZip))
}
