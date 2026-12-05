<#
.SYNOPSIS
  Adds popular albums to StayArrwhile from a chart or a curated list.

.DESCRIPTION
  Sources:
    ListenBrainz (default)  The most-played albums across ListenBrainz, for a
                            week, month, quarter, half year, year or all time.
    Series                  A MusicBrainz release-group series, such as
                            "Rolling Stone: 500 Greatest Albums of All Time".

  For each album it adds the artist with nothing else monitored (no back
  catalogue, no future releases), monitors just that album, and (unless
  -NoSearch) searches for it. It shows the whole list first and changes
  nothing until you type y. Albums already in your library are left alone.

  Talks to: your StayArrwhile (with its API key), api.listenbrainz.org and,
  for series, musicbrainz.org at one request a second. Nothing else.

.EXAMPLE
  .\add-popular-music.ps1
  # top 50 albums of all time on ListenBrainz
.EXAMPLE
  .\add-popular-music.ps1 -Range year -Count 25
.EXAMPLE
  .\add-popular-music.ps1 -Source Series -Count 100
  # Rolling Stone 500 Greatest Albums (2020), the first 100 by rank
.EXAMPLE
  .\add-popular-music.ps1 -DryRun
  # just show the list and what would happen
#>
[CmdletBinding()]
param(
  [string]$StayArrwhile = 'http://localhost:6262',
  # Settings > General > API key. If left out: $env:STAYARR_API_KEY, else asked for.
  [string]$ApiKey = $env:STAYARR_API_KEY,
  [ValidateSet('ListenBrainz', 'Series')][string]$Source = 'ListenBrainz',
  [ValidateSet('week', 'month', 'quarter', 'half_yearly', 'year', 'all_time')][string]$Range = 'all_time',
  # Rolling Stone: 500 Greatest Albums of All Time, 2020 edition.
  [string]$SeriesId = '6a4b53b9-2756-4afe-93f2-306039d41910',
  [ValidateRange(1, 500)][int]$Count = 50,
  # 0 = StayArrwhile's defaults (the folder's default profile, "Albums + EPs", the first music root).
  [long]$ProfileId = 0,
  [long]$MetadataProfileId = 0,
  [long]$RootFolderId = 0,
  [switch]$NoSearch,
  [switch]$DryRun,
  [switch]$Yes
)

$ErrorActionPreference = 'Stop'
$ua = 'StayArrwhile-add-popular-music/1.0 ( https://github.com/stayarrwhile/stayarrwhile )'
$base = $StayArrwhile.TrimEnd('/') + '/api/v1'

function Say([string]$t, [string]$c = 'Gray') { Write-Host "  $t" -ForegroundColor $c }
function Step([string]$t) { Write-Host ''; Write-Host "==> $t" -ForegroundColor Cyan }
function Fail([string]$t, [string]$fix) { Write-Host "  $t" -ForegroundColor Red; if ($fix) { Write-Host "  $fix" -ForegroundColor Yellow }; exit 1 }

# --- API key (never printed) ---------------------------------------------------
if (-not $ApiKey) {
  $sec = Read-Host '  StayArrwhile API key (Settings > General; not shown)' -AsSecureString
  $b = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($sec)
  try { $ApiKey = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($b) } finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($b) }
}
$hdr = @{ 'X-Api-Key' = $ApiKey; 'User-Agent' = $ua }

function Api([string]$method, [string]$path, $body) {
  $p = @{ Method = $method; Uri = $base + $path; Headers = $hdr; TimeoutSec = 60 }
  if ($null -ne $body) { $p.Body = ($body | ConvertTo-Json -Depth 5); $p.ContentType = 'application/json' }
  return Invoke-RestMethod @p
}
function ProblemText($err) {
  try { $j = $err.ErrorDetails.Message | ConvertFrom-Json; return ($j.detail + ' ' + $j.fix).Trim() } catch { return $err.Exception.Message }
}

$lastMb = [DateTime]::MinValue
function MusicBrainz([string]$path) {
  # MusicBrainz asks for at most one request a second.
  $wait = 1100 - ([DateTime]::UtcNow - $lastMb).TotalMilliseconds
  if ($wait -gt 0) { Start-Sleep -Milliseconds ([int]$wait) }
  $script:lastMb = [DateTime]::UtcNow
  return Invoke-RestMethod -Uri ('https://musicbrainz.org/ws/2/' + $path) -Headers @{ 'User-Agent' = $ua; 'Accept' = 'application/json' } -TimeoutSec 30
}

