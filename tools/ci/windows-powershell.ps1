<#
  Windows PowerShell 5.1's own check, run by CI's "Full, Windows PowerShell"
  job on a Windows runner (shell: powershell). install.cmd runs install.ps1
  under Windows PowerShell 5.1 on people's PCs, and the release command runs
  there on the release PC; everywhere else these scripts run under pwsh on
  Linux, which forgives what 5.1 doesn't ("$tag:" in a string, a missing
  byte-order mark, stderr turned into errors).

    1. Every PowerShell script in the repo parses under 5.1.
    2. The tests that need no Linux containers run under 5.1: the
       installer's (where it gets the image, what it keeps from an edited
       compose file), the release command's, and the privacy check's.
       tools/security/signing.test.ps1 runs cosign in a Linux container,
       which a Windows runner can't, so it isn't run here.

    powershell -NoProfile -ExecutionPolicy Bypass -File tools\ci\windows-powershell.ps1
#>
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '../..')).Path
if ($PSVersionTable.PSEdition -ne 'Desktop') { Write-Host 'Run this under Windows PowerShell 5.1 (powershell.exe), not pwsh.'; exit 2 }
Write-Host "Windows PowerShell $($PSVersionTable.PSVersion)"

$failed = New-Object System.Collections.Generic.List[string]

# 1. Every script parses.
$ErrorActionPreference = 'Continue'
$files = @(& git -C $root ls-files '*.ps1' 2>$null)
$ErrorActionPreference = 'Stop'
if (-not $files.Count) { Write-Host 'git listed no PowerShell scripts.'; exit 1 }
foreach ($f in $files) {
  $tokens = $null
  $errors = $null
  $null = [Management.Automation.Language.Parser]::ParseFile((Join-Path $root $f), [ref]$tokens, [ref]$errors)
  foreach ($e in @($errors)) {
    $failed.Add("$f`:$($e.Extent.StartLineNumber): $($e.Message)")
  }
}
Write-Host "Parsed $($files.Count) scripts: $(@($failed).Count) errors."

# 2. The tests, each in a Windows PowerShell of its own.
$tests = @(
  'deploy/windows/image-source.test.ps1',
  'deploy/windows/compose-settings.test.ps1',
  'tools/release/release.test.ps1',
  'tools/security/bundle-pii.test.ps1'
)
foreach ($t in $tests) {
  Write-Host ''
  Write-Host "==> $t"
  $ErrorActionPreference = 'Continue'
  & powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File (Join-Path $root $t) 2>&1 | ForEach-Object { Write-Host "$_" }
  $code = $LASTEXITCODE
  $ErrorActionPreference = 'Stop'
  if ($code -ne 0) { $failed.Add("$t exited $code") }
}

Write-Host ''
if ($failed.Count) {
  foreach ($f in $failed) { Write-Host "  FAIL $f" }
  Write-Host "Windows PowerShell: $($failed.Count) problems."
  exit 1
}
Write-Host 'Windows PowerShell: every script parses, and every test passed.'
exit 0
