# The release's small helpers, shared by the release command on the release
# PC (tools\release.ps1, Windows PowerShell 5.1) and the release's work on
# GitHub's runners (tools/release/build.ps1, pwsh on Linux): printing, checks,
# git, running programs, the private folder and the secret scan. They use
# the caller's own variables ($repo, $created). Paths are written with
# forward slashes: Windows takes them, Linux needs them.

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

# --- git and other programs ------------------------------------------------------

# Windows PowerShell 5.1 turns a program's redirected stderr into errors,
# which $ErrorActionPreference = 'Stop' makes fatal even when the program
# succeeded. Every program is run through one of these, and its exit code
# ($LASTEXITCODE) says how it went.
#
# Quiet: its output is returned, its stderr dropped (git, gh and docker chat there).
function Quiet([scriptblock]$command) { $ErrorActionPreference = 'Continue'; & $command 2>$null }
# Invoke-Shown: its output and stderr shown as they come; returns its exit code.
function Invoke-Shown([scriptblock]$command) {
  $ErrorActionPreference = 'Continue'
  & $command 2>&1 | ForEach-Object { Write-Host "$_" }
  return $LASTEXITCODE
}
function Git-Out {
  $a = $args
  $out = Quiet { git -C $repo @a }
  return ((@($out) | ForEach-Object { "$_" }) -join "`n").Trim()
}
# A file as a commit holds it, byte for byte ($null when there is none).
# Not through PowerShell's pipeline: Windows PowerShell decodes a program's
# output with the console's code page (850 on a European PC), so a UTF-8
# "e acute" in the release notes came out as two other letters.
function Read-GitBlob([string]$commit, [string]$path) {
  $psi = New-Object Diagnostics.ProcessStartInfo 'git'
  $psi.WorkingDirectory = $repo
  $psi.Arguments = "cat-file blob ${commit}:$path"
  $psi.UseShellExecute = $false
  $psi.RedirectStandardOutput = $true
  $psi.RedirectStandardError = $true
  $p = [Diagnostics.Process]::Start($psi)
  $bytes = New-Object IO.MemoryStream
  $errors = $p.StandardError.ReadToEndAsync()
  $p.StandardOutput.BaseStream.CopyTo($bytes)
  $p.WaitForExit()
  $null = $errors.Result
  if ($p.ExitCode -ne 0) { return $null }
  return , $bytes.ToArray()
}
# The same file as text, read as the UTF-8 it is ('' when there is none).
function Read-GitText([string]$commit, [string]$path) {
  $b = Read-GitBlob $commit $path
  if ($null -eq $b) { return '' }
  return (New-Object Text.UTF8Encoding $false).GetString($b)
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
# This PowerShell, to run a script in a process of its own: Windows
# PowerShell on the release PC, pwsh on GitHub's runners.
$script:PowerShellExe = if ($PSVersionTable.PSEdition -eq 'Core') { (Get-Process -Id $PID).Path } else { 'powershell.exe' }
# Runs a PowerShell script in a process of its own; returns its exit code and output.
# -NonInteractive: any question (Read-Host) fails the run instead of waiting.
function Run-Script([string]$file, [string[]]$arguments, [switch]$NonInteractive) {
  $ErrorActionPreference = 'Continue'
  $ps = @('-NoProfile', '-ExecutionPolicy', 'Bypass')
  if ($NonInteractive) { $ps += '-NonInteractive' }
  $out = & $script:PowerShellExe @ps -File $file @arguments 2>&1 | ForEach-Object { "$_" }
  return [pscustomobject]@{ Code = $LASTEXITCODE; Text = ($out -join "`n") }
}

# --- the private folder (the release PC) -------------------------------------------

# The folder that holds the release's private files, which no repo holds:
#   .dev\cosign.key, .dev\cosign.password.dpapi   the signing key and its
#                                                 password (tools\signing-setup.ps1)
#   secrets.txt, .dev\tmdb.key                    keys the secret scan looks for
#   .dev\owner-details.txt                        the privacy check's details
#                                                 (or in the main checkout)
# Named by -PrivateDir, else the environment variable STAYARR_PRIVATE_DIR,
# else the first line of .dev\private-dir.txt in the main checkout (git-ignored).
function Resolve-PrivateDir([string]$given, [string]$mainRoot) {
  $from = '-PrivateDir'
  $dir = $given
  if (-not $dir -and $env:STAYARR_PRIVATE_DIR) { $dir = $env:STAYARR_PRIVATE_DIR; $from = 'STAYARR_PRIVATE_DIR' }
  $note = Join-Path $mainRoot '.dev/private-dir.txt'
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

# --- the secret scan (the release PC) -----------------------------------------------

# The keys in the private folder's secrets files, as search strings. Never
# printed, logged or passed on a command line.
function Get-SecretStrings([string]$root) {
  $found = New-Object System.Collections.Generic.List[object]
  foreach ($rel in @('secrets.txt', '.dev/tmdb.key')) {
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
