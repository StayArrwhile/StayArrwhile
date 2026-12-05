<#
.SYNOPSIS
  Installs or upgrades StayArrwhile on this Windows PC, using Docker Desktop.

.DESCRIPTION
  Run it from the unzipped bundle folder (install.cmd does this for you).

  First run:   asks for the media share and its sign-in, and the folder your
               download client saves to (optional), checks the share can be
               read, creates the Docker volumes, and starts StayArrwhile.
  The image:   the file beside this script (the offline zip), else downloaded
               from Docker Hub or ghcr.io by the release's exact digest
               (image-source.ps1).
  Later runs:  gets the bundle's newer image and restarts StayArrwhile on it,
               keeping your settings. StayArrwhile backs itself up before an
               upgrade changes the database. A /downloads folder added to
               docker-compose.yml by hand is moved into .env, so upgrades
               keep it, and so is a memory limit (mem_limit) set there.

  Nothing on the share is written, moved or deleted by this script. The share
  check only lists the top folder, read-only.

.EXAMPLE
  .\install.ps1
.EXAMPLE
  .\install.ps1 -Reconfigure      # change the share, sign-in, port, time zone or memory limit
#>
[CmdletBinding()]
param(
  # Where the settings (.env), compose file and backups folder go.
  [string]$InstallDir = 'C:\StayArrwhile',
  # The folder that holds Movies, TV and Music, as an SMB path.
  [string]$MediaShare = '//nas/share/Media',
  [string]$SmbVersion = '3.0',
  # The folder on this PC where the download client (qBittorrent) saves
  # finished downloads, mounted at /downloads. Empty = none.
  [string]$DownloadsFolder = '',
  [int]$Port = 6262,
  [string]$TimeZone = 'Europe/London',
  # The container's memory limit, as Docker takes it (512m, 1g). Empty: keep
  # the current one (512m on a first install).
  [string]$MemLimit = '',
  # Ask the questions again even if this PC already has StayArrwhile.
  [switch]$Reconfigure,
  # Don't open the browser at the end.
  [switch]$NoBrowser,
  # Ask nothing: use the parameters above, and -SmbUser / -SmbPassword for
  # the share (no user name = guest).
  [switch]$Unattended,
  [string]$SmbUser = '',
  [Security.SecureString]$SmbPassword,
  # For testing the script only: use an empty volume instead of the share.
  [switch]$LocalMediaForTest,
  # For testing the script only: run a second copy under other names.
  [string]$Name = 'stayarrwhile'
)

$ErrorActionPreference = 'Stop'
$bundleDir = $PSScriptRoot

function Say([string]$text) { Write-Host "  $text" }
function Step([string]$text) { Write-Host ''; Write-Host "==> $text" -ForegroundColor Cyan }
function Fail([string]$text, [string]$fix) {
  Write-Host ''
  Write-Host "  $text" -ForegroundColor Red
  if ($fix) { Write-Host "  $fix" -ForegroundColor Yellow }
  exit 1
}
function Docker-Ok { return ($LASTEXITCODE -eq 0) }

# The compose file's hand edits that move into .env (/downloads, the memory
# limit), and the lines the installers wrote.
. (Join-Path $bundleDir 'compose-settings.ps1')

