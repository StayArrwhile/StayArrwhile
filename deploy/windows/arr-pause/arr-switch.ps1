<#
.SYNOPSIS
  Pauses or resumes the old *arr apps (Radarr, Sonarr, Lidarr, Prowlarr,
  Bazarr, Seerr) on this PC, so StayArrwhile can be tested on its own.

.DESCRIPTION
  Pause: stops each app it finds and keeps it from starting again at boot,
         remembering exactly how each was set up.
  Resume: puts every app back the way it was and starts it.
  Status: shows what it finds, and whether it's running.

  Nothing is uninstalled, and no settings, databases or media are touched:
  the apps are only stopped and started. It finds each app as:
    - a Windows service:  stopped, and its startup set to Manual until Resume
    - a Docker container: stopped, and its restart policy set to "no" until Resume
    - a tray program:     shut down through its own API (key read from its
                          config.xml), or ended if that fails; restarted on Resume
  qBittorrent and Plex are left alone.

.EXAMPLE
  .\arr-switch.ps1 Status
.EXAMPLE
  .\arr-switch.ps1 Pause
.EXAMPLE
  .\arr-switch.ps1 Resume
#>
[CmdletBinding()]
param(
  [Parameter(Mandatory = $true, Position = 0)][ValidateSet('Pause', 'Resume', 'Status')][string]$Action,
  [string[]]$Apps = @('Radarr', 'Sonarr', 'Lidarr', 'Prowlarr', 'Bazarr', 'Seerr')
)

$ErrorActionPreference = 'Stop'
$stateDir = Join-Path $env:ProgramData 'StayArrwhile'
$stateFile = Join-Path $stateDir 'arr-paused.json'

# Names each app goes by, as a service, a container or a process.
$aliases = @{
  Radarr   = @('Radarr')
  Sonarr   = @('Sonarr')
  Lidarr   = @('Lidarr')
  Prowlarr = @('Prowlarr')
  Bazarr   = @('Bazarr')
  Seerr    = @('Seerr', 'Jellyseerr', 'Overseerr')
}

function Say([string]$text, [string]$color = 'Gray') { Write-Host "  $text" -ForegroundColor $color }
function Quiet([scriptblock]$command) { $ErrorActionPreference = 'Continue'; & $command 2>$null }

