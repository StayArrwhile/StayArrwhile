<#
.SYNOPSIS
  Tests the release signing (tools\security\signing.ps1) with a throwaway
  key pair in a temp folder: never the real key, which only the owner makes
  (tools\signing-setup.ps1). Needs Docker; cosign runs with no network.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File tools\security\signing.test.ps1
#>
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'signing.ps1')

$failures = 0
function Expect([bool]$ok, [string]$what) {
  if ($ok) { Write-Host "  ok    $what" -ForegroundColor Green } else { Write-Host "  FAIL  $what" -ForegroundColor Red; $script:failures++ }
}

$root = Join-Path ([IO.Path]::GetTempPath()) ('stayarr-signtest-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path (Join-Path $root '.dev'), (Join-Path $root 'deploy'), (Join-Path $root 'gen') | Out-Null
try {
  $paths = Get-SigningPaths $root
  # A throwaway password, random, never shown.
  $pw = ConvertTo-SecureString ([guid]::NewGuid().ToString('N') + [guid]::NewGuid().ToString('N')) -AsPlainText -Force

  # Nothing set up yet: signing says what to run.
  $file = Join-Path $root 'SHA256SUMS.txt'
  [IO.File]::WriteAllText($file, "0123  stayarrwhile-v0.0.0-windows-amd64.zip`n")
  $msg = ''
  try { $null = Protect-ReleaseFile -File $file -KeyPath $paths.Key -Password $pw } catch { $msg = $_.Exception.Message }
  Expect ($msg -match 'run tools\\signing-setup\.ps1 first') 'with no key, signing stops and names tools\signing-setup.ps1'
  $msg = ''
  try { $null = Read-SigningPassword $paths.Password } catch { $msg = $_.Exception.Message }
  Expect ($msg -match 'run tools\\signing-setup\.ps1 first') 'with no password file, reading it stops and names tools\signing-setup.ps1'

  # The pair, made as the setup script makes it, with the password kept DPAPI-protected.
  $r = New-CosignKeyPair -Folder (Join-Path $root 'gen') -Password $pw
  Expect ($r.Code -eq 0) 'cosign makes a key pair (no network)'
  Move-Item (Join-Path $root 'gen\cosign.key') $paths.Key
  Move-Item (Join-Path $root 'gen\cosign.pub') $paths.Public
  ConvertFrom-SecureString $pw | Set-Content -Encoding ascii -LiteralPath $paths.Password
  $back = Read-SigningPassword $paths.Password
  Expect ($null -ne $back) 'the DPAPI-protected password reads back'

  # Sign, check, then tamper.
  $bundle = Protect-ReleaseFile -File $file -KeyPath $paths.Key -Password $back
  Expect (Test-Path $bundle) 'signing writes <file>.sigstore.json'
  Expect (Test-ReleaseSignature -File $file -Bundle $bundle -PublicKey $paths.Public) 'the signature checks with the public key'
  Add-Content -LiteralPath $file -Value 'ffff  something-else.zip'
  Expect (-not (Test-ReleaseSignature -File $file -Bundle $bundle -PublicKey $paths.Public)) 'a changed file fails the check'

  # Another key's public half doesn't vouch for it.
  $r2 = New-CosignKeyPair -Folder (Join-Path $root 'gen') -Password $pw
  [IO.File]::WriteAllText($file, "0123  stayarrwhile-v0.0.0-windows-amd64.zip`n")
  Expect ($r2.Code -eq 0 -and -not (Test-ReleaseSignature -File $file -Bundle $bundle -PublicKey (Join-Path $root 'gen\cosign.pub'))) "another key's public half fails the check"

  # A wrong password can't sign.
  $wrong = ConvertTo-SecureString 'not the password at all, sorry' -AsPlainText -Force
  $msg = ''
  try { $null = Protect-ReleaseFile -File $file -KeyPath $paths.Key -Password $wrong } catch { $msg = $_.Exception.Message }
  Expect ($msg -match "couldn't sign") 'a wrong password stops the signing'
} finally {
  Remove-Item -LiteralPath $root -Recurse -Force -ErrorAction SilentlyContinue
}
if ($failures) { Write-Host "$failures failed." -ForegroundColor Red; exit 1 }
Write-Host 'Signing: all passed.' -ForegroundColor Green
