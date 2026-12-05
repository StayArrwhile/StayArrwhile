<#
.SYNOPSIS
  Tests what install.ps1 carries from an old docker-compose.yml into .env
  (compose-settings.ps1), on made-up compose files in a temp folder.
  Item 123: a memory limit set by hand was lost on every upgrade, as the
  installer rewrites the file. Nothing real is read.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File deploy\windows\compose-settings.test.ps1
#>
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'compose-settings.ps1')

$failures = 0
function Expect([bool]$ok, [string]$what) {
  if ($ok) { Write-Host "  ok    $what" -ForegroundColor Green } else { Write-Host "  FAIL  $what" -ForegroundColor Red; $script:failures++ }
}
function Write-Text([string]$file, [string]$text) {
  [IO.File]::WriteAllText($file, $text, (New-Object Text.UTF8Encoding $false))
}

$root = Join-Path ([IO.Path]::GetTempPath()) ('stayarr-composetest-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $root | Out-Null
try {
  $old = Join-Path $root 'old.yml'
  $new = Join-Path $PSScriptRoot 'docker-compose.yml'
  $base = @(
    'services:', '  stayarrwhile:', '    image: ${STAYARR_IMAGE:?run install.ps1 first}', '    restart: unless-stopped',
    '    volumes:', '      - config:/config'
  )

  # The installers' own limit: nothing to carry.
  Write-Text $old (($base + '    mem_limit: 512m') -join "`n")
  Expect ((Find-MemLimit $old) -eq '') 'the installer''s 512m is not carried as a hand edit'
  Write-Text $old (($base + '    mem_limit: ${STAYARR_MEM_LIMIT:-512m}') -join "`n")
  Expect ((Find-MemLimit $old) -eq '') 'the .env-driven limit is not carried as a hand edit'

  # One set by hand is carried, and isn't shown as a line that would be lost.
  foreach ($line in '    mem_limit: 1g', '    mem_limit: "1536M"', "    mem_limit: '2g'  # subtitle syncs") {
    Write-Text $old (($base + $line + '      - C:/Users/someone/COMPLETE:/downloads') -join "`n")
    $want = ($line -replace '^\s*mem_limit:\s*', '' -replace '\s*#.*$', '').Trim('"', "'", ' ')
    Expect ((Find-MemLimit $old) -eq $want) "a hand-set limit is carried: $($line.Trim()) -> $want"
    $edits = @(Find-HandEdits $old $new)
    Expect (@($edits | Where-Object { $_ -match 'mem_limit|/downloads' }).Count -eq 0) "neither it nor /downloads is listed as a lost line ($($line.Trim()))"
  }
  Expect ((Find-DownloadsMount $old) -eq 'C:/Users/someone/COMPLETE') 'the /downloads mount is still found'

  # Another hand edit is still shown.
  Write-Text $old (($base + '    mem_limit: 1g' + '    cpus: 2') -join "`n")
  Expect (@(Find-HandEdits $old $new) -contains '    cpus: 2') 'another hand edit is still listed'

  # No old file: nothing to carry.
  Expect ((Find-MemLimit (Join-Path $root 'none.yml')) -eq '') 'no old compose file: nothing carried'

  # What -Reconfigure and an upgrade accept (item 181b): Docker's own forms,
  # any case, with a unit and at least Docker's 6 MB. A hand-set "1GB" was
  # refused and stopped the upgrade; a bare number, which Docker reads as
  # bytes, was taken.
  foreach ($ok in '512m', '1g', '1536M', '1GB', '1gb', '1.5g', '1GiB', '512MB', '6m', '2t') { Expect (Test-MemLimit $ok) "accepts $ok" }
  foreach ($bad in '', '0', '2048', 'abc', '-1g', '5m', '1024k', 'lots', '1.5') { Expect (-not (Test-MemLimit $bad)) "refuses '$bad'" }
  # Written to .env the short way Docker and the screens read.
  foreach ($pair in @(@('1GB', '1g'), @('1gb', '1g'), @('1GiB', '1g'), @('1.5G', '1.5g'), @('512MB', '512m'), @('1536M', '1536m'), @('512m', '512m'))) {
    Expect ((Format-MemLimit $pair[0]) -eq $pair[1]) "$($pair[0]) is written as $($pair[1])"
  }

  # The bundle's compose file takes the limit from .env, 512m by default.
  Expect (@(Get-Content $new | Where-Object { $_.Trim() -eq 'mem_limit: ${STAYARR_MEM_LIMIT:-512m}' }).Count -eq 1) 'docker-compose.yml reads STAYARR_MEM_LIMIT'
} finally {
  Remove-Item -Recurse -Force $root
}

if ($failures -gt 0) { Write-Host "$failures failed" -ForegroundColor Red; exit 1 }
Write-Host 'All passed' -ForegroundColor Green
