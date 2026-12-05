<#
.SYNOPSIS
  The README's showcase pictures, with real posters (field notes item 65).
  Run it through tools\media.ps1 -Showcase; see tools\showcase\README.md.

.DESCRIPTION
  1. Builds the web app and the binary into C:\stayarr-demo (a new folder;
     it must not exist with files in it).
  2. Maps a free drive letter to that folder and runs everything from its
     root, so every path on screen reads /media/films/... and says nothing
     about this machine.
  3. Starts the fakes (qBittorrent, Plex, OpenSubtitles, ffprobe: nothing
     real), the showcase proxy (TMDB, MusicBrainz and the Cover Art Archive,
     cached; the "Example indexer") and a fresh StayArrwhile on 6464.
  4. Seeds it (tools\showcase\seed.cjs) and takes the pictures
     (tools\showcase\shots.cjs).
  5. Stops everything, unmaps the drive and removes C:\stayarr-demo.
#>
param(
  [Parameter(Mandatory)] [string]$Root,
  [string]$Out = '',
  [string]$TmdbKeyFile = '',
  [string[]]$Only = @(),
  [switch]$Offline,
  # Leave the instance running after the pictures, to look around (Ctrl C ends it).
  [switch]$Keep,
  # The throwaway folder (default C:\stayarr-demo). Another one is useful when a
  # stopped run left the default behind: remove that by hand.
  [string]$Demo = '',
  # Also make the organisation profile's clips, slides and security card
  # (tools\showcase\profile). -Only none -Profile makes only those.
  [switch]$Profile,
  [string]$ProfileWork = ''
)
$ErrorActionPreference = 'Stop'
if (-not $Out) { $Out = Join-Path $Root 'docs\brand\readme\showcase' }
if (-not $ProfileWork) { $ProfileWork = Join-Path $Root '.dev\profile' }
$ProfileWork = [IO.Path]::GetFullPath($ProfileWork)
$Out = [IO.Path]::GetFullPath($Out)
New-Item -ItemType Directory -Force $Out | Out-Null

# The owner's TMDB key: only its path is passed on, to the proxy.
if (-not $TmdbKeyFile) {
  $TmdbKeyFile = Join-Path $Root '.dev\tmdb.key'
  if (-not (Test-Path $TmdbKeyFile)) {
    # In a worktree, .dev\ lives in the main checkout.
    $common = (git -C $Root rev-parse --path-format=absolute --git-common-dir).Trim()
    $TmdbKeyFile = Join-Path (Split-Path $common -Parent) '.dev\tmdb.key'
  }
}
if (-not $Offline -and -not (Test-Path $TmdbKeyFile)) {
  throw "No TMDB key at $TmdbKeyFile. Put your key in .dev\tmdb.key (git-ignored), or pass -TmdbKeyFile, or -Offline to use the cache only."
}
$cache = Join-Path $Root '.dev\showcase-cache'

# Ports: the fakes' 7701-7728, the proxy's 7801-7805 and the app's 6464 must be free
# (an e2e run uses the fakes' ports; wait for it to finish).
$busy = Get-NetTCPConnection -State Listen -ErrorAction SilentlyContinue |
  Where-Object { $_.LocalPort -in (@(6464) + (7701..7728) + (7801..7805)) } |
  Select-Object -ExpandProperty LocalPort -Unique
if ($busy) { throw "Ports in use: $($busy -join ', '). Another run of the fakes or the app is going; let it finish, then run again." }

$demo = if ($Demo) { [IO.Path]::GetFullPath($Demo) } else { Join-Path $env:SystemDrive 'stayarr-demo' }
if (Test-Path $demo) {
  if (Get-ChildItem $demo -Recurse -File -Force) { throw "$demo already exists and isn't empty. It isn't this script's: move it away, then run again." }
} else {
  New-Item -ItemType Directory $demo | Out-Null
}
$used = @((Get-PSDrive -PSProvider FileSystem).Name)
$letter = 'S', 'R', 'Q', 'P', 'O', 'N', 'M', 'L', 'K' | Where-Object { $_ -notin $used } | Select-Object -First 1
if (-not $letter) { throw 'No free drive letter (S: to K:) to map the demo folder to.' }
$drive = "${letter}:"

