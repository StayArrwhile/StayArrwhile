# What the release asks GitHub and the registries (dot-sourced after
# common.ps1 by tools\release.ps1 on the release PC, and by
# tools/release/build.ps1 on GitHub's runners): CI's verdicts on the release
# commit, the Images run on the tag, the Release workflow's runs and their
# files, whether the tag landed, the published image's digest read as anyone
# would read it, the previous release's bundle, and the draft. Everything
# goes through gh (signed in as a maintainer, or the run's token) and HTTPS:
# nothing here needs Docker, except checking the previous release's signed
# checksums on the runner (tools/security/signing.ps1).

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
# The Release workflow (.github/workflows/release.yml): its runs are named
# "Release <version>, <stage>", and each stage's job by the stage.
$script:ReleaseJobs = @{ candidate = 'Candidate'; assets = 'Assets' }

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
    '--json', 'databaseId,status,conclusion,event,createdAt,url,headBranch,displayTitle')
  if ($event) { $a += @('--event', $event) }
  if ($branch) { $a += @('--branch', $branch) }
  # The branch again, here: what main's verdict is mustn't hang on gh's filter alone.
  return @(Gh-Json $a | Where-Object { $_ -and (-not $branch -or $_.headBranch -eq $branch) })
}
# A run as its latest attempt is (a re-run of failed jobs is the same run, a later attempt).
function Get-Run([long]$id) { return (Gh-Json @('run', 'view', "$id", '-R', $script:GhRepo, '--json', 'status,conclusion,url,jobs,attempt,headSha')) }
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
# A commit that is documentation only by its own run (Get-DocsOnlyCiVerdict)
# takes Full's verdict from the newest commit before it that ran Full.
function Get-CiVerdict([string]$sha, [switch]$NoWait) {
  $runs = @(Get-Runs 'ci.yml' $sha 'push' 'main')
  if (-not $runs.Count) { return "CI hasn't run on $($sha.Substring(0,7)) as a push to main (GitHub runs it when the commit lands on main)." }
  $got = Get-FinishedCiRun $runs[0] $sha -NoWait:$NoWait
  if ($got.Why) { return $got.Why }
  if (Test-CiDocsOnly $got.Run) { return (Get-DocsOnlyCiVerdict $sha $got.Run -NoWait:$NoWait) }
  $why = Get-CiFullWhy $got.Run $sha
  if ($why) { return $why }
  Passed "CI passed $($sha.Substring(0,7)): Quick, and Full with its base image and every part ($($got.Run.url))"
  return ''
}

# A push run on main as it ends: waits for it, or with -NoWait says it is
# still running. Returns @{ Run; Why }.
function Get-FinishedCiRun($listed, [string]$sha, [switch]$NoWait) {
  if ($listed.status -ne 'completed') {
    if ($NoWait) { return [pscustomobject]@{ Run = $null; Why = "CI is still running on $($sha.Substring(0,7)): $($listed.url)" } }
    $null = Wait-Run $listed.databaseId 'CI'
  }
  return [pscustomobject]@{ Run = (Get-Run $listed.databaseId); Why = '' }
}

# Why a finished CI run doesn't stand for a release ('' when it does): Quick,
# and Full with its base image and every part, all passed.
function Get-CiFullWhy($run, [string]$sha) {
  $bad = @($script:CiJobs | Where-Object { (Get-JobConclusion $run $_) -ne 'success' })
  $bad += @($run.jobs | Where-Object { "$($_.name)" -like 'Full, *' -and "$($_.conclusion)" -ne 'success' -and $script:CiJobs -notcontains "$($_.name)" } | ForEach-Object { "$($_.name)" })
  if ($run.conclusion -ne 'success' -or $bad.Count) {
    return "CI on $($sha.Substring(0,7)) didn't pass ($($run.conclusion); not passed: $(if ($bad.Count) { $bad -join ', ' } else { 'none' })): $($run.url)"
  }
  return ''
}

# Whether a CI run says its change was documentation only, by CI's own
# account: Full's verdict (ci.yml's full-split) ran its "Documentation
# only?" step (which then fails if Quick did, and passes otherwise), so
# Full's base image and parts were skipped on purpose. For any other change
# that step is skipped.
function Test-CiDocsOnly($run) {
  $full = @($run.jobs | Where-Object { "$($_.name)" -eq 'Full (in parts)' }) | Select-Object -First 1
  if (-not $full) { return $false }
  $step = @($full.steps | Where-Object { "$($_.name)" -eq 'Documentation only?' }) | Select-Object -First 1
  return [bool]($step -and @('success', 'failure') -contains "$($step.conclusion)")
}