# --- 1. Check StayArrwhile -------------------------------------------------------
Step "StayArrwhile at $StayArrwhile"
try { $status = Api GET '/music/status' $null } catch {
  Fail "Couldn't reach StayArrwhile's music API: $(ProblemText $_)" 'Check the address (-StayArrwhile http://192.0.2.10:6262, with the address of the PC StayArrwhile runs on) and the API key.'
}
Say 'Connected.'

# --- 2. Get the list ---------------------------------------------------------------
$items = New-Object System.Collections.ArrayList
if ($Source -eq 'ListenBrainz') {
  Step "ListenBrainz: top $Count albums ($Range)"
  $offset = 0
  $rank = 0
  while ($items.Count -lt $Count) {
    $n = [Math]::Min(100, $Count - $items.Count)
    $r = Invoke-RestMethod -Uri "https://api.listenbrainz.org/1/stats/sitewide/release-groups?range=$Range&count=$n&offset=$offset" -Headers @{ 'User-Agent' = $ua } -TimeoutSec 30
    $rgs = @($r.payload.release_groups)
    if ($rgs.Count -eq 0) { break }
    foreach ($g in $rgs) {
      if (-not $g.release_group_mbid -or -not $g.artist_mbids -or @($g.artist_mbids).Count -eq 0) { continue }
      $rank++
      [void]$items.Add([pscustomobject]@{ Rank = $rank; Artist = $g.artist_name; ArtistMbid = @($g.artist_mbids)[0]; Album = $g.release_group_name; AlbumMbid = $g.release_group_mbid })
    }
    $offset += $rgs.Count
  }
} else {
  Step "MusicBrainz series $SeriesId"
  $s = MusicBrainz "series/$SeriesId`?inc=release-group-rels&fmt=json"
  Say $s.name
  $rels = @($s.relations | Where-Object { $_.'target-type' -eq 'release_group' })
  $sorted = $rels | Sort-Object { $k = 0; [void][int]::TryParse([string]$_.'attribute-values'.number, [ref]$k); if ($k -eq 0) { 99999 } else { $k } } | Select-Object -First $Count
  Say "Looking up each album's artist ($(@($sorted).Count) at one a second)..."
  $i = 0
  foreach ($rel in $sorted) {
    $i++
    $rg = MusicBrainz "release-group/$($rel.release_group.id)?inc=artist-credits&fmt=json"
    $ac = @($rg.'artist-credit')
    if ($ac.Count -eq 0) { continue }
    [void]$items.Add([pscustomobject]@{ Rank = [string]$rel.'attribute-values'.number; Artist = (($ac | ForEach-Object { $_.name + $_.joinphrase }) -join ''); ArtistMbid = $ac[0].artist.id; Album = $rg.title; AlbumMbid = $rg.id })
    if ($i % 10 -eq 0) { Say "  $i done" }
  }
}
if ($items.Count -eq 0) { Fail 'The list came back empty.' 'Try another -Range or -SeriesId.' }

# --- 3. What's already here --------------------------------------------------------
Step 'Reading your music library'
$byArtist = @{}
foreach ($row in @(Api GET '/music/artists' $null | ForEach-Object { $_ })) {
  # Windows PowerShell returns an empty JSON array as one empty item: skip it.
  if ($null -eq $row -or $null -eq $row.id) { continue }
  $d = Api GET "/music/artists/$($row.id)" $null
  $byArtist[$d.mbid] = $d
}
Say "$($byArtist.Count) artists in StayArrwhile."

$plan = foreach ($it in $items) {
  $a = $byArtist[$it.ArtistMbid]
  $al = $null
  if ($a) { $al = @($a.albums) | Where-Object { $_.mbid -eq $it.AlbumMbid } | Select-Object -First 1 }
  $what = if (-not $a) { 'add artist + album' }
          elseif (-not $al) { 'artist here; album not listed' }
          elseif ($al.state -eq 'ondisk') { 'already on disk' }
          elseif ($al.monitored) { 'already wanted' }
          else { 'monitor album' }
  [pscustomobject]@{ Rank = $it.Rank; Artist = $it.Artist; Album = $it.Album; Action = $what; Item = $it }
}
$plan | Select-Object Rank, Artist, Album, Action | Format-Table -AutoSize | Out-String -Width 160 | Write-Host
$todo = @($plan | Where-Object { $_.Action -in 'add artist + album', 'monitor album', 'artist here; album not listed' })
$newArtists = @($todo | Where-Object { $_.Action -eq 'add artist + album' } | ForEach-Object { $_.Item.ArtistMbid } | Select-Object -Unique).Count
Say "$($todo.Count) albums to add or monitor ($newArtists new artists). Back catalogues stay unmonitored." 'White'
if (-not $NoSearch) { Say 'Each one is searched for once it is monitored.' }

