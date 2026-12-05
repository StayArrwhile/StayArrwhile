<#
.SYNOPSIS
  The bundle's privacy check (field notes item 110, v0.4.2): nothing that
  ships may name the owner's own setup.

.DESCRIPTION
  Dot-source it (tools\release.ps1 does). Two functions:

  Get-OwnerDetails  the owner's details, learnt on the build PC at run time,
                    so they are never written into the repository:
                    - the Windows user name;
                    - every author and committer e-mail in the git history,
                      except the project's own address and noreply ones;
                    - this PC's home-network addresses;
                    - the media share's server and name, from an install's
                      .env when this PC has one;
                    - each line of .dev\owner-details.txt (git-ignored), for
                      what this PC can't know, such as the NAS share's name.

  Find-OwnerDetails the files that name one of them. It also fails, whatever
                    the details, on:
                    - any 192.168.x.x address (the app's examples use the
                      192.0.2.x documentation range);
                    - a Windows profile path, C:\Users\<name>, for any name
                      but the examples' "you" (and Public, Default).
                    Zips are opened; image tarballs (.tar, .gz) are skipped,
                    so pass the image's own files (its binary, its config)
                    separately. Hits are "file:line: rule", never the value.

  Tested by tools\security\bundle-pii.test.ps1.
#>

# 192.168 addresses allowed to ship: none. The connection forms' examples
# ("such as 192.0.2.20 or nas.lan") use the documentation range, which no
# home network uses. Add one here only for a placeholder that must look like
# a home address.
$script:PiiAllowedAddresses = @()
# Profile folder names that are examples, not someone's account.
$script:PiiAllowedProfiles = @('you', 'public', 'default', 'all users', '<you>', '%username%', '$env:username', '...')
# Share parts too generic to mean anything on their own.
$script:PiiGenericWords = @('nas', 'share', 'media', 'data', 'server', 'public', 'video', 'videos', 'movies', 'tv', 'music', 'plex', 'home', 'storage', 'files', 'localhost')

function New-OwnerDetail([string]$what, [string]$value) {
  return [pscustomobject]@{ What = $what; Value = $value }
}

# This PC's home-network addresses (10.x and 192.168.x; Docker's and WSL's
# adapters left out, as install.ps1 does).
function Get-LanAddresses {
  try {
    return @(Get-NetIPAddress -AddressFamily IPv4 -ErrorAction Stop |
      Where-Object { ($_.IPAddress -like '192.168.*' -or $_.IPAddress -like '10.*') -and $_.InterfaceAlias -notmatch 'vEthernet|WSL|Docker|Loopback' } |
      ForEach-Object { $_.IPAddress })
  } catch { return @() }
}

