# The release command's small helpers (tools\release.ps1 dot-sources this):
# printing, checks, git and docker, the build PC's lock, the private folder,
# the test installs' API, and the secret scan. They use the release's own
# variables ($repo, $created, $Rehearse) from the script that loads them.

$script:passed = New-Object System.Collections.Generic.List[string]
$script:steps = New-Object System.Collections.Generic.List[object]

# --- printing and checks ------------------------------------------------------

function Step([string]$text) {
  $script:steps.Add([pscustomobject]@{ Name = $text; At = Get-Date })
  Write-Host ''
  Write-Host "==> $text" -ForegroundColor Cyan
}
# How long each step took, for the summary.
function Step-Times {
  for ($i = 0; $i -lt $script:steps.Count; $i++) {
    $end = if ($i + 1 -lt $script:steps.Count) { $script:steps[$i + 1].At } else { Get-Date }
    $s = [int]($end - $script:steps[$i].At).TotalSeconds
    Say ('  {0,2}:{1:00}  {2}' -f [math]::Floor($s / 60), ($s % 60), $script:steps[$i].Name)
  }
}
function Say([string]$text) { Write-Host "  $text" }
function Passed([string]$text) { $script:passed.Add($text); Write-Host "  ok   $text" -ForegroundColor Green }
function Stop-Release([string]$text, [string]$fix = '') {
  if ($fix) { throw "$text`n  $fix" }
  throw $text
}
function Check([bool]$ok, [string]$what, [string]$detail = '') {
  if ($ok) { Passed $what } else { Stop-Release "Failed: $what." $detail }
}

# --- git and docker -------------------------------------------------------------

# Runs a command whose stderr isn't an error (git, gh and docker chat there).
function Quiet([scriptblock]$command) { $ErrorActionPreference = 'Continue'; & $command 2>$null }
function Git-Out {
  $a = $args
  $out = Quiet { git -C $repo @a }
  return ((@($out) | ForEach-Object { "$_" }) -join "`n").Trim()
}
# The release before $tag: the newest v* tag HEAD contains, other than $tag
# itself (a run picking up after the tag was pushed has $tag on HEAD).
function Get-PreviousTag([string]$tag) { return (Git-Out describe --tags --abbrev=0 --match 'v[0-9]*' --exclude $tag HEAD) }
# The main checkout: where dist\ and .dev\ are, also when this runs from a worktree.
function Main-Checkout { return ((Git-Out worktree list --porcelain) -split "`n")[0] -replace '^worktree ', '' }
function Free-Port {
  $l = New-Object System.Net.Sockets.TcpListener([System.Net.IPAddress]::Loopback, 0)
  $l.Start(); $port = $l.LocalEndpoint.Port; $l.Stop()
  return $port
}
# -NonInteractive: any question (Read-Host) fails the run instead of waiting.
function Run-Script([string]$file, [string[]]$arguments, [switch]$NonInteractive) {
  $ErrorActionPreference = 'Continue'
  $ps = @('-NoProfile', '-ExecutionPolicy', 'Bypass')
  if ($NonInteractive) { $ps += '-NonInteractive' }
  $out = & powershell.exe @ps -File $file @arguments 2>&1 | ForEach-Object { "$_" }
  return [pscustomobject]@{ Code = $LASTEXITCODE; Text = ($out -join "`n") }
}

# --- the build PC's lock (tools\ci\pc-lock.mjs) ----------------------------------

# One heavy Docker run at a time on this PC (e2e, media, CI's local runs and
# this command). Held only while this command uses Docker heavily: given
# back while it waits for GitHub. Waits up to an hour for another holder.
$script:lockOwner = ''
function Take-Lock([string]$why) {
  if ($env:E2E_LOCK_HELD -eq '1') { Say 'The caller holds the build PC''s lock (E2E_LOCK_HELD=1).'; return }
  if ($script:lockOwner) { return }
  $owner = "tools\release.ps1 $Version, $why (pid $PID)"
  & node (Join-Path $repo 'tools\ci\pc-lock.mjs') take --owner $owner --parent-pid $PID --wait-min 60
  if ($LASTEXITCODE -ne 0) { Stop-Release 'The build PC''s lock stayed taken for an hour.' 'Another heavy run is using this PC. Run this again when it has finished.' }
  $script:lockOwner = $owner
  Passed "Took the build PC's lock ($why)"
}
function Drop-Lock {
  if (-not $script:lockOwner) { return }
  & node (Join-Path $repo 'tools\ci\pc-lock.mjs') give --if-owner $script:lockOwner | Out-Null
  $script:lockOwner = ''
}

# --- the private folder -----------------------------------------------------------

