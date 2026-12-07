<#
.SYNOPSIS
  Takes the README's screenshots ("A look around") on the demo fixtures.

.DESCRIPTION
  Builds the web app, then runs the Playwright suite against the fakes: it
  sets up a fresh install in a temp folder, imports the fixture *arr stack
  (docs/design/fixtures.md and testdata/fixtures: invented titles, people and
  servers only) and, at the end, saves the screens at fixed sizes as WebP
  into docs/brand/readme/screens/:

    overview.webp  Home, with the harbour board (1440 x 900)
    discover.webp  Discover (1440 x 900)
    forecast.webp  Coming up (1440 x 900)
    film.webp      a Film page (1440 x 900)
    phone.webp     three phone screens side by side (390 x 844 each)

  Nothing real is contacted: every outside service is a fake on 127.0.0.1,
  and the library is the fixture's, never the owner's. Run it again for
  each release (docs/releasing.md), then commit the changed images.

  -Showcase takes the README's front pictures instead (field notes item 65):
  real posters, on a throwaway instance seeded with the well-known titles in
  tools\showcase\titles.json, into docs/brand/readme/showcase/ (stills at
  1440 px and 390 px). The animated clips are made only when named with
  -Only, into the git-ignored .dev\showcase-clips. See tools\showcase\README.md.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File tools\media.ps1
.EXAMPLE
  powershell -ExecutionPolicy Bypass -File tools\media.ps1 -Out C:\scratch\readme -Shots C:\scratch\before
.EXAMPLE
  powershell -ExecutionPolicy Bypass -File tools\media.ps1 -Showcase
#>
[CmdletBinding()]
param(
  # Where the images go (default: docs/brand/readme/screens, or
  # docs/brand/readme/showcase with -Showcase).
  [string]$Out = '',
  # Also take a release's before-and-after pictures into this folder
  # (v0.4.0: web/e2e/v040-shots.spec.ts; the older specs read
  # E2E_SHOTS_V030, E2E_SHOTS_V032 and E2E_SHOTS_V033).
  [string]$Shots = '',
  # The showcase pictures (real posters) instead of the fixture screens.
  [switch]$Showcase,
  # With -Showcase: the TMDB key file (default .dev\tmdb.key here, or in the
  # main checkout when this is a worktree). Read by the proxy only.
  [string]$TmdbKeyFile = '',
  # With -Showcase: take only these pictures (names from tools\showcase\shots.cjs).
  [string[]]$Only = @(),
  # With -Showcase: use only what the cache already holds (no TMDB or MusicBrainz).
  [switch]$Offline,
  # With -Showcase: also the organisation profile's clips, slides and security
  # card, into .dev\profile\out (field notes item 87). -Only none -Profile makes just those.
  [switch]$Profile
)
$ErrorActionPreference = 'Stop'
# Windows PowerShell 5.1 has no $PSScriptRoot in parameter defaults.
$root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
if ($Showcase) {
  & (Join-Path $PSScriptRoot 'showcase\showcase.ps1') -Root $root -Out $Out -TmdbKeyFile $TmdbKeyFile -Only $Only -Offline:$Offline -Profile:$Profile
  exit $LASTEXITCODE
}
if (-not $Out) { $Out = Join-Path $root 'docs\brand\readme\screens' }
$Out = [IO.Path]::GetFullPath($Out)
New-Item -ItemType Directory -Force $Out | Out-Null

# The install lives in a new folder at the drive's root, so every path on
# screen reads /stayarr-demo/media/... and says nothing about this machine or
# its user (a temp folder would show C:/Users/<name>/AppData/...).
$demo = Join-Path $env:SystemDrive 'stayarr-demo'
# An empty folder of that name is a previous run's (a fake still closing
# can leave media\ behind, empty): it is used again. Anything with files in
# it isn't this script's.
if (Test-Path $demo) {
  if (Get-ChildItem $demo -Recurse -File -Force) { throw "$demo already exists and isn't empty. It isn't this script's: move it away, then run again." }
} else {
  New-Item -ItemType Directory $demo | Out-Null
}

Push-Location (Join-Path $root 'web')
try {
  if (-not (Test-Path node_modules)) { npm ci --no-fund --no-audit; if ($LASTEXITCODE) { throw 'npm ci failed' } }
  npm run build
  if ($LASTEXITCODE) { throw 'The web build failed.' }
  $env:E2E_MEDIA = $Out
  $env:E2E_ROOT = '/stayarr-demo'
  if ($Shots) { $env:E2E_SHOTS = [IO.Path]::GetFullPath($Shots) }
  # The whole suite builds the fixture library the screens show; the
  # screenshots are its last step (e2e/v024-phone.spec.ts).
  npx playwright test
  $code = $LASTEXITCODE
} finally {
  Remove-Item Env:E2E_MEDIA, Env:E2E_ROOT, Env:E2E_SHOTS -ErrorAction SilentlyContinue
  Pop-Location
  # Playwright has stopped the server and the fakes by now, but a fake
  # client that is still closing can write one last file (v0.3.3 saw a
  # download land after the folder had gone): remove it again until it stays gone.
  # The \\?\ prefix: a fake discography's path is longer than 260 characters,
  # which Windows PowerShell 5.1 can't remove otherwise (v0.3.3 found one left).
  foreach ($try in 1..5) {
    Remove-Item -LiteralPath "\\?\$demo" -Recurse -Force -ErrorAction SilentlyContinue
    Start-Sleep -Seconds 2
    if (-not (Test-Path $demo)) { break }
  }
}
$files = Get-ChildItem $Out -Filter *.webp
if ($code -ne 0) { throw "The Playwright suite failed (exit $code); the screenshots may be missing or old." }
foreach ($f in $files) {
  $kb = [math]::Round($f.Length / 1KB)
  $flag = if ($f.Length -gt 400KB) { '  (over 400 KB: lower the quality in v024-phone.spec.ts)' } else { '' }
  Write-Host ('{0,-14} {1,5} KB{2}' -f $f.Name, $kb, $flag)
}
Write-Host "Screens written to $Out"
