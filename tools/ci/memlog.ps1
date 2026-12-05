<#
.SYNOPSIS
  The pre-flight's memory log (field notes items 170 and 171, v0.4.4).

.DESCRIPTION
  Every 10 s, one CSV row of the build PC's memory: free RAM, free commit
  (what ran out when Go links failed straight after a Full), Docker's VM
  and who holds the build PC's lock. tools/preflight.mjs starts it while it
  waits for the lock and stops it at its end; it also stops by itself the
  moment the process that started it has gone, so a stopped pre-flight
  never leaves it running (item 171). The file is UTF-8 without a BOM.

  powershell -NoProfile -File tools\ci\memlog.ps1 -Out <csv> -ParentPid <pid>
#>
param(
  [Parameter(Mandatory = $true)][string]$Out,
  [Parameter(Mandatory = $true)][int]$ParentPid,
  [string]$LockDir = (Join-Path $env:LOCALAPPDATA 'StayArrwhile\locks\e2e.lock'),
  [int]$EveryS = 10
)
$ErrorActionPreference = 'Stop'
$utf8 = New-Object System.Text.UTF8Encoding $false
function Add-Line([string]$line) { [IO.File]::AppendAllText($Out, $line + "`n", $utf8) }

$os = Get-CimInstance Win32_OperatingSystem
Add-Line ('# total_commit_mb={0}' -f [int]($os.TotalVirtualMemorySize / 1KB))
Add-Line 'utc,free_ram_mb,free_commit_mb,vmmem_ws_mb,lock_owner'
while ($true) {
  if (-not (Get-Process -Id $ParentPid -ErrorAction SilentlyContinue)) { exit 0 }
  try {
    $os = Get-CimInstance Win32_OperatingSystem
    $vm = (Get-Process vmmemWSL, vmmem -ErrorAction SilentlyContinue | Measure-Object WorkingSet64 -Sum).Sum
    $owner = ''
    try { $owner = (Get-Content -LiteralPath (Join-Path $LockDir 'owner.txt') -TotalCount 1 -ErrorAction Stop) -replace '[\r\n]', '' } catch { $owner = '' }
    Add-Line ('{0},{1},{2},{3},{4}' -f (Get-Date).ToUniversalTime().ToString('HH:mm:ss'), [int]($os.FreePhysicalMemory / 1KB),
      [int]($os.FreeVirtualMemory / 1KB), [int]($vm / 1MB), $owner)
  } catch {
    # One missed sample says nothing; the next one is in ten seconds.
  }
  Start-Sleep -Seconds $EveryS
}
