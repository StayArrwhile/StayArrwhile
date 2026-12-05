<#
.SYNOPSIS
  Tests where install.ps1 gets the image (image-source.ps1): the file beside
  it, the image already here, Docker Hub by digest, then ghcr.io. A stand-in
  answers for docker, so no registry is contacted and nothing is pulled.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File deploy\windows\image-source.test.ps1
#>
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'image-source.ps1')

$failures = 0
function Expect([bool]$ok, [string]$what) {
  if ($ok) { Write-Host "  ok    $what" -ForegroundColor Green } else { Write-Host "  FAIL  $what" -ForegroundColor Red; $script:failures++ }
}

$digest = 'sha256:' + ('ab' * 32)
$hub = "docker.io/stayarrwhile/stayarrwhile@$digest"
$ghcr = "ghcr.io/stayarrwhile/stayarrwhile@$digest"

# A stand-in for docker: records each call; answers from $answers, keyed by
# "pull <ref>", "image inspect <ref>", "load", "tag"; anything else succeeds.
function New-FakeDocker([hashtable]$answers) {
  $calls = New-Object System.Collections.ArrayList
  $docker = {
    param([string[]]$DockerArgs)
    $null = $calls.Add(($DockerArgs -join ' '))
    $key = $DockerArgs[0]
    if ($DockerArgs[0] -in 'pull', 'image') { $key = ($DockerArgs -join ' ') -replace '^image inspect', 'inspect' }
    if ($answers.ContainsKey($key)) { return $answers[$key] }
    if ($key -like 'inspect *') { return [pscustomobject]@{ Code = 1; Text = 'Error: No such image' } }
    return [pscustomobject]@{ Code = 0; Text = '' }
  }.GetNewClosure()
  return @{ Docker = $docker; Calls = $calls }
}
$quiet = { param($t) }
$bundle = {
  param([hashtable]$more)
  $b = @{ version = 'v0.4.5'; image = 'stayarrwhile:v0.4.5'; imageDigest = $digest; imageRefs = @($hub, $ghcr); offlineZip = 'stayarrwhile-v0.4.5-windows-amd64-offline.zip' }
  foreach ($k in $more.Keys) { $b[$k] = $more[$k] }
  [pscustomobject]$b
}
$ok = [pscustomobject]@{ Code = 0; Text = 'Status: Downloaded newer image' }

