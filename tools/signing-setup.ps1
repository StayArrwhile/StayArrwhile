<#
.SYNOPSIS
  Makes StayArrwhile's release-signing key, once. Run it yourself, in your
  own terminal: it asks for the key's password, which only you should know.

.DESCRIPTION
  Field notes F27 (the owner's choice, 27 Nov 2026): every release's
  SHA256SUMS file is signed with cosign, offline, using a key pair of the
  project's own. This script:

    1. refuses if a key already exists (it never overwrites one);
    2. asks for a password twice (at least 16 characters; nothing is shown);
    3. runs cosign generate-key-pair (the official image, pinned, with no
       network), which writes
         .dev\cosign.key      the private key, encrypted with the password
         deploy\cosign.pub    the public key, to commit;
    4. keeps the password DPAPI-protected in .dev\cosign.password.dpapi, so
       tools\release.ps1 can sign unattended (only your Windows account on
       this PC can read it);
    5. prints the paths, and a reminder to back up the key and the password.

  .dev\ is never committed. Back up .dev\cosign.key and the password in your
  password manager: without them, later releases need a new key, and
  everyone has to be told the new public key.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File tools\signing-setup.ps1
#>
[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
. (Join-Path $PSScriptRoot 'security\signing.ps1')
# The main checkout, where .dev\ lives and tools\release.ps1 looks for the
# key, also when this runs from a worktree.
$list = & { $ErrorActionPreference = 'Continue'; git -C $repo worktree list --porcelain 2>$null }
$main = (@($list)[0] -replace '^worktree ', '').Trim()
if ($main -and (Test-Path -LiteralPath $main)) { $repo = (Resolve-Path -LiteralPath $main).Path }
$paths = Get-SigningPaths $repo
Write-Host "Making the release-signing key for $repo"

foreach ($p in @($paths.Key, $paths.Password, $paths.Public)) {
  if (Test-Path -LiteralPath $p) {
    Write-Host "There is already a signing key: $p" -ForegroundColor Yellow
    Write-Host 'Nothing was changed. A new key means telling everyone its new public key: remove the old files yourself first if you really mean to.'
    exit 1
  }
}
& { $ErrorActionPreference = 'Continue'; $null = docker info 2>$null }
if ($LASTEXITCODE -ne 0) { Write-Host 'Docker is not running: start Docker Desktop and run this again.' -ForegroundColor Yellow; exit 1 }

function Plain([securestring]$s) {
  $b = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($s)
  try { return [Runtime.InteropServices.Marshal]::PtrToStringBSTR($b) } finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($b) }
}
$first = Read-Host -AsSecureString 'A password for the signing key (16 characters or more)'
$again = Read-Host -AsSecureString 'The same password again'
$a = Plain $first; $b = Plain $again
$same = ($a -ceq $b); $long = ($a.Length -ge 16)
$a = $null; $b = $null
if (-not $same) { Write-Host 'The two passwords differ. Nothing was made.' -ForegroundColor Yellow; exit 1 }
if (-not $long) { Write-Host 'The password needs 16 characters or more. Nothing was made.' -ForegroundColor Yellow; exit 1 }

$work = Join-Path ([IO.Path]::GetTempPath()) ('stayarr-keygen-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $work | Out-Null
try {
  $r = New-CosignKeyPair -Folder $work -Password $first
  if ($r.Code -ne 0 -or -not (Test-Path (Join-Path $work 'cosign.key'))) { throw "cosign couldn't make the key pair: $($r.Text)" }
  New-Item -ItemType Directory -Force -Path (Split-Path $paths.Key) | Out-Null
  Move-Item (Join-Path $work 'cosign.key') $paths.Key
  Move-Item (Join-Path $work 'cosign.pub') $paths.Public
  # DPAPI (CurrentUser): only this Windows account on this PC can read it back.
  ConvertFrom-SecureString $first | Set-Content -Encoding ascii -LiteralPath $paths.Password
} finally {
  Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
}

# Prove the pair works before saying so: sign a scrap and check it.
$probe = Join-Path ([IO.Path]::GetTempPath()) ('stayarr-signprobe-' + [guid]::NewGuid().ToString('N') + '.txt')
[IO.File]::WriteAllText($probe, "signing check $(Get-Date -Format s)`n")
try {
  $bundle = Protect-ReleaseFile -File $probe -KeyPath $paths.Key -Password (Read-SigningPassword $paths.Password)
  $ok = Test-ReleaseSignature -File $probe -Bundle $bundle -PublicKey $paths.Public
} finally {
  Remove-Item -LiteralPath $probe, "$probe.sigstore.json" -Force -ErrorAction SilentlyContinue
}
if (-not $ok) { Write-Host 'The new key pair did not sign and check a test file. Tell the release session.' -ForegroundColor Red; exit 1 }

Write-Host ''
Write-Host 'The signing key is ready, and it signed and checked a test file.' -ForegroundColor Green
Write-Host "  Private key (never commit):    $($paths.Key)"
Write-Host "  Its password, DPAPI-protected: $($paths.Password)"
Write-Host "  Public key (commit this):      $($paths.Public)"
Write-Host ''
Write-Host 'Now back up the private key file and the password in your password manager.' -ForegroundColor Yellow
Write-Host 'Releases (tools\release.ps1) sign each SHA256SUMS file with it from now on.'