# The folder that holds the release's private files, which no repo holds:
#   .dev\cosign.key, .dev\cosign.password.dpapi   the signing key and its
#                                                 password (tools\signing-setup.ps1)
#   secrets.txt, .dev\tmdb.key                    keys the secret scan looks for
# Named by -PrivateDir, else the environment variable STAYARR_PRIVATE_DIR,
# else the first line of .dev\private-dir.txt in the main checkout (git-ignored).
function Resolve-PrivateDir([string]$given, [string]$mainRoot) {
  $from = '-PrivateDir'
  $dir = $given
  if (-not $dir -and $env:STAYARR_PRIVATE_DIR) { $dir = $env:STAYARR_PRIVATE_DIR; $from = 'STAYARR_PRIVATE_DIR' }
  $note = Join-Path $mainRoot '.dev\private-dir.txt'
  if (-not $dir -and (Test-Path -LiteralPath $note)) {
    $dir = "$(@(Get-Content -LiteralPath $note | Where-Object { $_.Trim() -and -not $_.TrimStart().StartsWith('#') })[0])".Trim()
    $from = '.dev\private-dir.txt'
  }
  if (-not $dir) {
    Stop-Release 'This PC hasn''t said where the release''s private files are (the signing key, and the keys the secret scan looks for).' `
      "Pass -PrivateDir <folder>, set STAYARR_PRIVATE_DIR, or write the folder on the first line of $note. See docs\releasing.md, ""What the release PC needs""."
  }
  if (-not (Test-Path -LiteralPath $dir -PathType Container)) { Stop-Release "The private folder ($from) doesn't exist: $dir" 'Check the path, then run this again.' }
  return (Resolve-Path -LiteralPath $dir).Path
}

# --- a test install's API ------------------------------------------------------------

# A throwaway password for the test installs' owner account. It exists only
# in this process and in containers this command removes.
$script:testPassword = 'release test ' + [guid]::NewGuid().ToString('N')
function New-Api([int]$port) {
  return [pscustomobject]@{ Base = "http://127.0.0.1:$port"; Session = (New-Object Microsoft.PowerShell.Commands.WebRequestSession) }
}
function Invoke-Api($api, [string]$method, [string]$path, $body = $null) {
  $p = @{ Method = $method; Uri = ($api.Base + $path); WebSession = $api.Session; UseBasicParsing = $true; TimeoutSec = 60
    Headers = @{ Origin = $api.Base } }
  if ($null -ne $body) { $p.Body = ($body | ConvertTo-Json -Depth 6); $p.ContentType = 'application/json' }
  return Invoke-RestMethod @p
}
function New-Owner($api) {
  $null = Invoke-Api $api 'POST' '/api/v1/setup/owner' @{ displayName = 'Release Test'; username = 'releasetest'; email = 'release@test.invalid'; password = $script:testPassword }
}
function Enter-Owner($api) {
  $null = Invoke-Api $api 'POST' '/api/v1/auth/login' @{ username = 'releasetest'; password = $script:testPassword }
}
function Wait-Healthy([string]$container, [int]$seconds = 150) {
  $status = ''
  for ($i = 0; $i -lt ($seconds / 3); $i++) {
    $status = Quiet { docker inspect -f '{{.State.Health.Status}}' $container }
    if ($status -eq 'healthy' -or $status -eq 'unhealthy') { break }
    Start-Sleep -Seconds 3
  }
  return "$status"
}
function Error-Lines([string]$container) {
  $logs = Quiet { docker logs $container 2>&1 }
  return @($logs | Where-Object { "$_" -match '"level":"ERROR"|level=ERROR' }).Count
}

# --- the secret scan ---------------------------------------------------------------

# The keys in the private folder's secrets files, as search strings. Never
# printed, logged or passed on a command line.
function Get-SecretStrings([string]$root) {
  $found = New-Object System.Collections.Generic.List[object]
  foreach ($rel in @('secrets.txt', '.dev\tmdb.key')) {
    $file = Join-Path $root $rel
    if (-not (Test-Path $file)) { continue }
    $n = 0
    foreach ($line in [IO.File]::ReadAllLines($file)) {
      if ($line.TrimStart().StartsWith('#')) { continue }
      foreach ($token in ($line -split '[\s"''=,;]+')) {
        $t = $token.Trim(':')
        if ($t.Length -ge 16) { $n++; $found.Add([pscustomobject]@{ File = $rel; Number = $n; Value = $t }) }
      }
    }
  }
  return $found
}
# Returns "secrets.txt key 2 in commit abc1234" for each hit; values never leave this function.
function Find-SecretsInCommits([string]$range, $secrets, [string]$scratch) {
  $dump = Join-Path $scratch 'commits.patch'
  # Every commit's message and patch; a merge is shown against its first parent.
  $null = Quiet { git -C $repo log -p --diff-merges=first-parent --no-color --format='commit %H%n%B' "--output=$dump" $range }
  if (-not (Test-Path $dump)) { Stop-Release "Couldn't read the commits in $range for the secret scan." }
  $expected = [int](Git-Out rev-list --count $range)
  $hits = New-Object System.Collections.Generic.List[string]
  $commit = ''
  $script:scannedCommits = 0
  foreach ($line in [IO.File]::ReadLines($dump)) {
    if ($line.StartsWith('commit ') -and $line.Length -eq 47) { $commit = $line.Substring(7, 7); $script:scannedCommits++; continue }
    foreach ($s in $secrets) {
      if ($line.Contains($s.Value)) {
        $hit = "$($s.File) key $($s.Number) in commit $commit"
        if (-not $hits.Contains($hit)) { $hits.Add($hit) }
      }
    }
  }
  Remove-Item -Force $dump
  # The scan only means something if it read every commit.
  if ($expected -lt 1 -or $script:scannedCommits -ne $expected) {
    Stop-Release "The secret scan read $($script:scannedCommits) of the $expected commits in $range." 'It must read them all. Nothing was tagged.'
  }
  return $hits
}