# How many commits back along main the release looks for one whose CI ran Full.
$script:DocsOnlyWalk = 50

# main's tip is documentation only by its own CI run (a README or ROADMAP
# merge), which skipped Full's base image and parts: its Quick and Full's
# verdict must have passed, and Full's is taken from the newest commit
# before it on main whose push run ran Full, which must have passed with its
# base image and every part. Everything that differs between that commit and
# the tip must be documentation, by CI's own classifier. The Nightly and the
# candidate still run everything on the tip itself.
function Get-DocsOnlyCiVerdict([string]$sha, $tipRun, [switch]$NoWait) {
  $short = $sha.Substring(0, 7)
  $bad = @("Quick (GitHub's runners)", 'Full (in parts)' | Where-Object { (Get-JobConclusion $tipRun $_) -ne 'success' })
  if ($tipRun.conclusion -ne 'success' -or $bad.Count) {
    return "CI on $short didn't pass ($($tipRun.conclusion); not passed: $(if ($bad.Count) { $bad -join ', ' } else { 'none' })): $($tipRun.url)"
  }
  $what = "main's tip, $short, is documentation only, so its CI ran no Full"
  $before = @((Git-Out rev-list --first-parent "--max-count=$($script:DocsOnlyWalk)" "$sha~1") -split "`n" | Where-Object { $_ })
  if (-not $before.Count) { return "${what}, and git names no commit before it here to look for the newest Full in (is main fetched?)." }
  foreach ($c in $before) {
    $listed = @(Get-Runs 'ci.yml' $c 'push' 'main') | Select-Object -First 1
    # gh failing is never taken for "no run" (which would walk past a Full that failed).
    if ($LASTEXITCODE -ne 0) { return "${what}, and gh couldn't list CI's runs on $($c.Substring(0,7)) to find the newest Full before it. Check gh auth status and the network, then run this again." }
    # A commit with no push run of its own came in a push with others (a
    # merge queue's group): the classifier below judges what it changed.
    if (-not $listed) { continue }
    $got = Get-FinishedCiRun $listed $c -NoWait:$NoWait
    if ($got.Why) { return "${what}; $($got.Why)" }
    # Documentation only by its own run, passed or not: the tip's Quick
    # checked the documentation as it is now.
    if (Test-CiDocsOnly $got.Run) { continue }
    $at = $c.Substring(0, 7)
    $why = Get-CiFullWhy $got.Run $c
    if ($why) { return "$what, and the newest commit before it whose CI ran Full didn't pass. $why" }
    $docs = Get-DocsOnlyRangeWhy $c $sha
    if ($docs) { return "$what, and not all that changed since $at, the newest commit before it whose CI ran Full, is documentation: $docs" }
    Passed "CI passed ${short}: documentation only since $at, its own run passed Quick ($($tipRun.url)), and $at's Full passed with its base image and every part ($($got.Run.url))"
    return ''
  }
  return "$what, and none of the $($before.Count) commits before it on main has a CI run that ran Full."
}