$procs = @()
$envNames = @()
function Set-ShowcaseEnv([hashtable]$vars) {
  foreach ($k in $vars.Keys) { Set-Item "Env:$k" $vars[$k]; $script:envNames += $k }
}
$code = 1
try {
  subst $drive $demo
  if ($LASTEXITCODE) { throw "subst $drive failed" }
  foreach ($d in 'media\films', 'media\series', 'media\music', 'media\downloads', 'config', 'logs', 'bin') {
    New-Item -ItemType Directory -Force (Join-Path "$drive\" $d) | Out-Null
  }
  Push-Location (Join-Path $Root 'web')
  try {
    if (-not (Test-Path node_modules)) { npm ci --no-fund --no-audit; if ($LASTEXITCODE) { throw 'npm ci failed' } }
    npm run build
    if ($LASTEXITCODE) { throw 'The web build failed.' }
  } finally { Pop-Location }
  Push-Location $Root
  try {
    go build -tags webembed -o (Join-Path $demo 'bin\stayarrwhile.exe') ./cmd/stayarrwhile
    if ($LASTEXITCODE) { throw 'go build failed' }
  } finally { Pop-Location }
  $exe = Join-Path $demo 'bin\stayarrwhile.exe'
  $logs = Join-Path $demo 'logs'

  # The fakes, from the mapped drive's root: /media/downloads is the demo's.
  # No fixture *arr apps: the showcase library is seeded through the API.
  $fakeArgs = 'fakes --step 0.004 --downloads /media/downloads --tools /tools --arr-skip radarr,sonarr,lidarr,prowlarr,bazarr,seerr'
  $procs += Start-Process -FilePath $exe -ArgumentList $fakeArgs -WorkingDirectory "$drive\" -PassThru -WindowStyle Hidden `
    -RedirectStandardOutput (Join-Path $logs 'fakes.json') -RedirectStandardError (Join-Path $logs 'fakes.log')
  $proxyArgs = @((Join-Path $Root 'tools\showcase\proxy.cjs'), '--cache', $cache, '--titles', (Join-Path $Root 'tools\showcase\titles.json'))
  if ($Offline) { $proxyArgs += '--offline' } else { $proxyArgs += @('--key-file', $TmdbKeyFile) }
  $procs += Start-Process -FilePath node -ArgumentList ($proxyArgs | ForEach-Object { '"' + $_ + '"' }) -WorkingDirectory $Root -PassThru -WindowStyle Hidden `
    -RedirectStandardOutput (Join-Path $logs 'proxy.log') -RedirectStandardError (Join-Path $logs 'proxy.err')

  $exeExt = '.exe'
  Set-ShowcaseEnv @{
    STAYARR_CONFIG = '/config'; STAYARR_MEDIA = '/media'; STAYARR_PORT = '6464'; STAYARR_BIND = '127.0.0.1'; STAYARR_LOG_LEVEL = 'warn'
    STAYARR_TMDB_URL = 'http://127.0.0.1:7801/3'; STAYARR_TMDB_IMAGE_URL = 'http://127.0.0.1:7802'
    STAYARR_MUSICBRAINZ_URL = 'http://127.0.0.1:7803'; STAYARR_COVERART_URL = 'http://127.0.0.1:7804'
    STAYARR_PLEX_TV_URL = 'http://127.0.0.1:7721'; STAYARR_PLEX_DISCOVER_URL = 'http://127.0.0.1:7721'
    STAYARR_PLEX_AUTH_URL = 'http://127.0.0.1:7721/auth'; STAYARR_PLEX_WEB_URL = 'http://127.0.0.1:7721/web'
    STAYARR_OPENSUBTITLES_URL = 'http://127.0.0.1:7723/api/v1'
    STAYARR_FAKE_TOOLS = '1'; STAYARR_FFPROBE = "/tools/ffprobe$exeExt"; STAYARR_FFMPEG = "/tools/ffmpeg$exeExt"; STAYARR_ALASS = "/tools/alass$exeExt"
    TZ = 'Europe/London'
  }
  # The fakes install the fake tools; wait for them and for the proxy.
  $deadline = (Get-Date).AddMinutes(2)
  while (-not ((Test-Path "$drive\tools\ffprobe$exeExt") -and (Get-NetTCPConnection -State Listen -LocalPort 7805 -ErrorAction SilentlyContinue))) {
    if ((Get-Date) -gt $deadline) { throw "The fakes or the proxy didn't start; see $logs." }
    Start-Sleep -Milliseconds 500
  }
  $procs += Start-Process -FilePath $exe -WorkingDirectory "$drive\" -PassThru -WindowStyle Hidden `
    -RedirectStandardOutput (Join-Path $logs 'server.log') -RedirectStandardError (Join-Path $logs 'server.err')
  $base = 'http://127.0.0.1:6464'
  $deadline = (Get-Date).AddMinutes(2)
  while ($true) {
    try { if ((Invoke-WebRequest "$base/api/v1/health" -UseBasicParsing -TimeoutSec 2).StatusCode -eq 200) { break } } catch {}
    if ((Get-Date) -gt $deadline) { throw "StayArrwhile didn't start; see $logs\server.err." }
    Start-Sleep -Milliseconds 500
  }
  Push-Location $Root
  try {
    node tools/showcase/seed.cjs --base $base
    $seeded = $LASTEXITCODE -eq 0
    if ($seeded -and -not ($Only -contains 'none')) {
      $shotArgs = @('tools/showcase/shots.cjs', '--base', $base, '--out', $Out)
      if ($Only) { $shotArgs += @('--only', ($Only -join ',')) }
      node @shotArgs
      $code = $LASTEXITCODE
    } elseif ($seeded) { $code = 0 }
    if ($seeded -and $code -eq 0 -and $Profile) {
      # The organisation profile's clips, slides and security card (item 87),
      # into -ProfileWork (default the git-ignored .dev\profile): raw\, slides\, out\.
      $env:SHOWCASE_BASE = $base; $envNames += 'SHOWCASE_BASE'
      $work = @('--work', $ProfileWork)
      # stage: the autopilot story the "autopilot" clip records (about 6 minutes).
      foreach ($step in 'stage', 'record', 'slides', 'encode') {
        node "tools/showcase/profile/$step.cjs" @work
        if ($LASTEXITCODE -ne 0) { $code = $LASTEXITCODE; break }
      }
      if ($code -eq 0) {
        # release.ps1 writes the security reports in the main checkout's dist\.
        $common = (git -C $Root rev-parse --path-format=absolute --git-common-dir).Trim()
        $report = Get-ChildItem (Join-Path (Split-Path $common -Parent) 'dist') -Filter 'stayarrwhile-v*-security.md' -ErrorAction SilentlyContinue |
          Sort-Object LastWriteTime -Descending | Select-Object -First 1
        if ($report) {
          node tools/showcase/profile/security.cjs --report $report.FullName @work
          $code = $LASTEXITCODE
        } else { Write-Warning 'No security report in dist\: the security card was skipped (release.ps1 writes one).' }
      }
      if ($code -eq 0) { Write-Host "Profile files written to $(Join-Path $ProfileWork 'out')" }
    }
    if ($Keep) {
      # To look around (or debug the seed): sign in as owner / showcase-owner-password.
      Write-Host "Running on $base. Create $demo\stop to end it."
      while (-not (Test-Path (Join-Path $demo 'stop'))) { Start-Sleep -Seconds 2 }
    }
    if (-not $seeded) { throw 'Seeding failed; see the lines above.' }
  } finally { Pop-Location }
} finally {
  foreach ($k in $envNames) { Remove-Item "Env:$k" -ErrorAction SilentlyContinue }
  foreach ($p in $procs) { if ($p -and -not $p.HasExited) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue } }
  Start-Sleep -Seconds 1
  subst $drive /d 2>$null
  # The \\?\ prefix: paths over 260 characters (see tools\media.ps1).
  foreach ($try in 1..5) {
    Remove-Item -LiteralPath "\\?\$demo" -Recurse -Force -ErrorAction SilentlyContinue
    if (-not (Test-Path $demo)) { break }
    Start-Sleep -Seconds 2
  }
  if (Test-Path $demo) { Write-Warning "$demo is still there: remove it before the next run." }
}
if ($code -ne 0) { throw "Taking the pictures failed (exit $code)." }
$total = 0
foreach ($f in Get-ChildItem $Out -File) {
  $total += $f.Length
  $flag = if ($f.Length -gt 3MB) { '  (over 3 MB: shorten the clip or lower its quality in shots.cjs)' } else { '' }
  Write-Host ('{0,-24} {1,6} KB{2}' -f $f.Name, [math]::Round($f.Length / 1KB), $flag)
}
Write-Host ('{0,-24} {1,6} KB' -f 'total', [math]::Round($total / 1KB))
Write-Host "Showcase pictures written to $Out"
