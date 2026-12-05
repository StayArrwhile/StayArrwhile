# What the release command asks GitHub (tools\release.ps1 dot-sources this,
# after common.ps1 and tools\security\signing.ps1): CI's verdicts on the
# release commit, the Nightly's security findings, the Images run on the tag,
# the published image's digest and signature, and the previous release's
# bundle. Everything goes through gh (signed in as a maintainer) and docker.

$script:GhRepo = 'StayArrwhile/StayArrwhile'
$script:ImageRepos = [ordered]@{ hub = 'docker.io/stayarrwhile/stayarrwhile'; ghcr = 'ghcr.io/stayarrwhile/stayarrwhile' }
# The jobs whose verdicts a release needs (.github/workflows/ci.yml, nightly.yml, images.yml).
# Full's base image too, so Full's verdict stands for parts that ran: a
# documentation-only commit's Full passes with its base and parts skipped,
# and that must never stand in for a release commit's (every "Full, ..."
# part must have passed as well).
$script:CiJobs = @("Quick (GitHub's runners)", 'Full (in parts)', 'Full, the base image')
$script:NightlyJob = 'Nightly (everything)'
$script:ImagesJob = 'Images'

# gh's JSON output, parsed; $null when gh fails or prints nothing.
function Gh-Json([string[]]$ghArgs) {
  $ErrorActionPreference = 'Continue'
  $out = & gh @ghArgs 2>$null
  if ($LASTEXITCODE -ne 0) { return $null }
  $text = (@($out) -join "`n").Trim()
  if (-not $text) { return $null }
  return ($text | ConvertFrom-Json)
}

# A workflow's runs on a commit, newest first (optionally one event's, on one branch).
function Get-Runs([string]$workflow, [string]$sha, [string]$event = '', [string]$branch = '') {
  $a = @('run', 'list', '-R', $script:GhRepo, '--workflow', $workflow, '--commit', $sha, '--limit', '20',
    '--json', 'databaseId,status,conclusion,event,createdAt,url,headBranch')
  if ($event) { $a += @('--event', $event) }
  if ($branch) { $a += @('--branch', $branch) }
  # The branch again, here: what main's verdict is mustn't hang on gh's filter alone.
  return @(Gh-Json $a | Where-Object { $_ -and (-not $branch -or $_.headBranch -eq $branch) })
}
# A run as its latest attempt is (a re-run of failed jobs is the same run, a later attempt).
function Get-Run([long]$id) { return (Gh-Json @('run', 'view', "$id", '-R', $script:GhRepo, '--json', 'status,conclusion,url,jobs,attempt')) }
# A job's conclusion in a run ('' when the run has no such job).
function Get-JobConclusion($run, [string]$name) {
  $job = @($run.jobs | Where-Object { $_.name -eq $name }) | Select-Object -First 1
  if ($job) { return "$($job.conclusion)" }
  return ''
}

# Waits for a run to finish, saying so every five minutes; returns it.
function Wait-Run([long]$id, [string]$what) {
  $start = Get-Date
  $said = $start
  Say "Waiting for $what to finish (run $id)."
  while ($true) {
    $run = Get-Run $id
    if ($run -and $run.status -eq 'completed') { return $run }
    if (((Get-Date) - $said).TotalMinutes -ge 5) {
      Say ("  still running after {0:N0} minutes: {1}" -f ((Get-Date) - $start).TotalMinutes, $run.url)
      $said = Get-Date
    }
    Start-Sleep -Seconds 60
  }
}

# CI's own run on the release commit, the push to main: Quick and Full (in
# parts) both passed. Waits while it runs. Returns '' when green, else why
# not. Only main's run counts: a work branch pushed at the same commit runs
# Quick alone (Full is "not run here"), and must not make the release refuse.
function Get-CiVerdict([string]$sha, [switch]$NoWait) {
  $runs = @(Get-Runs 'ci.yml' $sha 'push' 'main')
  if (-not $runs.Count) { return "CI hasn't run on $($sha.Substring(0,7)) as a push to main (GitHub runs it when the commit lands on main)." }
  $run = $runs[0]
  if ($run.status -ne 'completed') {
    if ($NoWait) { return "CI is still running on $($sha.Substring(0,7)): $($run.url)" }
    $null = Wait-Run $run.databaseId 'CI'
  }
  $run = Get-Run $run.databaseId
  $bad = @($script:CiJobs | Where-Object { (Get-JobConclusion $run $_) -ne 'success' })
  $bad += @($run.jobs | Where-Object { "$($_.name)" -like 'Full, *' -and "$($_.conclusion)" -ne 'success' -and $script:CiJobs -notcontains "$($_.name)" } | ForEach-Object { "$($_.name)" })
  if ($run.conclusion -ne 'success' -or $bad.Count) {
    return "CI on $($sha.Substring(0,7)) didn't pass ($($run.conclusion); not passed: $(if ($bad.Count) { $bad -join ', ' } else { 'none' })): $($run.url)"
  }
  Passed "CI passed $($sha.Substring(0,7)): Quick, and Full with its base image and every part ($($run.url))"
  return ''
}