# "//server/share/rest" or "\\server\share\rest" or "P:/rest": the server,
# the share's name and the path, in both slash styles.
function Get-ShareDetails([string]$name) {
  $out = @()
  $n = ($name -replace '\\', '/').Trim().TrimEnd('/')
  if ($n -match '^//([^/]+)/([^/]+)(/.*)?$') {
    $server = $Matches[1]; $share = $Matches[2]
    foreach ($part in @($server, $share)) {
      if ($part.Length -ge 4 -and $script:PiiGenericWords -notcontains $part.ToLowerInvariant()) { $out += New-OwnerDetail 'the media share''s server or name' $part }
    }
    $out += New-OwnerDetail 'the media share''s path' "//$server/$share"
    $out += New-OwnerDetail 'the media share''s path' "\\$server\$share"
  } elseif ($n -match '^[A-Za-z]:(/.{4,})$') {
    $out += New-OwnerDetail 'the media share''s drive path' $n
    $out += New-OwnerDetail 'the media share''s drive path' ($n -replace '/', '\')
  }
  return $out
}

function Get-OwnerDetails {
  param(
    [Parameter(Mandatory)][string]$Repo,
    [string]$InstallEnv = 'C:\StayArrwhile\.env',
    [string]$ExtraFile = '',
    [string]$UserName = $env:USERNAME,
    [string[]]$Addresses = (Get-LanAddresses)
  )
  $list = New-Object System.Collections.Generic.List[object]
  if ($UserName -and $UserName.Length -ge 3) { $list.Add((New-OwnerDetail 'the Windows user name' $UserName)) }

  $ErrorActionPreference = 'Continue'
  $own = "$(git -C $Repo config user.email 2>$null)".Trim()
  $emails = @(git -C $Repo log --all --format='%ae%n%ce' 2>$null | ForEach-Object { "$_".Trim() } | Where-Object { $_ } | Sort-Object -Unique)
  $ErrorActionPreference = 'Stop'
  foreach ($e in $emails) {
    if ($e -ieq $own -or $e -match 'noreply' -or $e -notmatch '@') { continue }
    $list.Add((New-OwnerDetail 'an e-mail address from the git history' $e))
  }

  foreach ($a in @($Addresses)) { if ($a) { $list.Add((New-OwnerDetail 'an address of this PC' $a)) } }

  if ($InstallEnv -and (Test-Path -LiteralPath $InstallEnv)) {
    foreach ($line in [IO.File]::ReadAllLines($InstallEnv)) {
      if ($line -match '^\s*STAYARR_MEDIA_(SHARE|NAMES)=(.+)$') {
        foreach ($name in ($Matches[2] -split '\|')) {
          if ($name -and $name -ne 'test-volume') { foreach ($d in (Get-ShareDetails $name)) { $list.Add($d) } }
        }
      }
    }
  }

  if ($ExtraFile -and (Test-Path -LiteralPath $ExtraFile)) {
    foreach ($line in [IO.File]::ReadAllLines($ExtraFile)) {
      $t = $line.Trim()
      if (-not $t -or $t.StartsWith('#')) { continue }
      if ($t.Length -lt 3) { continue }
      $list.Add((New-OwnerDetail 'a line of .dev\owner-details.txt' $t))
      if ($t -match '^(//|\\\\|[A-Za-z]:[\\/])') { foreach ($d in (Get-ShareDetails $t)) { $list.Add($d) } }
    }
  }

  # One entry per value.
  $seen = @{}
  $unique = New-Object System.Collections.Generic.List[object]
  foreach ($d in $list) {
    $k = $d.Value.ToLowerInvariant()
    if (-not $seen.ContainsKey($k)) { $seen[$k] = $true; $unique.Add($d) }
  }
  return , $unique.ToArray()
}

# The text of a file as the scan reads it: bytes as Latin-1 (so ASCII and
# UTF-8 text and binaries all keep their ASCII), plus UTF-16 when the file
# says it is, lower-cased.
function Read-ScanText([string]$file) {
  $bytes = [IO.File]::ReadAllBytes($file)
  $text = [Text.Encoding]::GetEncoding(28591).GetString($bytes)
  if ($bytes.Length -ge 2 -and (($bytes[0] -eq 0xFF -and $bytes[1] -eq 0xFE) -or ($bytes[0] -eq 0xFE -and $bytes[1] -eq 0xFF))) {
    $enc = if ($bytes[0] -eq 0xFF) { [Text.Encoding]::Unicode } else { [Text.Encoding]::BigEndianUnicode }
    $text += "`n" + $enc.GetString($bytes)
  }
  return $text.ToLowerInvariant()
}

# The rules a text breaks, as "line: rule" (one per line and rule); never
# the values. The line is counted from the newlines before the match.
function Test-ScanText([string]$text, $Details) {
  $why = New-Object System.Collections.Generic.List[string]
  $add = {
    param([int]$at, [string]$what)
    $line = 1
    $i = $text.IndexOf("`n")
    while ($i -ge 0 -and $i -lt $at) { $line++; $i = $text.IndexOf("`n", $i + 1) }
    $h = "${line}: $what"
    if (-not $why.Contains($h)) { $why.Add($h) }
  }
  foreach ($d in @($Details)) {
    $v = $d.Value.ToLowerInvariant()
    $at = $text.IndexOf($v, [StringComparison]::Ordinal)
    while ($at -ge 0) { & $add $at $d.What; $at = $text.IndexOf($v, $at + $v.Length, [StringComparison]::Ordinal) }
  }
  foreach ($m in [regex]::Matches($text, '192\.168\.[0-9.]*')) {
    if ($script:PiiAllowedAddresses -notcontains $m.Value.TrimEnd('.')) { & $add $m.Index 'a 192.168 address (examples use 192.0.2.x)' }
  }
  foreach ($m in [regex]::Matches($text, '[a-z]:[\\/]+users[\\/]+([^\\/\s"''`<>|:;,)]*)')) {
    $who = $m.Groups[1].Value.Trim()
    if ($who -and $script:PiiAllowedProfiles -notcontains $who) { & $add $m.Index 'a Windows profile path (C:\Users\<name>) other than C:\Users\you' }
  }
  return $why
}

function Find-OwnerDetails {
  param(
    [Parameter(Mandatory)][string[]]$Paths,
    $Details = @()
  )
  $hits = New-Object System.Collections.Generic.List[string]
  $scratch = Join-Path ([IO.Path]::GetTempPath()) ('stayarr-pii-' + [guid]::NewGuid().ToString('N'))
  try {
    $queue = New-Object System.Collections.Generic.Queue[object]
    foreach ($p in $Paths) { if ($p) { $queue.Enqueue([pscustomobject]@{ Path = $p; Name = (Split-Path $p -Leaf) }) } }
    $n = 0
    while ($queue.Count -gt 0) {
      $item = $queue.Dequeue()
      if (-not (Test-Path -LiteralPath $item.Path)) { $hits.Add("$($item.Name): missing, so it couldn't be checked"); continue }
      if (Test-Path -LiteralPath $item.Path -PathType Container) {
        $root = (Resolve-Path -LiteralPath $item.Path).Path.TrimEnd('\')
        foreach ($f in Get-ChildItem -LiteralPath $root -Recurse -File -Force) {
          $queue.Enqueue([pscustomobject]@{ Path = $f.FullName; Name = ($item.Name + '/' + $f.FullName.Substring($root.Length + 1).Replace('\', '/')) })
        }
        continue
      }
      $ext = [IO.Path]::GetExtension($item.Path).ToLowerInvariant()
      if ($ext -eq '.gz' -or $ext -eq '.tar') { continue }
      if ($ext -eq '.zip') {
        $n++
        $into = Join-Path $scratch "zip$n"
        Expand-Archive -LiteralPath $item.Path -DestinationPath $into
        $queue.Enqueue([pscustomobject]@{ Path = $into; Name = $item.Name })
        continue
      }
      foreach ($w in (Test-ScanText (Read-ScanText $item.Path) $Details)) { $hits.Add("$($item.Name):$w") }
    }
  } finally {
    if (Test-Path -LiteralPath $scratch) { Remove-Item -Recurse -Force -LiteralPath $scratch }
  }
  return , $hits.ToArray()
}