$root = Join-Path ([IO.Path]::GetTempPath()) ('stayarr-imagetest-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $root | Out-Null
try {
  Write-Host 'Docker Hub by digest'
  $f = New-FakeDocker @{ "pull $hub" = $ok }
  $r = Get-BundleImage -Bundle (& $bundle @{}) -BundleDir $root -Docker $f.Docker -Say $quiet
  Expect ($r.Ok -and $r.Source -eq $hub) 'pulls from Docker Hub by the exact digest'
  Expect ($f.Calls -contains "tag $hub stayarrwhile:v0.4.5") 'tags it as the release, as before'
  Expect (-not ($f.Calls -match '^pull .*:v0\.4\.5$')) 'never pulls by a tag'
  Expect (-not ($f.Calls -like "pull $ghcr")) 'ghcr.io is not asked'

  Write-Host 'Docker Hub fails: ghcr.io by the same digest'
  $f = New-FakeDocker @{ "pull $hub" = [pscustomobject]@{ Code = 1; Text = 'Error response from daemon: toomanyrequests: You have reached your pull rate limit.' }; "pull $ghcr" = $ok }
  $r = Get-BundleImage -Bundle (& $bundle @{}) -BundleDir $root -Docker $f.Docker -Say $quiet
  Expect ($r.Ok -and $r.Source -eq $ghcr) 'falls back to ghcr.io'
  Expect ($f.Calls -contains "tag $ghcr stayarrwhile:v0.4.5") 'tags the ghcr.io image as the release'

  Write-Host 'Both fail: plain words and the offline zip'
  $f = New-FakeDocker @{
    "pull $hub"  = [pscustomobject]@{ Code = 1; Text = 'Error response from daemon: Get "https://registry-1.docker.io/v2/": dial tcp: lookup registry-1.docker.io on 192.0.2.1:53: no such host' }
    "pull $ghcr" = [pscustomobject]@{ Code = 1; Text = 'Error response from daemon: Get "https://ghcr.io/v2/": dial tcp: i/o timeout' }
  }
  $r = Get-BundleImage -Bundle (& $bundle @{}) -BundleDir $root -Docker $f.Docker -Say $quiet
  Expect (-not $r.Ok) 'fails'
  Expect ($r.Message -match "Docker Hub: this PC couldn't reach it" -and $r.Message -match 'GitHub \(ghcr\.io\)') 'says why, per registry, in plain words'
  Expect ($r.Fix -match 'online' -and $r.Fix -match 'stayarrwhile-v0\.4\.5-windows-amd64-offline\.zip') 'next step: check the connection, or the offline zip'

  $f = New-FakeDocker @{
    "pull $hub"  = [pscustomobject]@{ Code = 1; Text = 'toomanyrequests: rate limit' }
    "pull $ghcr" = [pscustomobject]@{ Code = 1; Text = 'error from registry: 429 Too Many Requests' }
  }
  $r = Get-BundleImage -Bundle (& $bundle @{}) -BundleDir $root -Docker $f.Docker -Say $quiet
  Expect ($r.Fix -match '^Try again in an hour' -and $r.Fix -match 'offline zip') 'a rate limit: try again later, or the offline zip'
  Expect ($r.Message -match 'rate limit') 'says it is a rate limit'

  Write-Host 'The image file beside the installer: no download'
  $tar = Join-Path $root 'image.tar.gz'
  [IO.File]::WriteAllText($tar, 'not really an image')
  $sha = (Get-FileHash -Algorithm SHA256 $tar).Hash.ToLower()
  $f = New-FakeDocker @{}
  $r = Get-BundleImage -Bundle (& $bundle @{ imageFile = 'image.tar.gz'; imageSha256 = $sha }) -BundleDir $root -Docker $f.Docker -Say $quiet
  Expect ($r.Ok -and $r.Source -eq 'file') 'loads the file'
  Expect ($f.Calls -contains "load -i $tar") 'with docker load'
  Expect (-not ($f.Calls -like 'pull *')) 'and pulls nothing'

  $r = Get-BundleImage -Bundle (& $bundle @{ imageFile = 'image.tar.gz'; imageSha256 = ('0' * 64) }) -BundleDir $root -Docker (New-FakeDocker @{}).Docker -Say $quiet
  Expect (-not $r.Ok -and $r.Message -match 'damaged') "a damaged file stops it, as today's check does"

  Write-Host 'Already here: no download'
  $f = New-FakeDocker @{ "inspect $hub" = $ok }
  $r = Get-BundleImage -Bundle (& $bundle @{}) -BundleDir $root -Docker $f.Docker -Say $quiet
  Expect ($r.Ok -and $r.Source -eq 'local' -and -not ($f.Calls -like 'pull *')) 'uses the image this PC has by that digest'

  Write-Host 'Only exact digests'
  $r = Get-BundleImage -Bundle (& $bundle @{ imageRefs = @('stayarrwhile/stayarrwhile:latest') }) -BundleDir $root -Docker (New-FakeDocker @{}).Docker -Say $quiet
  Expect (-not $r.Ok -and $r.Message -match 'not by an exact digest') 'a tag is refused'
  $mirror = "registry.example:5000/stayarrwhile/stayarrwhile@$digest"
  $f = New-FakeDocker @{ "pull $mirror" = $ok }
  $r = Get-BundleImage -Bundle (& $bundle @{ imageRefs = @($mirror) }) -BundleDir $root -Docker $f.Docker -Say $quiet
  Expect ($r.Ok -and $r.Source -eq $mirror) 'a registry with a port, by digest, is fine'
  $r = Get-BundleImage -Bundle ([pscustomobject]@{ image = 'stayarrwhile:v0.4.5'; imageFile = 'gone.tar.gz' }) -BundleDir $root -Docker (New-FakeDocker @{}).Docker -Say $quiet
  Expect (-not $r.Ok -and $r.Message -match 'missing from the bundle folder') "an old bundle without its image file says so, as before"

  Write-Host 'Failures in words'
  Expect ((Get-PullFailure 'proxyconnect tcp: dial tcp 192.0.2.9:3128: connect: connection refused')[0] -eq 'proxy') 'a proxy'
  Expect ((Get-PullFailure 'manifest unknown')[0] -eq 'missing') 'not published there'
  Expect ((Get-PullFailure 'write /var/lib/docker/x: no space left on device')[0] -eq 'disk') 'no disk space'
  Expect ((Get-PullAdvice @('disk') 'x.zip') -match 'Disk image size') 'no disk space: free some'
  Expect ((Get-RegistryName $hub) -eq 'Docker Hub' -and (Get-RegistryName $ghcr) -eq 'GitHub (ghcr.io)') 'registry names'
  Expect ((Get-RegistryName "stayarrwhile/stayarrwhile@$digest") -eq 'Docker Hub') "a bare name is Docker Hub's"
  Expect ((Get-RegistryName "localhost:5011/s/s@$digest") -eq 'localhost:5011' -and (Get-RegistryName $mirror) -eq 'registry.example:5000') 'another registry is named by its address'
} finally {
  Remove-Item -Recurse -Force $root
}

Write-Host ''
if ($failures) { Write-Host "$failures failed" -ForegroundColor Red; exit 1 }
Write-Host 'image-source: all passed' -ForegroundColor Green