# Whether a Nightly run's stress shards (nightly.yml's "Stress, ..." jobs)
# all passed: there must be some, and none skipped, failed or cancelled.
function Test-NightlyStress($run) {
  $stress = @($run.jobs | Where-Object { "$($_.name)" -like 'Stress, *' })
  return ($stress.Count -gt 0 -and @($stress | Where-Object { "$($_.conclusion)" -ne 'success' }).Count -eq 0)
}

# The Nightly that ran everything on the release commit and passed, its
# stress run included. Waits for one that is running; with -Dispatch, starts
# one on main when there is none and waits for it. Returns @{ RunId; Why }
# (RunId 0 when not green).
function Get-NightlyVerdict([string]$sha, [switch]$Dispatch, [switch]$NoWait) {
  $noStress = $null
  for ($round = 0; $round -lt 2; $round++) {
    $runs = @(Get-Runs 'nightly.yml' $sha)
    foreach ($r in $runs) {
      if ($r.status -ne 'completed' -or $r.conclusion -ne 'success') { continue }
      $run = Get-Run $r.databaseId
      # A run that found the commit already green skips its parts: the one that ran them counts.
      if ((Get-JobConclusion $run $script:NightlyJob) -ne 'success') { continue }
      # And it counts only with its stress run: a run started with "stress" off checked the parts alone.
      if (-not (Test-NightlyStress $run)) { $noStress = $run; continue }
      Passed "The Nightly ran everything on $($sha.Substring(0,7)), its stress run included, and passed ($($run.url))"
      return [pscustomobject]@{ RunId = [long]$r.databaseId; Why = '' }
    }
    $running = @($runs | Where-Object { $_.status -ne 'completed' }) | Select-Object -First 1
    if ($running) {
      if ($NoWait) { return [pscustomobject]@{ RunId = 0; Why = "The Nightly is still running on $($sha.Substring(0,7)): $($running.url)" } }
      $done = Wait-Run $running.databaseId 'the Nightly'
      if ($done.conclusion -ne 'success') { return [pscustomobject]@{ RunId = 0; Why = "The Nightly failed on $($sha.Substring(0,7)): $($done.url)" } }
      continue
    }
    $failed = @($runs | Where-Object { $_.conclusion -and $_.conclusion -ne 'success' -and $_.conclusion -ne 'cancelled' }) | Select-Object -First 1
    if ($failed) { return [pscustomobject]@{ RunId = 0; Why = "The Nightly failed on $($sha.Substring(0,7)): $($failed.url). Fix the cause; a release needs it green on its exact commit." } }
    if (-not $Dispatch -or $round -gt 0) { break }
    # None yet: start one on main (which is this commit), with the stress run, and wait for it.
    Say "No Nightly has run everything on $($sha.Substring(0,7)) yet: starting one on main (about an hour)."
    $null = Quiet { gh workflow run nightly.yml -R $script:GhRepo --ref main -f stress=true -f again=true }
    if ($LASTEXITCODE -ne 0) { return [pscustomobject]@{ RunId = 0; Why = "Couldn't start the Nightly (gh workflow run nightly.yml --ref main). Is the workflow enabled?" } }
    $found = $null
    for ($i = 0; $i -lt 20 -and -not $found; $i++) {
      Start-Sleep -Seconds 15
      $found = @(Get-Runs 'nightly.yml' $sha 'workflow_dispatch' | Where-Object { $_.status -ne 'completed' }) | Select-Object -First 1
    }
    if (-not $found) { return [pscustomobject]@{ RunId = 0; Why = 'The Nightly was started, but its run never showed up on this commit.' } }
    $done = Wait-Run $found.databaseId 'the Nightly'
    if ($done.conclusion -ne 'success') { return [pscustomobject]@{ RunId = 0; Why = "The Nightly failed on $($sha.Substring(0,7)): $($done.url)" } }
  }
  if ($noStress) { return [pscustomobject]@{ RunId = 0; Why = "The Nightly passed $($sha.Substring(0,7)) without its stress run ($($noStress.url)), which a release needs (gh workflow run nightly.yml --ref main -f again=true starts a whole one)." } }
  return [pscustomobject]@{ RunId = 0; Why = "No Nightly has passed $($sha.Substring(0,7)) (gh workflow run nightly.yml --ref main starts one)." }
}