# '' when every file that differs between two commits is documentation by
# CI's own classifier, tools/ci/changes.mjs as $base holds it (CI too runs
# the base's copy, so no change judges itself), run with Node; else why not.
function Get-DocsOnlyRangeWhy([string]$base, [string]$head) {
  $classifier = Read-GitBlob $base 'tools/ci/changes.mjs'
  if ($null -eq $classifier) { return "$($base.Substring(0,7)) has no tools/ci/changes.mjs to tell documentation from the rest." }
  if (-not (Get-Command node -CommandType Application -ErrorAction SilentlyContinue)) { return "this PC has no Node to run CI's classifier (tools/ci/changes.mjs) over it. Install Node, then run this again." }
  $dir = Join-Path ([IO.Path]::GetTempPath()) ('stayarr-changes-' + [guid]::NewGuid().ToString('N'))
  New-Item -ItemType Directory -Path $dir | Out-Null
  $savedOutput = $env:GITHUB_OUTPUT
  try {
    $js = Join-Path $dir 'changes.mjs'
    [IO.File]::WriteAllBytes($js, $classifier)
    # Its answer goes where a step's outputs go in CI: docs_only=true or false.
    $env:GITHUB_OUTPUT = Join-Path $dir 'output'
    Push-Location -LiteralPath $repo
    try { $said = @(Quiet { node $js --event push --base $base --head $head }) } finally { Pop-Location }
    $answer = if (Test-Path -LiteralPath $env:GITHUB_OUTPUT) { [IO.File]::ReadAllText($env:GITHUB_OUTPUT) } else { '' }
    if ($answer -match '(?m)^docs_only=true\s*$') { return '' }
    $why = @($said | ForEach-Object { "$_" } | Where-Object { $_ -like 'changes: *' -and $_ -notlike 'changes: * changed (git diff *' }) | Select-Object -Last 1
    if (-not $why) { return "CI's classifier (tools/ci/changes.mjs) gave no answer." }
    return (($why -replace '^changes:\s*', '') -replace ', so everything runs\s*$', '') + '.'
  } finally {
    $env:GITHUB_OUTPUT = $savedOutput
    Remove-Item -Recurse -Force -LiteralPath $dir -ErrorAction SilentlyContinue
  }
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
# (RunId 0 when not green). Its security part's findings (the
# security-<commit> artifact) feed the release's security report.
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

# The Images run the tag started (its own run, the tag push): waits for it to
# appear and finish. Its latest attempt counts, so after "Re-run failed jobs"
# on it, running the release again picks up that re-run's result. Only that
# run will do: its signature names images.yml at this tag, which the
# release's assets run checks; a run started by hand is main's.
function Wait-ImagesRun([string]$sha, [string]$tag) {
  $found = $null
  for ($i = 0; $i -lt 40 -and -not $found; $i++) {
    # The run of this tag's push: another tag pushed at the same commit has its own.
    $found = @(Get-Runs 'images.yml' $sha 'push' $tag) | Select-Object -First 1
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

# --- the Release workflow (.github/workflows/release.yml) ----------------------------

# A Release run's name, as release.yml's run-name writes it: the version, the
# stage and the inputs it ran with, so a run started with other inputs (by
# hand, by mistake) is never taken for this one.
function Get-ReleaseRunTitle([string]$version, [string]$stage, [hashtable]$inputs = @{}) {
  $nightly = if ($inputs.nightly_run) { $inputs.nightly_run } else { 'none' }
  $previous = if ($inputs.previous) { $inputs.previous } else { 'default' }
  return "Release $version, $stage (nightly $nightly, previous $previous)"
}

# A stage's runs of the Release workflow on this commit and ref, newest first:
# those named $title, or with none given, any run of the version's stage.
function Get-ReleaseRuns([string]$sha, [string]$ref, [string]$version, [string]$stage, [string]$title = '') {
  $prefix = "Release $version, $stage ("
  return @(Get-Runs 'release.yml' $sha 'workflow_dispatch' | Where-Object {
      $_.headBranch -eq $ref -and $(if ($title) { $_.displayTitle -eq $title } else { "$($_.displayTitle)".StartsWith($prefix) })
    })
}

# The Release workflow's $stage for $version on this commit, run on $ref
# (main for the candidate, the tag for the assets, a branch for a
# rehearsal): a run that passed is used again; one that is running is waited
# for; with none, one is started (gh workflow run) and waited for. Only a
# run with these inputs counts (its name says them): one started by hand
# with others is never used. A failed one stops the release with its link:
# its latest attempt counts, so after "Re-run failed jobs" on it, running
# the release again picks the re-run up; a cancelled one is started afresh
# (cancel a failed run to have the next release command start a new one).
# $failFix: what to do about a failure in the code, for the stop message.
# Returns the run's id.
function Invoke-ReleaseRun([string]$sha, [string]$ref, [string]$version, [string]$stage, [hashtable]$inputs = @{}, [string]$failFix = '') {
  $job = if ($stage -eq 'rehearsal') { $script:ReleaseJobs.assets } else { $script:ReleaseJobs[$stage] }
  $title = Get-ReleaseRunTitle $version $stage $inputs
  $run = @(Get-ReleaseRuns $sha $ref $version $stage $title) | Select-Object -First 1
  if ($run -and $run.status -eq 'completed' -and $run.conclusion -eq 'cancelled') { $run = $null }
  if (-not $run) {
    $a = @('workflow', 'run', 'release.yml', '-R', $script:GhRepo, '--ref', $ref, '-f', "version=$version", '-f', "stage=$stage")
    foreach ($k in ($inputs.Keys | Sort-Object)) { $a += @('-f', "$k=$($inputs[$k])") }
    $null = Quiet { gh @a }
    if ($LASTEXITCODE -ne 0) { Stop-Release "Couldn't start the Release workflow ($stage) on $ref." 'Is .github/workflows/release.yml on main, and the workflow enabled (Actions, Release)?' }
    Say "Started the Release workflow's $stage on $ref."
    for ($i = 0; $i -lt 40 -and -not $run; $i++) {
      Start-Sleep -Seconds 15
      $run = @(Get-ReleaseRuns $sha $ref $version $stage $title | Where-Object { $_.status -ne 'completed' }) | Select-Object -First 1
    }
    if (-not $run) { Stop-Release "The Release workflow's $stage was started on $ref, but its run never showed up on $($sha.Substring(0,7))." "Look in Actions, Release: if $ref has moved past $($sha.Substring(0,7)), the run built another commit." }
  }
  $done = Get-Run $run.databaseId
  if ($done.status -ne 'completed') { $done = Wait-Run $run.databaseId "the Release workflow's $stage" }
  if ($done.headSha -and $done.headSha -ne $sha) { Stop-Release "The Release workflow's $stage ran on $($done.headSha.Substring(0,7)), not $($sha.Substring(0,7)): $($done.url)" }
  if ($done.conclusion -ne 'success' -or (Get-JobConclusion $done $job) -ne 'success') {
    Stop-Release "The Release workflow's $stage didn't pass (the run: $($done.conclusion); its $job job: $(Get-JobConclusion $done $job); attempt $($done.attempt)): $($done.url)" `
      ("Read its log; its last step says what stopped it. $failFix " +
      'If the cause was outside the code (GitHub, a registry, the network), use Re-run failed jobs on that run, then run this command again: it reads the run''s latest attempt.')
  }
  Passed "The Release workflow's $stage passed on $($sha.Substring(0,7)) ($($done.url), attempt $($done.attempt))"
  return [long]$run.databaseId
}

# A run of the Release workflow's $stage for $version on this commit and ref
# that passed, its stage's job included, whatever inputs it ran with: its
# id, or 0 when there is none. Nothing is started.
function Get-PassedReleaseRun([string]$sha, [string]$ref, [string]$version, [string]$stage) {
  $job = if ($stage -eq 'rehearsal') { $script:ReleaseJobs.assets } else { $script:ReleaseJobs[$stage] }
  foreach ($r in @(Get-ReleaseRuns $sha $ref $version $stage | Where-Object { $_.status -eq 'completed' -and $_.conclusion -eq 'success' })) {
    $run = Get-Run $r.databaseId
    if ($run -and $run.conclusion -eq 'success' -and (Get-JobConclusion $run $job) -eq 'success' -and $run.headSha -eq $sha) { return [long]$r.databaseId }
  }
  return [long]0
}

# A run's artifact, downloaded into $dir (made empty first). Stops when it isn't there.
function Save-RunArtifact([long]$runId, [string]$name, [string]$dir) {
  if (Test-Path -LiteralPath $dir) { Remove-Item -Recurse -Force -LiteralPath $dir }
  New-Item -ItemType Directory -Force -Path $dir | Out-Null
  $null = Quiet { gh run download $runId -R $script:GhRepo -n $name -D $dir }
  if ($LASTEXITCODE -ne 0 -or -not (Get-ChildItem -LiteralPath $dir -Force)) {
    Stop-Release "Couldn't download $name from run $runId." 'An artifact is kept for 30 days: if it has expired, run the stage again (Actions, Release, Run workflow).'
  }
  Passed "Downloaded $name from run $runId"
}

# --- the tag, and the published image -------------------------------------------------

# The tag on $Remote: @{ State = 'yes' (Commit: the commit it names), 'no',
# or 'unknown' when it can't be asked (three tries) }.
function Get-RemoteTag([string]$tag) {
  for ($i = 0; $i -lt 3; $i++) {
    if ($i) { Start-Sleep -Seconds 5 }
    $out = Quiet { git -C $repo ls-remote --tags $Remote "refs/tags/$tag" "refs/tags/$tag^{}" }
    if ($LASTEXITCODE -ne 0) { continue }
    $refs = @{}
    foreach ($l in @($out | Where-Object { "$_".Trim() })) { $p = "$l".Trim() -split '\s+'; $refs[$p[1]] = $p[0] }
    if (-not $refs.Count) { return [pscustomobject]@{ State = 'no'; Commit = '' } }
    # An annotated tag's commit is its peeled line (^{}); a lightweight one names the commit itself.
    $commit = if ($refs.ContainsKey("refs/tags/$tag^{}")) { $refs["refs/tags/$tag^{}"] } else { $refs["refs/tags/$tag"] }
    return [pscustomobject]@{ State = 'yes'; Commit = $commit }
  }
  return [pscustomobject]@{ State = 'unknown'; Commit = '' }
}
# Whether $Remote has the tag on this commit: 'yes', 'no', 'other' (on
# another commit), or 'unknown' when it can't be asked.
function Get-RemoteTagState([string]$tag, [string]$sha) {
  $t = Get-RemoteTag $tag
  if ($t.State -ne 'yes') { return $t.State }
  if ($t.Commit -eq $sha) { return 'yes' }
  return 'other'
}

# How a registry is read without signing in: its address, the repository's
# path, and where it hands out an anonymous token.
function Get-RegistryEndpoint([string]$repoName) {
  $path = $repoName -replace '^[^/]+/', ''
  if ($repoName -like 'docker.io/*') {
    return [pscustomobject]@{ Base = 'https://registry-1.docker.io'; Path = $path; Token = "https://auth.docker.io/token?service=registry.docker.io&scope=repository:${path}:pull" }
  }
  if ($repoName -like 'ghcr.io/*') {
    return [pscustomobject]@{ Base = 'https://ghcr.io'; Path = $path; Token = "https://ghcr.io/token?scope=repository:${path}:pull" }
  }
  throw "No registry known for $repoName."
}
# The registry's request, as anyone makes it: an anonymous token, never a sign-in on this machine.
function Invoke-Registry([string]$repoName, [string]$path, [string]$method = 'GET', [string]$accept = '') {
  $e = Get-RegistryEndpoint $repoName
  $token = (Invoke-RestMethod -UseBasicParsing -Uri $e.Token -TimeoutSec 60).token
  $headers = @{ Authorization = "Bearer $token" }
  if ($accept) { $headers.Accept = $accept }
  return Invoke-WebRequest -UseBasicParsing -Method $method -Uri "$($e.Base)/v2/$($e.Path)/$path" -Headers $headers -TimeoutSec 60
}
$script:ManifestTypes = 'application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json'
# A tag's manifest list digest, read from its registry as anyone would read
# it, over HTTPS (no Docker, no sign-in): '' when it can't be read (no such
# tag, a private package, no answer).
function Get-RegistryDigest([string]$repoName, [string]$tag) {
  try {
    $r = Invoke-Registry $repoName "manifests/$tag" 'HEAD' $script:ManifestTypes
    $d = "$(@($r.Headers['Docker-Content-Digest'])[0])"
    if ($d -match '^sha256:[0-9a-f]{64}$') { return $d }
  } catch { }
  return ''
}
# A registry's JSON answer, read (an unknown media type comes back as bytes).
function Get-RegistryJson([string]$repoName, [string]$path, [string]$accept = '') {
  $content = (Invoke-Registry $repoName $path 'GET' $accept).Content
  if ($content -is [byte[]]) { $content = [Text.Encoding]::UTF8.GetString($content) }
  return ($content | ConvertFrom-Json)
}
# The commit an image says it was built from (its amd64 image's revision label), read as anyone ('' if unread).
function Get-RegistryRevision([string]$repoName, [string]$digest) {
  try {
    $manifest = Get-RegistryJson $repoName "manifests/$digest" $script:ManifestTypes
    if ($manifest.manifests) {
      $amd64 = @($manifest.manifests | Where-Object { $_.platform.os -eq 'linux' -and $_.platform.architecture -eq 'amd64' })[0]
      $manifest = Get-RegistryJson $repoName "manifests/$($amd64.digest)" $script:ManifestTypes
    }
    $config = Get-RegistryJson $repoName "blobs/$($manifest.config.digest)"
    return "$($config.config.Labels.'org.opencontainers.image.revision')"
  } catch { return '' }
}

# The command anyone runs to check the image (printed at the end).
# images.yml on main or on a release's tag, as tools/ci/publish-images.mjs's
# KEYLESS_IDENTITY (tools/ci/release-tools.test.mjs keeps them the same).
$script:KeylessIdentity = '^https://github\.com/StayArrwhile/StayArrwhile/\.github/workflows/images\.yml@refs/(heads/main|tags/v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z][0-9A-Za-z.-]*)?)$'
function Get-KeylessVerifyLine([string]$ref) {
  return "cosign verify $ref --certificate-identity-regexp '" + $script:KeylessIdentity + "' --certificate-oidc-issuer https://token.actions.githubusercontent.com"
}

# The previous release's bundle, from its GitHub release, checked against its
# signed checksums with deploy/cosign.pub. Returns the zip's path.
function Get-PreviousBundle([string]$previous, [string]$dir) {
  New-Item -ItemType Directory -Force -Path $dir | Out-Null
  $zip = "stayarrwhile-$previous-windows-amd64.zip"
  $sums = "stayarrwhile-$previous-windows-amd64-SHA256SUMS.txt"
  $null = Quiet { gh release download $previous -R $script:GhRepo -D $dir -p $zip -p $sums -p "$sums.sigstore.json" }
  foreach ($f in @($zip, $sums, "$sums.sigstore.json")) {
    if (-not (Test-Path -LiteralPath (Join-Path $dir $f))) { Stop-Release "Couldn't download $f from the $previous release." 'Check the release on GitHub, or pass the previous release to test the upgrade from.' }
  }
  $pub = Join-Path $repo 'deploy/cosign.pub'
  Check (Test-ReleaseSignature -File (Join-Path $dir $sums) -Bundle (Join-Path $dir "$sums.sigstore.json") -PublicKey $pub) "The $previous release's checksums are signed with deploy/cosign.pub"
  $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $dir $zip)).Hash.ToLower()
  $line = @([IO.File]::ReadAllLines((Join-Path $dir $sums)) | Where-Object { $_ -match "^$hash\s+$([regex]::Escape($zip))$" })
  Check ($line.Count -eq 1) "The downloaded $zip matches its signed checksum"
  return (Join-Path $dir $zip)
}

# The release before $tag: the newest v* tag $commit contains, other than
# $tag, that has a published GitHub release. A version given up after its
# tag was pushed has none, and is passed over (its image stays published,
# but nobody upgrades from it). '' when there is none.
function Get-PreviousRelease([string]$tag, [string]$commit = 'HEAD') {
  $skip = @($tag)
  for ($i = 0; $i -lt 20; $i++) {
    $describe = @('describe', '--tags', '--abbrev=0', '--match', 'v[0-9]*') + @($skip | ForEach-Object { '--exclude'; $_ }) + @($commit)
    $t = Git-Out @describe
    if (-not $t) { return '' }
    $state = Get-ReleaseState $t
    if ($state -eq 'published') { return $t }
    # gh couldn't say (a network hiccup, a sign-in): never taken for "no release", which would pass over a real one.
    if ($state -eq 'unknown') { Stop-Release "Couldn't ask GitHub whether $t has a published release." 'Check gh auth status and the network, then run this again (or name the previous release with -Previous).' }
    $skip += $t
  }
  return ''
}

# --- the draft ------------------------------------------------------------------------

# The GitHub release of a tag: 'none', 'draft' or 'published' ('unknown' when gh can't say).
function Get-ReleaseState([string]$tag) {
  $ErrorActionPreference = 'Continue'
  $out = & gh release view $tag -R $script:GhRepo --json isDraft 2>&1 | ForEach-Object { "$_" }
  if ($LASTEXITCODE -ne 0) { if ("$out" -match 'release not found|Not Found|HTTP 404') { return 'none' } else { return 'unknown' } }
  try { if ((($out -join "`n") | ConvertFrom-Json).isDraft) { return 'draft' } else { return 'published' } } catch { return 'unknown' }
}
# gh's arguments for the draft pre-release (the owner publishes it).
function Get-DraftArgs([string]$tag, [string]$notes, [string[]]$assets) {
  return @('release', 'create', $tag, '-R', $script:GhRepo, '--draft', '--prerelease', '--verify-tag',
    '--title', "StayArrwhile $tag - [Alpha]", '--notes-file', $notes) + $assets
}
# The draft an earlier run left, made whole: its text, then every file
# (--clobber replaces those already there). Returns @{ Edit; Upload }, gh's arguments.
function Get-DraftResumeArgs([string]$tag, [string]$notes, [string[]]$assets) {
  return [pscustomobject]@{
    Edit   = @('release', 'edit', $tag, '-R', $script:GhRepo, '--draft', '--prerelease', '--title', "StayArrwhile $tag - [Alpha]", '--notes-file', $notes)
    Upload = @('release', 'upload', $tag, '-R', $script:GhRepo, '--clobber') + $assets
  }
}
