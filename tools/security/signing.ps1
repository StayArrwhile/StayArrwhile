# Signing a release's checksums with cosign (field notes F27, v0.4.0). The
# owner chose (27 Nov 2026): cosign with its own key pair, offline, with the
# key's password kept DPAPI-protected (only the owner's Windows account can
# read it), so releases sign unattended.
#
#   .dev\cosign.key               the private key (encrypted with the password; never committed)
#   .dev\cosign.password.dpapi    the password, DPAPI-protected (never committed)
#   deploy\cosign.pub             the public key (committed: anyone checks signatures with it)
#
# tools\signing-setup.ps1 makes them, once, run by the owner. tools\release.ps1
# signs each release's SHA256SUMS file and checks the signature. Dot-source
# this file for the functions below.
#
# cosign is the official image, pinned by digest, and runs with no network
# at all (--network none): nothing goes to a transparency log or anywhere
# else. That is the owner's choice; it is why checking a signature needs
# --insecure-ignore-tlog=true (the warning cosign prints says so).
#
# Anyone checks a release with the public key:
#   cosign verify-blob --key deploy/cosign.pub --bundle <SHA256SUMS>.sigstore.json --insecure-ignore-tlog=true <SHA256SUMS>
#   sha256sum -c <SHA256SUMS>

$script:CosignImage = 'ghcr.io/sigstore/cosign/cosign:v3.1.6@sha256:7d08ec40d6f6fd9ced81a498c367ee6d4dd90d73218f58a791f78661bdbef769'

# A signing config with no services: cosign signs with the key alone.
$script:OfflineSigningConfig = '{"mediaType":"application/vnd.dev.sigstore.signingconfig.v0.2+json","caUrls":[],"oidcUrls":[],"rekorTlogUrls":[],"tsaUrls":[],"rekorTlogConfig":{"selector":"ANY"},"tsaConfig":{"selector":"ANY"}}'

function Get-SigningPaths([string]$root) {
  return [pscustomobject]@{
    Key      = Join-Path $root '.dev\cosign.key'
    Password = Join-Path $root '.dev\cosign.password.dpapi'
    Public   = Join-Path $root 'deploy\cosign.pub'
  }
}

# Runs cosign in a throwaway folder that holds only what it needs. The
# password, if any, reaches the container through COSIGN_PASSWORD for this
# one call and is cleared at once; it is never printed or written to disk.
function Invoke-Cosign {
  param([string[]]$Arguments, [string]$Folder, [securestring]$Password)
  $prevPref = $ErrorActionPreference
  $ErrorActionPreference = 'Continue'
  $env:COSIGN_PASSWORD = ''
  try {
    if ($Password) {
      $bstr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($Password)
      try { $env:COSIGN_PASSWORD = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($bstr) } finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($bstr) }
    }
    $out = & docker run --rm --network none -e COSIGN_PASSWORD -v "${Folder}:/w" -w /w $script:CosignImage @Arguments 2>&1 | ForEach-Object { "$_" }
    return [pscustomobject]@{ Code = $LASTEXITCODE; Text = ($out -join "`n") }
  } finally {
    Remove-Item Env:COSIGN_PASSWORD -ErrorAction SilentlyContinue
    $ErrorActionPreference = $prevPref
  }
}

function New-CosignKeyPair([string]$Folder, [securestring]$Password) {
  return Invoke-Cosign -Arguments @('generate-key-pair') -Folder $Folder -Password $Password
}

# Signs $File with the key; writes <File>.sigstore.json beside it. Returns the bundle's path.
function Protect-ReleaseFile {
  param([string]$File, [string]$KeyPath, [securestring]$Password)
  if (-not (Test-Path -LiteralPath $KeyPath)) { throw "No signing key at ${KeyPath}: run tools\signing-setup.ps1 first (once)." }
  $work = Join-Path ([IO.Path]::GetTempPath()) ("stayarr-sign-" + [guid]::NewGuid().ToString('N'))
  New-Item -ItemType Directory -Path $work | Out-Null
  try {
    $name = Split-Path $File -Leaf
    Copy-Item -LiteralPath $File (Join-Path $work $name)
    Copy-Item -LiteralPath $KeyPath (Join-Path $work 'cosign.key')
    [IO.File]::WriteAllText((Join-Path $work 'offline.json'), $script:OfflineSigningConfig)
    $r = Invoke-Cosign -Folder $work -Password $Password -Arguments @('sign-blob', '--key', 'cosign.key', '--signing-config', 'offline.json', '--bundle', "$name.sigstore.json", $name)
    if ($r.Code -ne 0) { throw "cosign couldn't sign ${name}: $($r.Text)" }
    $bundle = "$File.sigstore.json"
    Copy-Item -LiteralPath (Join-Path $work "$name.sigstore.json") $bundle
    return $bundle
  } finally {
    Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
  }
}

# True when $Bundle is a good signature of $File by the key whose public half is $PublicKey.
function Test-ReleaseSignature {
  param([string]$File, [string]$Bundle, [string]$PublicKey)
  $work = Join-Path ([IO.Path]::GetTempPath()) ("stayarr-verify-" + [guid]::NewGuid().ToString('N'))
  New-Item -ItemType Directory -Path $work | Out-Null
  try {
    $name = Split-Path $File -Leaf
    Copy-Item -LiteralPath $File (Join-Path $work $name)
    Copy-Item -LiteralPath $Bundle (Join-Path $work 'sig.sigstore.json')
    Copy-Item -LiteralPath $PublicKey (Join-Path $work 'cosign.pub')
    $r = Invoke-Cosign -Folder $work -Arguments @('verify-blob', '--key', 'cosign.pub', '--bundle', 'sig.sigstore.json', '--insecure-ignore-tlog=true', $name)
    return ($r.Code -eq 0 -and $r.Text -match 'Verified OK')
  } finally {
    Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
  }
}

# The password, from its DPAPI-protected file (readable only by the Windows account that wrote it).
function Read-SigningPassword([string]$Path) {
  if (-not (Test-Path -LiteralPath $Path)) { throw "No signing password at ${Path}: run tools\signing-setup.ps1 first (once)." }
  return (Get-Content -LiteralPath $Path -Raw).Trim() | ConvertTo-SecureString
}