# The code scans the green Nightly kept (its security part), for the report.
function Save-NightlyScans([long]$runId, [string]$sha, [string]$dir) {
  New-Item -ItemType Directory -Force -Path $dir | Out-Null
  $null = Quiet { gh run download $runId -R $script:GhRepo -n "security-$sha" -D $dir }
  return ($LASTEXITCODE -eq 0)
}

# The Images run the tag started (its own run, the tag push): waits for it to
# appear and finish. Its latest attempt counts, so after "Re-run failed jobs"
# on it, running the release again picks up that re-run's result. Only that
# run will do: its signature names images.yml at this tag, which the release
# checks; a run started by hand is main's.
function Wait-ImagesRun([string]$sha, [string]$tag) {
  $found = $null
  for ($i = 0; $i -lt 40 -and -not $found; $i++) {
    $found = @(Get-Runs 'images.yml' $sha 'push') | Select-Object -First 1
    if (-not $found) { Start-Sleep -Seconds 15 }
  }
  if (-not $found) { Stop-Release "The tag $tag was pushed, but no Images run started for it in 10 minutes." 'Check Actions, Images on GitHub: is the workflow enabled, and is PUBLISH_IMAGES true? A tag push that started no run can''t be started again: release the next patch.' }
  $run = Get-Run $found.databaseId
  if ($run.status -ne 'completed') { $run = Wait-Run $found.databaseId 'Images (both registries, both platforms; arm64 runs under emulation, so about an hour)' }
  $run = Get-Run $found.databaseId
  $publish = Get-JobConclusion $run $script:ImagesJob
  if ($run.conclusion -ne 'success' -or $publish -ne 'success') {
    Stop-Release "Images didn't publish $tag ($($run.conclusion), the publish job $publish, attempt $($run.attempt)): $($run.url)" `
      ("Read its log. The tag stays. If the cause was passing (a registry or the network), open that run and use Re-run failed jobs (Re-run all jobs if the publish job was skipped): " +
      "the same run keeps the tag's identity, which the signature check needs (Run workflow by hand is main's, and won't do). " +
      'When it has passed, run this command again: it picks up from the tag. If the cause is in the tagged code itself, a re-run can''t fix it: release the next patch.')
  }
  Passed "Images published $tag ($($run.url), attempt $($run.attempt))"
}

# Whether $Remote has the tag on this commit: 'yes', 'no', 'other' (on another
# commit), or 'unknown' when it can't be asked (three tries).
function Get-RemoteTagState([string]$tag, [string]$sha) {
  for ($i = 0; $i -lt 3; $i++) {
    if ($i) { Start-Sleep -Seconds 5 }
    $out = Quiet { git -C $repo ls-remote --tags $Remote "refs/tags/$tag" "refs/tags/$tag^{}" }
    if ($LASTEXITCODE -ne 0) { continue }
    $refs = @{}
    foreach ($l in @($out | Where-Object { "$_".Trim() })) { $p = "$l".Trim() -split '\s+'; $refs[$p[1]] = $p[0] }
    if (-not $refs.Count) { return 'no' }
    # An annotated tag's commit is its peeled line (^{}); a lightweight one names the commit itself.
    $commit = if ($refs.ContainsKey("refs/tags/$tag^{}")) { $refs["refs/tags/$tag^{}"] } else { $refs["refs/tags/$tag"] }
    if ($commit -eq $sha) { return 'yes' }
    return 'other'
  }
  return 'unknown'
}

# Runs a docker command as anyone would: with an empty Docker config of its
# own, so no login on this PC (docker login, Docker Desktop's credential
# store) lends it a read a stranger wouldn't get. Its output; stderr dropped.
function Invoke-Anonymous([scriptblock]$command) {
  $empty = Join-Path ([IO.Path]::GetTempPath()) ('stayarr-anon-' + [guid]::NewGuid().ToString('N'))
  New-Item -ItemType Directory -Path $empty | Out-Null
  $saved = $env:DOCKER_CONFIG
  try {
    $env:DOCKER_CONFIG = $empty
    return (Quiet $command)
  } finally {
    $env:DOCKER_CONFIG = $saved
    Remove-Item -Recurse -Force -LiteralPath $empty -ErrorAction SilentlyContinue
  }
}
# A reference's manifest list digest, read from its registry as anyone ('' if it can't be read).
function Get-ImageDigest([string]$ref) {
  $json = Invoke-Anonymous { docker buildx imagetools inspect --format '{{json .Manifest}}' $ref }
  try { return "$((("$json" | ConvertFrom-Json)).digest)" } catch { return '' }
}
# The commit an image says it was built from (its amd64 revision label), read as anyone.
function Get-ImageRevision([string]$ref) {
  $json = Invoke-Anonymous { docker buildx imagetools inspect --format '{{json (index .Image "linux/amd64").Config.Labels}}' $ref }
  try { return "$((("$json" | ConvertFrom-Json)).'org.opencontainers.image.revision')" } catch { return '' }
}
# Checks a published image's keyless signature: made by images.yml, at this tag.
function Test-KeylessImage([string]$refAtDigest, [string]$tag) {
  $identity = '^https://github\.com/StayArrwhile/StayArrwhile/\.github/workflows/images\.yml@refs/tags/' + [regex]::Escape($tag) + '$'
  $ErrorActionPreference = 'Continue'
  $null = & docker run --rm $script:CosignImage verify $refAtDigest --certificate-identity-regexp $identity --certificate-oidc-issuer https://token.actions.githubusercontent.com 2>&1
  return ($LASTEXITCODE -eq 0)
}
# The command anyone runs to check the image (printed at the end).
# images.yml on main or on a release's tag, as tools/ci/publish-images.mjs's
# KEYLESS_IDENTITY (tools/ci/release-tools.test.mjs keeps them the same).
$script:KeylessIdentity = '^https://github\.com/StayArrwhile/StayArrwhile/\.github/workflows/images\.yml@refs/(heads/main|tags/v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z][0-9A-Za-z.-]*)?)$'
function Get-KeylessVerifyLine([string]$ref) {
  return "cosign verify $ref --certificate-identity-regexp '" + $script:KeylessIdentity + "' --certificate-oidc-issuer https://token.actions.githubusercontent.com"
}

# The previous release's bundle, from its GitHub release, checked against its
# signed checksums with deploy\cosign.pub. Returns the zip's path.
function Get-PreviousBundle([string]$previous, [string]$dir) {
  New-Item -ItemType Directory -Force -Path $dir | Out-Null
  $zip = "stayarrwhile-$previous-windows-amd64.zip"
  $sums = "stayarrwhile-$previous-windows-amd64-SHA256SUMS.txt"
  $null = Quiet { gh release download $previous -R $script:GhRepo -D $dir -p $zip -p $sums -p "$sums.sigstore.json" }
  foreach ($f in @($zip, $sums, "$sums.sigstore.json")) {
    if (-not (Test-Path -LiteralPath (Join-Path $dir $f))) { Stop-Release "Couldn't download $f from the $previous release." 'Pass -PreviousBundle with the zip, or check the release on GitHub.' }
  }
  $pub = Join-Path $repo 'deploy\cosign.pub'
  Check (Test-ReleaseSignature -File (Join-Path $dir $sums) -Bundle (Join-Path $dir "$sums.sigstore.json") -PublicKey $pub) "The $previous release's checksums are signed with deploy\cosign.pub"
  $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $dir $zip)).Hash.ToLower()
  $line = @([IO.File]::ReadAllLines((Join-Path $dir $sums)) | Where-Object { $_ -match "^$hash\s+$([regex]::Escape($zip))$" })
  Check ($line.Count -eq 1) "The downloaded $zip matches its signed checksum"
  return (Join-Path $dir $zip)
}

# gh's arguments for the draft pre-release (the owner publishes it).
function Get-DraftArgs([string]$tag, [string]$notes, [string[]]$assets) {
  return @('release', 'create', $tag, '-R', $script:GhRepo, '--draft', '--prerelease', '--verify-tag',
    '--title', "StayArrwhile $tag - [Alpha]", '--notes-file', $notes) + $assets
}