# The other names of the media share: mapped drive letters whose network
# path holds it (M: = \\nas\share gives M:/Media for //nas/share/Media).
# StayArrwhile uses them to turn the
# old apps' and qBittorrent's paths into /media/... by itself.
function Get-ShareNames([string]$share) {
  $names = @($share)
  $unc = ($share -replace '/', '\').TrimEnd('\')
  try {
    $drives = Get-PSDrive -PSProvider FileSystem -ErrorAction Stop | Where-Object { $_.DisplayRoot -like '\\*' }
    foreach ($d in $drives) {
      $root = $d.DisplayRoot.TrimEnd('\')
      if ($unc.Equals($root, [StringComparison]::OrdinalIgnoreCase) -or $unc.StartsWith($root + '\', [StringComparison]::OrdinalIgnoreCase)) {
        $names += ($d.Name + ':' + $unc.Substring($root.Length)) -replace '\\', '/'
      }
    }
  } catch { }
  return ($names | Where-Object { $_ } | Select-Object -Unique) -join '|'
}

# What a network address is, in words: the LAN first, then VPN and
# Tailscale adapters, which answer too (field notes item 2).
function Describe-Address([string]$ip, [string]$alias, [bool]$gateway) {
  $o = [int[]]($ip.Split('.'))
  if ($alias -match 'Tailscale' -or ($o[0] -eq 100 -and $o[1] -ge 64 -and $o[1] -le 127)) {
    return @(3, "Tailscale ($alias): from your Tailscale devices")
  }
  if ($alias -match 'VPN|WireGuard|NordLynx|Mullvad|OpenVPN|TAP-|ZeroTier|Proton') {
    return @(2, "VPN adapter ($alias): not your home network")
  }
  if ($gateway) { return @(0, "your home network ($alias)") }
  return @(1, $alias)
}
# Windows PowerShell 5.1 turns a native command's redirected stderr into
# errors, which $ErrorActionPreference = 'Stop' would make fatal. Run such
# commands through Quiet: stderr is dropped and $LASTEXITCODE still tells.
function Quiet([scriptblock]$command) {
  $ErrorActionPreference = 'Continue'
  & $command 2>$null
}

# ---------------------------------------------------------------- bundle ----
$bundleFile = Join-Path $bundleDir 'bundle.json'
if (-not (Test-Path $bundleFile)) {
  Fail 'bundle.json is missing next to install.ps1.' 'Run install.cmd from the unzipped bundle folder, not from the repository.'
}
$bundle = Get-Content $bundleFile -Raw | ConvertFrom-Json
# Where the image comes from: the file beside this script, else Docker Hub
# or ghcr.io by the release's exact digest (image-source.ps1).
. (Join-Path $bundleDir 'image-source.ps1')
Write-Host ''
Write-Host "StayArrwhile $($bundle.version) ($($bundle.arch)) installer" -ForegroundColor White

# ---------------------------------------------------------------- docker ----
Step 'Checking Docker Desktop'
if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
  Fail 'The docker command was not found.' 'Install Docker Desktop, start it, and run this again.'
}
$osType = Quiet { docker info --format '{{.OSType}}' }
if (-not (Docker-Ok) -or -not $osType) {
  Fail 'Docker Desktop is not running.' 'Start Docker Desktop, wait until it says "Engine running", then run this again.'
}
if ($osType -ne 'linux') {
  Fail "Docker is in $osType containers mode." 'Right-click the Docker icon in the tray and choose "Switch to Linux containers".'
}
$dockerArch = docker info --format '{{.Architecture}}'
$wantArch = @{ amd64 = 'x86_64'; arm64 = 'aarch64' }[$bundle.arch]
if ($dockerArch -ne $wantArch) {
  Fail "This bundle is for $($bundle.arch), but Docker here runs $dockerArch." 'Build the bundle for this PC: build-bundle.ps1 -Arch arm64 (or amd64).'
}
Say "Docker is running ($dockerArch, Linux containers)."

$container   = $Name
$configVol   = "$Name-config"
$mediaVol    = "$Name-media"
$envFile     = Join-Path $InstallDir '.env'
$composeFile = Join-Path $InstallDir 'docker-compose.yml'
$backupsDir  = Join-Path $InstallDir 'backups'

# ----------------------------------------------------------------- image ----
Step "Getting the image $($bundle.image)"
$got = Get-BundleImage -Bundle $bundle -BundleDir $bundleDir -Say { param($t) Say $t }
if (-not $got.Ok) { Fail $got.Message $got.Fix }
$reported = docker run --rm $bundle.image version
if (-not (Docker-Ok)) { Fail 'The image loaded but does not start.' 'Copy the bundle again, or rebuild it.' }
Say "Image works: $reported"

# -------------------------------------------------------------- settings ----
$existing = @{}
if (Test-Path $envFile) {
  foreach ($line in Get-Content $envFile) {
    if ($line -match '^\s*([A-Z_]+)=(.*)$') { $existing[$Matches[1]] = $Matches[2] }
  }
}
$upgrade = ($existing.Count -gt 0) -and -not $Reconfigure
$mediaVolExists = $false
$null = Quiet { docker volume inspect $mediaVol }
if (Docker-Ok) { $mediaVolExists = $true }

if ($upgrade) {
  Step 'Upgrading the existing install'
  Say "Settings: $envFile"
  if ($existing['STAYARR_IMAGE'] -eq $bundle.image) { Say "Already on $($bundle.image); making sure it's running." }
  elseif ($existing['STAYARR_IMAGE']) { Say "From $($existing['STAYARR_IMAGE']) to $($bundle.image)" }
  $Port = [int]$existing['STAYARR_HOST_PORT']
  $TimeZone = $existing['TZ']
  if (-not $mediaVolExists) {
    Fail "The media volume $mediaVol is missing." 'Run install.ps1 -Reconfigure to set up the share again.'
  }
  # The download client's folder lives in .env from v0.1.3. One added to
  # docker-compose.yml by hand moves there, so this upgrade keeps it.
  if ($existing.ContainsKey('STAYARR_DOWNLOADS_DIR')) {
    $DownloadsFolder = $existing['STAYARR_DOWNLOADS_DIR']
  } else {
    $DownloadsFolder = Find-DownloadsMount $composeFile
    if ($DownloadsFolder) {
      Say "Found the downloads folder added to docker-compose.yml by hand: $DownloadsFolder"
      Say 'It moves into .env (STAYARR_DOWNLOADS_DIR), so this and later upgrades keep it at /downloads.'
    }
  }
  # The memory limit lives in .env from v0.4.4 (item 123). One set in
  # docker-compose.yml by hand moves there, so this upgrade keeps it.
  if (-not $MemLimit) {
    if ($existing['STAYARR_MEM_LIMIT']) {
      $MemLimit = $existing['STAYARR_MEM_LIMIT']
    } else {
      $MemLimit = Find-MemLimit $composeFile
      if ($MemLimit) {
        Say "Found the memory limit set in docker-compose.yml by hand: $MemLimit"
        Say 'It moves into .env (STAYARR_MEM_LIMIT), so this and later upgrades keep it.'
      }
    }
  }
} else {
  function Ask([string]$question, [string]$current) {
    if ($Unattended) { return $current }
    $answer = Read-Host "  $question [$current]"
    if ($answer) { return $answer.Trim() }
    return $current
  }
  if (-not $Unattended) { Step 'A few questions (press Enter to keep the value in brackets)' }
  # The saved values are the defaults, unless a value was passed on the command line.
  if ($existing['STAYARR_MEDIA_SHARE'] -and $existing['STAYARR_MEDIA_SHARE'] -ne 'test-volume' -and -not $PSBoundParameters.ContainsKey('MediaShare')) { $MediaShare = $existing['STAYARR_MEDIA_SHARE'] }
  if ($existing['STAYARR_HOST_PORT'] -and -not $PSBoundParameters.ContainsKey('Port')) { $Port = [int]$existing['STAYARR_HOST_PORT'] }
  if ($existing['TZ'] -and -not $PSBoundParameters.ContainsKey('TimeZone')) { $TimeZone = $existing['TZ'] }

  if (-not $LocalMediaForTest) {
    $MediaShare = (Ask 'Media folder on the network, holding Movies, TV and Music' $MediaShare) -replace '\\', '/'
    if ($MediaShare -notmatch '^//[^/]+/[^/]+') {
      Fail "That doesn't look like a network path: $MediaShare" 'Use the form //server/share/folder, for example //nas/share/Media.'
    }
  }
  $Port = [int](Ask 'Port for the web page' "$Port")
  $TimeZone = Ask 'Time zone, as an IANA name' $TimeZone

  # The memory limit (item 123): asked again only when reconfiguring; a
  # first install takes 512m, which is plenty.
  if (-not $MemLimit) {
    $MemLimit = $existing['STAYARR_MEM_LIMIT']
    if (-not $MemLimit) { $MemLimit = Find-MemLimit $composeFile }
  }
  if (-not $MemLimit) { $MemLimit = $defaultMemLimit }
  if ($existing.Count -gt 0 -and -not $PSBoundParameters.ContainsKey('MemLimit')) {
    for ($try = 0; ; $try++) {
      if (-not $Unattended) {
        Say ''
        Say 'StayArrwhile uses about 100 MB; 512m is plenty. 1g gives big subtitle syncs headroom.'
        $MemLimit = Ask 'Memory limit for StayArrwhile (512m, 1g)' $MemLimit
      }
      if (Test-MemLimit $MemLimit) { break }
      if ($Unattended -or $try -ge 2) { Fail "The memory limit $MemLimit isn't one Docker takes." 'Give a number with m or g, such as 512m or 1g.' }
      Say "Docker can't take $MemLimit as a memory limit; give a number with m or g, such as 512m or 1g."
    }
  }

  # The download client's folder, mounted at /downloads (field notes item 10).
  if (-not $PSBoundParameters.ContainsKey('DownloadsFolder')) {
    if ($existing.ContainsKey('STAYARR_DOWNLOADS_DIR')) { $DownloadsFolder = $existing['STAYARR_DOWNLOADS_DIR'] }
    if (-not $DownloadsFolder) { $DownloadsFolder = Find-DownloadsMount $composeFile }
  }
  for ($try = 0; ; $try++) {
    if (-not $Unattended) {
      Say ''
      Say 'If your download client (qBittorrent) saves finished downloads to a folder on this'
      Say 'PC rather than on the share, StayArrwhile needs to see that folder to import from it.'
      Say 'It appears as /downloads inside StayArrwhile. Type - for none.'
      $DownloadsFolder = Ask 'Folder where finished downloads are saved' $DownloadsFolder
    }
    if ($DownloadsFolder -eq '-') { $DownloadsFolder = '' }
    $DownloadsFolder = ($DownloadsFolder -replace '\\', '/').TrimEnd('/')
    if (-not $DownloadsFolder -or (Test-Path -LiteralPath $DownloadsFolder -PathType Container)) { break }
    if ($Unattended -or $try -ge 2) {
      Fail "The downloads folder $DownloadsFolder was not found on this PC." 'Give a folder that exists, such as C:/Users/you/Downloads/TORRENTS/COMPLETE, or none.'
    }
    Say "Can't find $DownloadsFolder on this PC; check the path and try again."
  }

  if (-not $LocalMediaForTest) {
    $smbUser = $SmbUser.Trim()
    $secure = $SmbPassword
    if (-not $Unattended) {
      Say ''
      Say "StayArrwhile signs in to the share the way this PC's File Explorer does."
      Say 'Leave the user name empty if the share allows guests.'
      $smbUser = (Read-Host '  Share user name (for example you, or NAS\you)').Trim()
      if ($smbUser) { $secure = Read-Host '  Share password (not shown, not saved in any file)' -AsSecureString }
    }
    $smbPass = ''
    if ($smbUser) {
      if (-not $secure) { Fail 'A share user name was given without a password.' 'Pass -SmbPassword (Read-Host -AsSecureString), or run without -Unattended.' }
      $bstr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($secure)
      try { $smbPass = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($bstr) }
      finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($bstr) }
    }
    if ($smbUser.Contains(',') -or $smbPass.Contains(',')) {
      Fail 'The share user name or password contains a comma, which the Linux SMB client cannot accept.' 'Use a share account whose password has no comma.'
    }

    # uid/gid 1000 is the user StayArrwhile runs as inside the container, so it
    # can rename imported files into the library.
    $opts = "vers=$SmbVersion,uid=1000,gid=1000,file_mode=0664,dir_mode=0775"
    if ($smbUser) {
      $domain = ''
      if ($smbUser.Contains('\')) { $domain, $smbUser = $smbUser.Split('\', 2) }
      $opts = "username=$smbUser,password=$smbPass,$opts"
      if ($domain) { $opts = "domain=$domain,$opts" }
    } else {
      $opts = "guest,$opts"
    }
  }

  # Re-create the media volume only when no container uses it. Removing a
  # network volume only forgets how to mount it; nothing on the share changes.
  if ($mediaVolExists) {
    $users = docker ps -a -q --filter "volume=$mediaVol"
    if ($users) {
      Step 'Stopping StayArrwhile to change the share settings'
      if (Test-Path $composeFile) {
        docker compose -p $Name --env-file $envFile -f $composeFile down
      } else {
        docker rm -f $users | Out-Null
      }
      $users = docker ps -a -q --filter "volume=$mediaVol"
      if ($users) { Fail "Another container still uses $mediaVol." 'Stop it in Docker Desktop, then run this again.' }
    }
    docker volume rm $mediaVol | Out-Null
    if (-not (Docker-Ok)) { Fail "Could not replace the volume $mediaVol." 'Close anything using it in Docker Desktop and run this again.' }
  }

  Step 'Creating the media volume'
  if ($LocalMediaForTest) {
    docker volume create $mediaVol | Out-Null
    Say 'Test mode: an empty volume stands in for the share.'
  } else {
    docker volume create --driver local --opt type=cifs --opt "device=$MediaShare" --opt "o=$opts" $mediaVol | Out-Null
    $opts = $null; $smbPass = $null
  }
  if (-not (Docker-Ok)) { Fail 'Docker could not create the media volume.' 'Check the path and try again.' }

  # Read-only check: list the share's top folder from a throwaway container.
  Step 'Checking StayArrwhile can read the share (read-only)'
  $listing = docker run --rm --entrypoint /bin/ls -v "${mediaVol}:/media:ro,nocopy" $bundle.image -1 /media
  if (-not (Docker-Ok)) {
    $null = Quiet { docker volume rm $mediaVol }
    Fail "Docker could not open $MediaShare." 'Check the user name and password (the ones File Explorer uses for this share), that the PC can reach the server, and run this again. For an older NAS, add -SmbVersion 2.1.'
  }
  if ($listing) { Say ('Found: ' + (($listing | Select-Object -First 8) -join ', ')) } else { Say 'The folder is empty.' }
}

if (-not $MemLimit) { $MemLimit = $defaultMemLimit }
if (-not (Test-MemLimit $MemLimit)) { Fail "The memory limit $MemLimit isn't one Docker takes." 'Give a number with m or g, such as 512m or 1g (-MemLimit 1g).' }
# Written the short way Docker and the screens read ("1GB" is "1g"; item 181b).
$MemLimit = Format-MemLimit $MemLimit

# ----------------------------------------------------------- write files ----
Step "Writing $InstallDir"
New-Item -ItemType Directory -Force -Path $InstallDir, $backupsDir | Out-Null
$bundleCompose = Join-Path $bundleDir 'docker-compose.yml'
$edits = @(Find-HandEdits $composeFile $bundleCompose)
if ($edits.Count -gt 0 -or (Find-DownloadsMount $composeFile) -or (Find-MemLimit $composeFile)) {
  # Keep the old file: the new one replaces it.
  $kept = Join-Path $InstallDir ('docker-compose.yml.before-' + $bundle.version + '-' + (Get-Date -Format 'yyyyMMdd-HHmmss'))
  Copy-Item -Force $composeFile $kept
  Say "The old docker-compose.yml is kept as $kept."
}
if ($edits.Count -gt 0) {
  Write-Host ''
  Write-Host '  Your docker-compose.yml has lines the installer did not write:' -ForegroundColor Yellow
  foreach ($e in $edits) { Write-Host "    $e" }
  Say 'The new file replaces it, so these lines will not be in it (the copy above keeps them).'
  if (-not $Unattended) {
    $go = Read-Host '  Replace it and carry on? (y/N)'
    if ($go -notmatch '^(y|yes)$') {
      Fail 'Stopped. StayArrwhile and its settings were not changed.' 'Tell the maintainer what those lines are for, or answer y to carry on without them.'
    }
  } else {
    Say 'Unattended: carrying on with the new file.'
  }
}
Copy-Item -Force $bundleCompose $composeFile
# With no downloads folder, an empty one stands in at /downloads.
New-Item -ItemType Directory -Force -Path (Join-Path $InstallDir 'no-download-folder-set') | Out-Null
$mediaShareSaved = $(if ($existing['STAYARR_MEDIA_SHARE'] -and $upgrade) { $existing['STAYARR_MEDIA_SHARE'] } elseif ($LocalMediaForTest) { 'test-volume' } else { $MediaShare })
$mediaNames = ''
if ($mediaShareSaved -and $mediaShareSaved -ne 'test-volume') { $mediaNames = Get-ShareNames $mediaShareSaved }
$envText = @(
  '# Written by install.ps1. Run install.ps1 -Reconfigure to change these.',
  "STAYARR_IMAGE=$($bundle.image)",
  "STAYARR_CONTAINER=$container",
  "STAYARR_HOST_PORT=$Port",
  "TZ=$TimeZone",
  "STAYARR_BACKUPS_DIR=$($backupsDir -replace '\\', '/')",
  "STAYARR_CONFIG_VOLUME=$configVol",
  "STAYARR_MEDIA_VOLUME=$mediaVol",
  "STAYARR_MEDIA_SHARE=$mediaShareSaved",
  '# The share by every name this PC knows it (network path, mapped drive letters),',
  '# so StayArrwhile turns the old apps'' and qBittorrent''s paths into /media/... itself.',
  "STAYARR_MEDIA_NAMES=$mediaNames",
  '# The folder on this PC where the download client saves finished downloads,',
  '# mounted at /downloads. Empty: none (an empty stand-in folder is mounted).',
  "STAYARR_DOWNLOADS_DIR=$DownloadsFolder",
  '# The container''s memory limit (docker-compose.yml mem_limit). 512m is plenty;',
  '# install.ps1 -Reconfigure asks for another.',
  "STAYARR_MEM_LIMIT=$MemLimit"
) -join "`n"
[IO.File]::WriteAllText($envFile, $envText + "`n", (New-Object Text.UTF8Encoding $false))
Say "Settings in $envFile (no passwords in it)."
Say "Backups will appear in $backupsDir."
if ($mediaNames -match '\|') { Say "The share is also known here as: $(($mediaNames -split '\|' | Select-Object -Skip 1) -join ', ')" }
if ($DownloadsFolder) { Say "Downloads folder: $DownloadsFolder, seen by StayArrwhile as /downloads." }
if ($MemLimit -ne $defaultMemLimit) { Say "Memory limit: $MemLimit." }

# ----------------------------------------------------------------- start ----
Step 'Starting StayArrwhile'
docker compose -p $Name --env-file $envFile -f $composeFile up -d --remove-orphans
if (-not (Docker-Ok)) { Fail 'Docker Compose could not start StayArrwhile.' "Look at the messages above; the settings are in $envFile." }

Say 'Waiting for it to report healthy (up to 2 minutes)...'
$status = ''
for ($i = 0; $i -lt 40; $i++) {
  $status = Quiet { docker inspect -f '{{.State.Health.Status}}' $container }
  if ($status -eq 'healthy') { break }
  if ($status -eq 'unhealthy') { break }
  Start-Sleep -Seconds 3
}
if ($status -ne 'healthy') {
  Write-Host ''
  docker logs --tail 30 $container
  Fail "StayArrwhile started but is $status." 'The last log lines are above. Docker Desktop > Containers > stayarrwhile shows the rest.'
}

$addrs = @()
try {
  $gateway = @{}
  try {
    foreach ($c in (Get-NetIPConfiguration -ErrorAction Stop)) { if ($c.IPv4DefaultGateway) { $gateway[$c.InterfaceAlias] = $true } }
  } catch { }
  $addrs = @(Get-NetIPAddress -AddressFamily IPv4 -ErrorAction Stop |
    Where-Object { $_.IPAddress -notlike '127.*' -and $_.IPAddress -notlike '169.254.*' -and $_.InterfaceAlias -notmatch 'vEthernet|WSL|Docker|Loopback' } |
    ForEach-Object {
      $d = Describe-Address $_.IPAddress $_.InterfaceAlias ([bool]$gateway[$_.InterfaceAlias])
      [pscustomobject]@{ IP = $_.IPAddress; Rank = $d[0]; Words = $d[1] }
    } | Sort-Object Rank, IP)
} catch { }

Write-Host ''
Write-Host "  StayArrwhile $($bundle.version) is running." -ForegroundColor Green
Say "On this PC:        http://localhost:$Port"
foreach ($a in $addrs) { Say ('From the network:  {0,-26} {1}' -f "http://$($a.IP):$Port", $a.Words) }
if (@($addrs | Where-Object { $_.Rank -ge 2 }).Count -gt 0) {
  Say 'Docker Desktop answers on every address above, always behind the sign-in.'
  Say 'Use the home-network one; VPN and Tailscale addresses work only through those.'
}
Say ''
if ($DownloadsFolder) {
  Say "Settings > Connections now checks where qBittorrent saves and suggests the"
  Say "remote path mapping for $DownloadsFolder -> /downloads."
} elseif ($upgrade) {
  Say 'Tip: if qBittorrent saves finished downloads to a folder on this PC, run'
  Say 'install.cmd -Reconfigure and give that folder, so imports can reach it.'
}
if ($upgrade) {
  Say 'Your settings and library were kept. If the database needed changes, a'
  Say "'Before update' backup was taken first (System > Backups, and $backupsDir)."
} else {
  Say 'A new install opens first-run setup. In the Paths step your share is'
  Say '/media inside StayArrwhile, so the root folders are /media/Movies,'
  Say '/media/TV and /media/Music.'
}
if (-not $NoBrowser) { Start-Process "http://localhost:$Port" }
