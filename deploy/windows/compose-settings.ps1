# What install.ps1 reads from an existing docker-compose.yml: the settings
# an owner added to it by hand, which move into .env so upgrades keep them
# (the file itself is replaced by each version's). Dot-sourced by
# install.ps1; tested by compose-settings.test.ps1.

# The lines of the compose file that v0.1.1 and v0.1.2 installed, trimmed.
# Anything else found in an existing C:\StayArrwhile\docker-compose.yml was
# added by hand, and is shown before the file is replaced.
$knownComposeLines = @(
  'services:', 'stayarrwhile:', 'image: ${STAYARR_IMAGE:?run install.ps1 first}',
  'container_name: ${STAYARR_CONTAINER:-stayarrwhile}', 'restart: unless-stopped', 'ports:',
  '- "${STAYARR_HOST_PORT:-6262}:6262"', 'environment:', 'TZ: ${TZ:-Europe/London}', 'STAYARR_LOG_LEVEL: info',
  'volumes:', '- config:/config', '- ${STAYARR_BACKUPS_DIR:?run install.ps1 first}:/config/backups',
  '- type: volume', 'source: media', 'target: /media', 'volume:', 'nocopy: true', 'mem_limit: 512m',
  'config:', 'name: ${STAYARR_CONFIG_VOLUME:-stayarrwhile-config}', 'media:',
  'name: ${STAYARR_MEDIA_VOLUME:-stayarrwhile-media}', 'external: true'
)

# The memory limit every installer before v0.4.4 wrote.
$defaultMemLimit = '512m'

# A /downloads mount added by hand ("- C:/Users/.../COMPLETE:/downloads"),
# the field-notes item 10 workaround. Returns the host folder, or ''.
function Find-DownloadsMount([string]$file) {
  if (-not (Test-Path $file)) { return '' }
  foreach ($line in Get-Content $file) {
    if ($line -match '^\s*-\s*["'']?(.+?):/downloads(:(ro|rw))?["'']?\s*$') {
      $src = $Matches[1].Trim()
      if ($src -notmatch '^\$\{') { return $src }
    }
  }
  return ''
}

# A memory limit set by hand in docker-compose.yml ("mem_limit: 1g"): the
# installer rewrote the file on upgrade, so it was lost (item 123). Returns
# it, or '' when the file has the installer's own (512m, or the .env one).
function Find-MemLimit([string]$file) {
  if (-not (Test-Path $file)) { return '' }
  foreach ($line in Get-Content $file) {
    if ($line -match '^\s*mem_limit:\s*["'']?([^"''#\s]+)["'']?\s*(#.*)?$') {
      $v = $Matches[1].Trim()
      if ($v -ne $defaultMemLimit -and $v -notmatch '^\$\{') { return $v }
    }
  }
  return ''
}

# A memory limit as Docker reads it, written the short way for .env:
# "1GB", "1gb" and "1GiB" are "1g", "1.5G" is "1.5g", "512MB" is "512m".
# Docker takes a number with b, k, m, g or t in any case, then an optional
# "b" or "ib" (binary multiples). '' when it wouldn't do: no unit (Docker
# reads a bare number as bytes), or under its 6 MB least (item 181b: a
# hand-set "1GB" was refused and stopped the upgrade, and "2048" was taken).
function Format-MemLimit([string]$value) {
  if ($value -notmatch '^\s*([0-9]+(\.[0-9]+)?)\s*([bkmgtBKMGT])([iI]?[bB])?\s*$') { return '' }
  $number, $unit = $Matches[1], $Matches[3].ToLowerInvariant()
  $bytes = [double]::Parse($number, [Globalization.CultureInfo]::InvariantCulture) * @{ b = 1; k = 1KB; m = 1MB; g = 1GB; t = 1TB }[$unit]
  if ($bytes -lt 6MB) { return '' }
  return $number + $unit
}

# Whether a memory limit is one Docker takes (Format-MemLimit).
function Test-MemLimit([string]$value) {
  return [bool](Format-MemLimit $value)
}

# Lines of an existing compose file that neither the old nor the new
# installer wrote (the /downloads mount and the memory limit aside: they
# move into .env).
function Find-HandEdits([string]$file, [string]$newFile) {
  if (-not (Test-Path $file)) { return @() }
  $known = @{}
  foreach ($l in $knownComposeLines) { $known[$l] = $true }
  foreach ($l in Get-Content $newFile) { $known[$l.Trim()] = $true }
  $out = @()
  foreach ($line in Get-Content $file) {
    $t = $line.Trim()
    if (-not $t -or $t.StartsWith('#') -or $known[$t]) { continue }
    if ($t -match ':/downloads(:(ro|rw))?["'']?$') { continue }
    if ($t -match '^mem_limit:') { continue }
    $out += $line
  }
  return $out
}
