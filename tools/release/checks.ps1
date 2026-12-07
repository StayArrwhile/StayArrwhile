# The release's checks on an image and its Windows bundle, run on GitHub's
# runners by tools/release/build.ps1 (after common.ps1): the smoke test, a
# fresh install, an upgrade from the previous release, and the security
# checks. Each runs the same way on the candidate built from the release
# commit before the tag and on the image published after it. Everything
# they create is named stayarr-rel-... and listed in $created for the clean-up.
#
# The installs run the bundle's own install.ps1, the way install.cmd does,
# under pwsh with the runner's Docker (Linux containers, as Docker Desktop
# runs them on Windows).

# gitleaks, the official image, pinned by digest (deploy/tool-images.Dockerfile keeps it current).
$script:gitleaksImage = 'zricethezav/gitleaks:v8.30.1@sha256:c00b6bd0aeb3071cbcb79009cb16a60dd9e0a7c60e2be9ab65d25e6bc8abbb7f'

# --- a test install's API ---------------------------------------------------------

# A throwaway password for the test installs' owner account. It exists only
# in this process and in containers this run removes.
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

# --- the checks ----------------------------------------------------------------------

# The image runs: its version and tools, healthy, not root, the web app,
# first-run setup, the schema, a restart, no ERROR lines.
function Test-ReleaseImage([string]$image, [string]$tag, [int]$schema, [string]$label) {
  Step "Smoke-testing $label ($image)"
  $reported = Quiet { docker run --rm $image version }
  Check ("$reported" -match [regex]::Escape($tag)) "It reports '$("$reported".Trim())'"
  $null = Quiet { docker run --rm $image check-tools }
  Check ($LASTEXITCODE -eq 0) 'Its bundled tools (ffmpeg, ffprobe, alass) run'
  $smoke = "stayarr-rel-smoke-$stamp-$label"
  $port = Free-Port
  $created.Containers += $smoke
  $created.Volumes += "$smoke-config"
  $null = Quiet { docker run -d --name $smoke -p "127.0.0.1:${port}:6262" -v "${smoke}-config:/config" $image }
  Check ($LASTEXITCODE -eq 0) "Started it as $smoke on port $port"
  Check ((Wait-Healthy $smoke) -eq 'healthy') 'It reports healthy'
  $uid = Quiet { docker exec $smoke id -u }
  Check ("$uid".Trim() -ne '0' -and "$uid".Trim() -ne '') "It runs as a non-root user (uid $("$uid".Trim()))"
  $api = New-Api $port
  $page = Invoke-WebRequest -UseBasicParsing -Uri "$($api.Base)/" -TimeoutSec 60
  Check ($page.StatusCode -eq 200 -and $page.Content -match 'StayArrwhile') 'The web app is served'
  Check ($null -ne (Invoke-Api $api 'GET' '/api/v1/setup/status')) 'First-run setup answers'
  New-Owner $api
  $status = Invoke-Api $api 'GET' '/api/v1/system/status'
  Check ($status.version -eq $tag) "It says version $($status.version)"
  Check ([int]$status.schema -eq $schema) "Its database is at schema $($status.schema)"
  $null = Quiet { docker restart $smoke }
  Check ((Wait-Healthy $smoke) -eq 'healthy') 'It comes back healthy after a restart'
  $api = New-Api $port
  Enter-Owner $api
  Check ((Invoke-Api $api 'GET' '/api/v1/system/status').version -eq $tag) 'The owner can still sign in after the restart'
  Check ((Error-Lines $smoke) -eq 0) 'Its log has no ERROR lines'
  $null = Quiet { docker rm -f -v $smoke }
}

# A test install's folder. On Linux its backups folder is made writable by
# anyone first: the app (uid 1000) writes its backups into it, and Docker
# Desktop's folders on Windows take any container user's writes, where a
# Linux runner's folder (its own user's) wouldn't.
function New-InstallDir([string]$dir) {
  New-Item -ItemType Directory -Force -Path (Join-Path $dir 'backups') | Out-Null
  if ($IsLinux) { $null = Quiet { chmod 0777 (Join-Path $dir 'backups') } }
  return $dir
}