if ($DryRun) { Say 'Dry run: nothing changed.' 'Yellow'; exit 0 }
if ($todo.Count -eq 0) { Say 'Nothing to do.' 'Green'; exit 0 }
if (-not $Yes) {
  $ans = Read-Host '  Go ahead? (y/N)'
  if ($ans -notmatch '^(y|yes)$') { Say 'Stopped: nothing changed.' 'Yellow'; exit 0 }
}

# --- 4. Do it -------------------------------------------------------------------------
Step 'Adding'
$ok = 0; $skipped = 0; $failed = 0
function WaitForAlbum([long]$artistId, [string]$albumMbid, [string]$label) {
  # The artist's albums arrive from MusicBrainz a page at a time in a
  # background refresh, queued behind other artists at one request a second.
  # Wait for this album to appear, or for the refresh to finish, up to 10 min.
  for ($t = 0; $t -lt 300; $t++) {
    $d = Api GET "/music/artists/$artistId" $null
    if (@($d.albums) | Where-Object { $_.mbid -eq $albumMbid }) { return $d }
    # Between MusicBrainz retries (it answers "busy" under load) an artist can
    # show not-refreshing with no albums yet: keep waiting in that case.
    if (-not $d.refreshing -and @($d.albums).Count -gt 0) { return $d }
    if ($t -gt 0 -and $t % 15 -eq 0) { Say "      still fetching $label's albums from MusicBrainz ($(@($d.albums).Count) so far)..." 'DarkGray' }
    Start-Sleep -Seconds 2
  }
  return $d
}
foreach ($p in $todo) {
  $it = $p.Item
  $label = "$($it.Artist) - $($it.Album)"
  try {
    $a = $byArtist[$it.ArtistMbid]
    if (-not $a) {
      $body = @{ mbid = $it.ArtistMbid; monitored = $true; monitor = 'none'; monitorNew = 'none'; search = $false; name = $it.Artist }
      if ($ProfileId) { $body.profileId = $ProfileId }
      if ($MetadataProfileId) { $body.metadataProfileId = $MetadataProfileId }
      if ($RootFolderId) { $body.rootFolderId = $RootFolderId }
      $added = Api POST '/music/artists' $body
      $a = WaitForAlbum $added.id $it.AlbumMbid $it.Artist
      $byArtist[$it.ArtistMbid] = $a
    } elseif (-not (@($a.albums) | Where-Object { $_.mbid -eq $it.AlbumMbid })) {
      $a = WaitForAlbum $a.id $it.AlbumMbid $it.Artist
      $byArtist[$it.ArtistMbid] = $a
    }
    $al = @($a.albums) | Where-Object { $_.mbid -eq $it.AlbumMbid } | Select-Object -First 1
    if (-not $al) {
      if (@($a.albums).Count -eq 0) {
        Say "LATER $label : MusicBrainz hasn't sent this artist's albums yet (it's busy). StayArrwhile keeps retrying; run this script again later to monitor the album." 'Yellow'
      } else {
        Say "SKIP  $label : not in the artist's album list (its type, e.g. compilation, live or soundtrack, may be outside the metadata profile)." 'Yellow'
      }
      $skipped++; continue
    }
    if (-not $al.monitored) { [void](Api PUT "/music/albums/$($al.id)" @{ monitored = $true }) }
    if (-not $NoSearch -and $al.state -ne 'ondisk') { [void](Api POST "/music/albums/$($al.id)/search" $null) }
    Say "OK    $label" 'Green'
    $ok++
  } catch {
    Say "FAIL  $label : $(ProblemText $_)" 'Red'
    $failed++
  }
}

Write-Host ''
Say "Done: $ok added or monitored, $skipped skipped, $failed failed." 'White'
if (-not $NoSearch) { Say 'Searches are queued: follow them in Activity. Albums no indexer has stay wanted and are retried on the Missing search schedule.' }