function Test-Admin {
  $id = [Security.Principal.WindowsIdentity]::GetCurrent()
  return (New-Object Security.Principal.WindowsPrincipal $id).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

$haveDocker = $false
if (Get-Command docker -ErrorAction SilentlyContinue) {
  $null = Quiet { docker info --format '{{.ServerVersion}}' }
  $haveDocker = ($LASTEXITCODE -eq 0)
}

function Find-App([string]$app) {
  $found = @()
  foreach ($name in $aliases[$app]) {
    foreach ($svc in @(Get-Service -ErrorAction SilentlyContinue | Where-Object { $_.Name -like "*$name*" -or $_.DisplayName -like "*$name*" })) {
      $start = (Get-CimInstance Win32_Service -Filter "Name='$($svc.Name)'").StartMode
      $found += [pscustomobject]@{ App = $app; Kind = 'service'; Id = $svc.Name; Running = ($svc.Status -eq 'Running'); Startup = $start; Path = $null }
    }
    if ($haveDocker) {
      foreach ($line in @(Quiet { docker ps -a --format '{{.Names}}|{{.State}}' })) {
        if (-not $line) { continue }
        $n, $state = $line -split '\|', 2
        if ($n -like "*$($name.ToLower())*" -and $n -notlike '*stayarr*') {
          $policy = Quiet { docker inspect -f '{{.HostConfig.RestartPolicy.Name}}' $n }
          $found += [pscustomobject]@{ App = $app; Kind = 'container'; Id = $n; Running = ($state -eq 'running'); Startup = "$policy"; Path = $null }
        }
      }
    }
    # Tray programs (not services): Radarr.exe, Sonarr.exe and so on.
    if (-not ($found | Where-Object { $_.Kind -eq 'service' })) {
      foreach ($p in @(Get-Process -Name $name -ErrorAction SilentlyContinue)) {
        $found += [pscustomobject]@{ App = $app; Kind = 'process'; Id = $p.Id; Running = $true; Startup = ''; Path = $p.Path }
      }
    }
  }
  return $found
}

# Ask a tray *arr app to shut down cleanly through its API, using the key in
# its own config.xml (C:\ProgramData\<App>\config.xml).
function Stop-ArrGracefully($item) {
  $config = Join-Path $env:ProgramData "$($item.App)\config.xml"
  if (Test-Path $config) {
    try {
      [xml]$x = Get-Content $config -Raw
      $key = $x.Config.ApiKey; $port = $x.Config.Port; $base = $x.Config.UrlBase
      $ver = if ($item.App -in 'Prowlarr', 'Lidarr', 'Readarr') { 'v1' } else { 'v3' }
      if ($key -and $port) {
        Invoke-RestMethod -Method Post -Uri "http://127.0.0.1:$port$base/api/$ver/system/shutdown" -Headers @{ 'X-Api-Key' = $key } -TimeoutSec 10 | Out-Null
        for ($i = 0; $i -lt 30; $i++) {
          if (-not (Get-Process -Id $item.Id -ErrorAction SilentlyContinue)) { return $true }
          Start-Sleep -Seconds 1
        }
      }
    } catch { }
  }
  Stop-Process -Id $item.Id -Force -ErrorAction SilentlyContinue
  return $false
}

Write-Host ''
Write-Host "Old *arr apps: $Action" -ForegroundColor White

function Assert-AdminFor($items) {
  if (@($items | Where-Object { $_.Kind -eq 'service' }).Count -gt 0 -and -not (Test-Admin)) {
    Say 'Stopping and starting Windows services needs administrator rights. Use pause-arr.cmd / resume-arr.cmd, which ask for them.' 'Red'
    exit 1
  }
}

# ------------------------------------------------------------------ status --
if ($Action -eq 'Status') {
  $any = $false
  foreach ($app in $Apps) {
    foreach ($f in Find-App $app) {
      $any = $true
      $run = if ($f.Running) { 'running' } else { 'stopped' }
      $how = switch ($f.Kind) { 'service' { "service '$($f.Id)', startup $($f.Startup)" } 'container' { "container '$($f.Id)', restart $($f.Startup)" } default { "program $($f.Path)" } }
      Say ("{0,-9} {1,-10} {2}" -f $app, $run, $how)
    }
  }
  if (-not $any) { Say 'None found on this PC.' }
  if (Test-Path $stateFile) { Say ''; Say "Paused by this script on $((Get-Item $stateFile).LastWriteTime). Run Resume to bring them back." 'Yellow' }
  exit 0
}

# ------------------------------------------------------------------- pause --
if ($Action -eq 'Pause') {
  if (Test-Path $stateFile) {
    Say "Already paused (see $stateFile). Run Resume first, or delete that file if it's stale." 'Yellow'
    exit 1
  }
  $byApp = [ordered]@{}
  foreach ($app in $Apps) { $byApp[$app] = @(Find-App $app) }
  Assert-AdminFor ($byApp.Values | ForEach-Object { $_ })
  $paused = @()
  foreach ($app in $Apps) {
    $items = $byApp[$app]
    if (-not $items) { Say ("{0,-9} not found, skipped" -f $app) 'DarkGray'; continue }
    foreach ($f in $items) {
      switch ($f.Kind) {
        'service' {
          if ($f.Running) { Stop-Service -Name $f.Id -Force }
          Set-Service -Name $f.Id -StartupType Manual
          Say ("{0,-9} service '{1}' stopped, startup Manual (was {2})" -f $app, $f.Id, $f.Startup) 'Green'
        }
        'container' {
          if ($f.Running) { docker stop $f.Id | Out-Null }
          docker update --restart=no $f.Id | Out-Null
          Say ("{0,-9} container '{1}' stopped, restart off (was {2})" -f $app, $f.Id, $f.Startup) 'Green'
        }
        'process' {
          $clean = Stop-ArrGracefully $f
          $how = if ($clean) { 'shut down through its API' } else { 'ended' }
          Say ("{0,-9} program {1}" -f $app, $how) 'Green'
          Say '          If it also starts at sign-in (Startup folder), it will come back after a reboot: run Pause again then.' 'DarkGray'
        }
      }
      $paused += $f
    }
  }
  if ($paused) {
    New-Item -ItemType Directory -Force -Path $stateDir | Out-Null
    $paused | ConvertTo-Json -Depth 3 | Set-Content -Encoding UTF8 $stateFile
    Say ''
    Say 'Paused. Their settings and databases are untouched. Run Resume to put everything back.' 'Cyan'
  } else {
    Say 'Nothing to pause.'
  }
  exit 0
}

# ------------------------------------------------------------------ resume --
if (-not (Test-Path $stateFile)) {
  Say "Nothing was paused by this script ($stateFile is missing)." 'Yellow'
  exit 1
}
$items = @(Get-Content $stateFile -Raw | ConvertFrom-Json)
Assert-AdminFor $items
$failed = 0
foreach ($f in $items) {
  try {
    switch ($f.Kind) {
      'service' {
        $mode = switch ($f.Startup) { 'Auto' { 'Automatic' } 'Disabled' { 'Disabled' } default { 'Manual' } }
        Set-Service -Name $f.Id -StartupType $mode
        if ($f.Running) { Start-Service -Name $f.Id }
        Say ("{0,-9} service '{1}' startup {2}{3}" -f $f.App, $f.Id, $mode, $(if ($f.Running) { ', started' } else { '' })) 'Green'
      }
      'container' {
        $policy = if ($f.Startup) { $f.Startup } else { 'no' }
        docker update --restart=$policy $f.Id | Out-Null
        if ($f.Running) { docker start $f.Id | Out-Null }
        Say ("{0,-9} container '{1}' restart {2}{3}" -f $f.App, $f.Id, $policy, $(if ($f.Running) { ', started' } else { '' })) 'Green'
      }
      'process' {
        if ($f.Path -and (Test-Path $f.Path)) {
          Start-Process -FilePath $f.Path
          Say ("{0,-9} program started: {1}" -f $f.App, $f.Path) 'Green'
        } else {
          Say ("{0,-9} couldn't find {1}; start it yourself" -f $f.App, $f.Path) 'Red'; $failed++
        }
      }
    }
  } catch {
    Say ("{0,-9} failed: {1}" -f $f.App, $_.Exception.Message) 'Red'; $failed++
  }
}
if ($failed -eq 0) {
  Remove-Item -Force $stateFile
  Say ''
  Say 'Resumed: everything is back as it was.' 'Cyan'
} else {
  Say ''
  Say "$failed could not be resumed; $stateFile is kept so you can run Resume again." 'Yellow'
  exit 1
}