# A fresh install from a bundle folder, the way install.cmd runs it.
function Test-FreshInstall([string]$bundleDir, [string]$tag, [int]$schema, [string]$label) {
  Step "Testing a fresh install from $label"
  $name = "stayarr-rel-fresh-$stamp-$label"
  $port = Free-Port
  $created.Installs += $name
  $dir = New-InstallDir (Join-Path $created.Temp "install-$label")
  $installArgs = @('-InstallDir', $dir, '-Name', $name, '-Port', "$port", '-Unattended', '-LocalMediaForTest', '-NoBrowser')
  $run = Run-Script (Join-Path $bundleDir 'install.ps1') $installArgs
  Check ($run.Code -eq 0) 'install.ps1 finished' $run.Text
  Say (@($run.Text -split "`n" | Where-Object { $_ -match 'Downloaded from|Loading .*checksum|already on this PC' }) -join '; ')
  Check ((Wait-Healthy $name 60) -eq 'healthy') 'The fresh install is healthy'
  $api = New-Api $port
  New-Owner $api
  $status = Invoke-Api $api 'GET' '/api/v1/system/status'
  Check ($status.version -eq $tag -and [int]$status.schema -eq $schema) "It runs $($status.version), schema $($status.schema)"
  Check ((Error-Lines $name) -eq 0) 'Its log has no ERROR lines'
  Remove-TestInstall $name
  return $run.Text
}

# The previous release installed from its own bundle, then this bundle's
# install.ps1 over it as the owner runs it: no -Unattended, so any question fails.
function Test-Upgrade([string]$previousZip, [string]$previous, [string]$bundleDir, [string]$tag, [int]$schema, [string]$label) {
  Step "Testing an upgrade from $previous to $label"
  $prevImage = "stayarrwhile:$previous"
  $null = Quiet { docker image inspect $prevImage }
  if ($LASTEXITCODE -ne 0) { $created.Images += $prevImage } # the old installer loads it: ours to remove
  $prevDir = Join-Path $created.Temp "previous-bundle-$stamp"
  if (-not (Test-Path $prevDir)) { Expand-Archive -Path $previousZip -DestinationPath $prevDir }
  $name = "stayarr-rel-upg-$stamp-$label"
  $port = Free-Port
  $created.Installs += $name
  $dir = New-InstallDir (Join-Path $created.Temp "upgrade-install-$label")
  $upgArgs = @('-InstallDir', $dir, '-Name', $name, '-Port', "$port", '-Unattended', '-LocalMediaForTest', '-NoBrowser')
  $run = Run-Script (Join-Path $prevDir 'install.ps1') $upgArgs
  Check ($run.Code -eq 0) "Installed $previous from its own bundle" $run.Text
  $api = New-Api $port
  New-Owner $api
  $before = Invoke-Api $api 'GET' '/api/v1/system/status'
  Check ($before.version -eq $previous) "It runs $($before.version) with an owner account"
  $ownerArgs = @($upgArgs | Where-Object { $_ -ne '-Unattended' })
  $run = Run-Script (Join-Path $bundleDir 'install.ps1') $ownerArgs -NonInteractive
  Check ($run.Code -eq 0) "install.ps1 from the $tag bundle finished over it, asking nothing (no -Unattended)" $run.Text
  Check ((Wait-Healthy $name 60) -eq 'healthy') 'The upgraded install is healthy'
  $api = New-Api $port
  Enter-Owner $api
  $after = Invoke-Api $api 'GET' '/api/v1/system/status'
  Check ($after.version -eq $tag -and [int]$after.schema -eq $schema) "The same owner signs in; it runs $($after.version), schema $($after.schema)"
  $pre = @((Invoke-Api $api 'GET' '/api/v1/system/backups').items | Where-Object { $_.kind -eq 'pre-update' })
  Check ($pre.Count -ge 1) "A backup was taken before the update ($(if ($pre.Count) { $pre[0].note }))"
  Check ((Error-Lines $name) -eq 0) 'Its log has no ERROR lines'
  $run = Run-Script (Join-Path $bundleDir 'install.ps1') $upgArgs
  Check ($run.Code -eq 0 -and $run.Text -match 'Already on') 'Running the installer again says it is already on this version' $run.Text
  Remove-TestInstall $name
}

# gitleaks' --config for the commit's own .github/.gitleaks.toml (at the
# root before the root was tidied, so older commits are read too), written
# to $file (in the folder mounted at /out); none when the commit has neither.
function Get-GitleaksConfig([string]$commit, [string]$file) {
  $text = Quiet { git -C $repo show "${commit}:.github/.gitleaks.toml" }
  if ($LASTEXITCODE -ne 0 -or -not "$text") { $text = Quiet { git -C $repo show "${commit}:.gitleaks.toml" } }
  if ($LASTEXITCODE -ne 0 -or -not "$text") { return @() }
  [IO.File]::WriteAllText($file, ((@($text) -join "`n") + "`n"))
  return @('--config', "/out/$(Split-Path $file -Leaf)")
}

function Remove-TestInstall([string]$name) {
  # Never a real install.
  if ($name -eq 'stayarrwhile' -or -not $name.StartsWith('stayarr-rel-')) { return }
  $null = Quiet { docker rm -f -v $name }
  $null = Quiet { docker volume rm "$name-config" "$name-media" }
  $null = Quiet { docker network rm "${name}_default" }
}

# The security checks (gitleaks over the commits, then Trivy, the SBOMs, ZAP
# and the egress test on the image) judged with the code scans by
# tools/secreport. $codeScans: the Nightly's findings, or '' (a rehearsal
# without them: the report says they didn't run). Returns the folder with
# the findings and the SBOMs; the report is $reportBase.md and .json.
function Invoke-SecurityChecks([string]$image, [string]$tag, [string]$head, [string]$previous, [string]$codeScans, [string]$reportBase) {
  $ErrorActionPreference = 'Continue'
  Step "Security checks on ${image}: gitleaks, Trivy, SBOMs, ZAP, the egress test"
  $sec = Join-Path $created.Temp "security-$stamp-$([guid]::NewGuid().ToString('N').Substring(0, 6))"
  New-Item -ItemType Directory -Force -Path $sec | Out-Null
  $required = @('gitleaks', 'trivy-image', 'zap', 'egress')
  if ($codeScans) {
    Copy-Item -Path (Join-Path $codeScans '*.json') -Destination $sec
    $codeKinds = @('govulncheck', 'osv', 'npm-audit', 'npm-audit-dev', 'trivy-fs', 'hadolint')
    $missing = @($codeKinds | Where-Object { -not (Test-Path (Join-Path $sec "$_.json")) })
    Check ($missing.Count -eq 0) "The Nightly's code scans are here ($($codeKinds -join ', '))" "Missing: $($missing -join ', ')."
    $required = $codeKinds + $required
  } else {
    Say 'No code scans (a rehearsal without a Nightly on this commit): the report says they did not run.'
  }
  # gitleaks over the commits since the last release, from a clone, with the
  # release commit's own .gitleaks.toml: the clone has no files checked out,
  # and without it gitleaks fell back to its defaults and flagged the tests'
  # invented values the file allows.
  $glSrc = Join-Path $created.Temp "gitleaks-src-$stamp"
  if (-not (Test-Path $glSrc)) { $null = Quiet { git clone --quiet --no-checkout $repo $glSrc } }
  $glConfig = Get-GitleaksConfig $head (Join-Path $sec 'gitleaks.toml')
  $code = Invoke-Shown {
    docker run --rm -v "${glSrc}:/repo:ro" -v "${sec}:/out" -e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory -e GIT_CONFIG_VALUE_0='*' `
      $script:gitleaksImage git /repo @glConfig --log-opts="$previous..$head" --redact --no-banner --exit-code 0 --report-format json --report-path /out/gitleaks.json
  }
  Check ($code -eq 0 -and (Test-Path (Join-Path $sec 'gitleaks.json'))) "gitleaks read the commits $previous..$($head.Substring(0,7))$(if ($glConfig) { ', with the repo''s .gitleaks.toml' })"
  $code = Invoke-Shown { node (Join-Path $repo 'tools/security/image-checks.mjs') --image $image --out $sec --repo $repo }
  Check ($code -eq 0) "The image's checks ran (Trivy, SBOMs, ZAP, the egress test)" 'The step that stopped is above.'
  New-Item -ItemType Directory -Force -Path (Split-Path $reportBase) | Out-Null
  Push-Location $repo
  try {
    $verdict = Invoke-Shown {
      go run ./tools/secreport -in $sec -allowlist (Join-Path $repo 'deploy/security/allowlist.yaml') -require ($required -join ',') `
        -version $tag -commit $head -md "$reportBase.md" -json "$reportBase.json"
    }
  } finally { Pop-Location }
  if ($verdict -ne 0 -and (Test-Path "$reportBase.md")) {
    # Say which, here, in the run's log.
    $open = $false
    foreach ($line in [IO.File]::ReadAllLines("$reportBase.md")) {
      if ($line -match '^## ') { $open = $line -match 'Open findings|Allowlist problems' }
      if ($open -and $line.Trim()) { Say $line }
    }
  }
  Check ($verdict -eq 0) "The security report has no open findings ($(Split-Path "$reportBase.md" -Leaf))" 'Fix each open finding, or list it in deploy/security/allowlist.yaml with a reason and an expiry date.'
  return $sec
}

# What the privacy check on the release PC reads of an image (it can't run
# here: the owner's details are known only there): the binary, which holds
# the web app, and the image's config, into $dir.
function Save-ImageFiles([string]$image, [string]$dir) {
  New-Item -ItemType Directory -Force -Path $dir | Out-Null
  $box = "stayarr-rel-files-$stamp"
  $created.Containers += $box
  $null = Quiet { docker create --name $box $image }
  $null = Quiet { docker cp "${box}:/usr/local/bin/stayarrwhile" (Join-Path $dir 'stayarrwhile') }
  $null = Quiet { docker rm -f $box }
  Check (Test-Path (Join-Path $dir 'stayarrwhile')) "Copied the binary out of $image, for the privacy check"
  [IO.File]::WriteAllText((Join-Path $dir 'image-config.json'), "$(Quiet { docker image inspect $image })")
}
