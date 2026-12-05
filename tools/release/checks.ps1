# The release command's checks on an image and its Windows bundle
# (tools\release.ps1 dot-sources this after common.ps1): the smoke test, a
# fresh install, an upgrade from the previous release, the security checks
# and the privacy check. Each runs the same way on the candidate built here
# before the tag and on the image that was published after it. Everything
# they create is named stayarr-rel-... and listed in $created for the clean-up.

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

# A fresh install from a bundle folder, the way install.cmd runs it.
function Test-FreshInstall([string]$bundleDir, [string]$tag, [int]$schema, [string]$label) {
  Step "Testing a fresh install from $label"
  $name = "stayarr-rel-fresh-$stamp-$label"
  $port = Free-Port
  $created.Installs += $name
  $installArgs = @('-InstallDir', (Join-Path $created.Temp "install-$label"), '-Name', $name, '-Port', "$port", '-Unattended', '-LocalMediaForTest', '-NoBrowser')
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
  $upgArgs = @('-InstallDir', (Join-Path $created.Temp "upgrade-install-$label"), '-Name', $name, '-Port', "$port", '-Unattended', '-LocalMediaForTest', '-NoBrowser')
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

# gitleaks' --config for the commit's own .gitleaks.toml, written to $file
# (in the folder mounted at /out); none when the commit has no such file.
function Get-GitleaksConfig([string]$commit, [string]$file) {
  $text = Quiet { git -C $repo show "${commit}:.gitleaks.toml" }
  if ($LASTEXITCODE -ne 0 -or -not "$text") { return @() }
  [IO.File]::WriteAllText($file, ((@($text) -join "`n") + "`n"))
  return @('--config', "/out/$(Split-Path $file -Leaf)")
}

function Remove-TestInstall([string]$name) {
  # Never the real install.
  if ($name -eq 'stayarrwhile' -or -not $name.StartsWith('stayarr-rel-')) { return }
  $null = Quiet { docker rm -f -v $name }
  $null = Quiet { docker volume rm "$name-config" "$name-media" }
  $null = Quiet { docker network rm "${name}_default" }
}

# The security checks (gitleaks over the commits, then Trivy, the SBOMs, ZAP
# and the egress test on the image) judged with the code scans by
# tools\secreport. $codeScans: the Nightly's findings, or '' (a rehearsal
# without them: the report says they didn't run). Returns the report's base path.
function Invoke-SecurityChecks([string]$image, [string]$tag, [string]$head, [string]$previous, [string]$codeScans, [string]$reportBase) {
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
  # gitleaks over the commits since the last release, from a clone (a
  # worktree's .git points at a Windows path a container can't follow), with
  # the release commit's own .gitleaks.toml: the clone has no files checked
  # out, and without it gitleaks fell back to its defaults and flagged the
  # tests' invented values the file allows.
  $glSrc = Join-Path $created.Temp "gitleaks-src-$stamp"
  if (-not (Test-Path $glSrc)) { $null = Quiet { git clone --quiet --no-checkout $repo $glSrc } }
  $glConfig = Get-GitleaksConfig $head (Join-Path $sec 'gitleaks.toml')
  $null = Quiet {
    docker run --rm -v "${glSrc}:/repo:ro" -v "${sec}:/out" -e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory -e GIT_CONFIG_VALUE_0='*' `
      $script:gitleaksImage git /repo @glConfig --log-opts="$previous..$head" --redact --no-banner --exit-code 0 --report-format json --report-path /out/gitleaks.json
  }
  Check (Test-Path (Join-Path $sec 'gitleaks.json')) "gitleaks read the commits $previous..$($head.Substring(0,7))$(if ($glConfig) { ', with the repo''s .gitleaks.toml' })"
  # Out-Host: a program's output inside a function is the function's
  # result, and this one returns the folder (the rehearsal found it holding
  # every line image-checks printed).
  & node (Join-Path $repo 'tools\security\image-checks.mjs') --image $image --out $sec --repo $repo | Out-Host
  Check ($LASTEXITCODE -eq 0) "The image's checks ran (Trivy, SBOMs, ZAP, the egress test)" 'The step that stopped is above.'
  New-Item -ItemType Directory -Force -Path (Split-Path $reportBase) | Out-Null
  Push-Location $repo
  try {
    & go run ./tools/secreport -in $sec -allowlist (Join-Path $repo 'deploy\security\allowlist.yaml') -require ($required -join ',') `
      -version $tag -commit $head -md "$reportBase.md" -json "$reportBase.json" | Out-Host
    $verdict = $LASTEXITCODE
  } finally { Pop-Location }
  if ($verdict -ne 0 -and (Test-Path "$reportBase.md")) {
    # Say which, here: the report is removed with the rest when the run stops.
    $open = $false
    foreach ($line in [IO.File]::ReadAllLines("$reportBase.md")) {
      if ($line -match '^## ') { $open = $line -match 'Open findings|Allowlist problems' }
      if ($open -and $line.Trim()) { Say $line }
    }
  }
  Check ($verdict -eq 0) "The security report has no open findings ($(Split-Path "$reportBase.md" -Leaf))" 'Fix each open finding, or list it in deploy\security\allowlist.yaml with a reason and an expiry date.'
  return $sec
}

# Nothing that ships names the owner's setup: every file, the zips opened,
# and the image's own binary (the web app is inside it) and config.
function Test-ShippedPrivacy([string[]]$files, [string]$image, $ownerDetails) {
  Step "Checking that nothing that ships names the owner's setup"
  $piiImage = Join-Path $created.Temp "pii-image-$stamp"
  New-Item -ItemType Directory -Force -Path $piiImage | Out-Null
  $box = "stayarr-rel-pii-$stamp"
  $created.Containers += $box
  $null = Quiet { docker create --name $box $image }
  $null = Quiet { docker cp "${box}:/usr/local/bin/stayarrwhile" (Join-Path $piiImage 'stayarrwhile') }
  $null = Quiet { docker rm -f $box }
  Check (Test-Path (Join-Path $piiImage 'stayarrwhile')) "Copied the binary out of $image"
  [IO.File]::WriteAllText((Join-Path $piiImage 'image-config.json'), "$(Quiet { docker image inspect $image })")
  $hits = Find-OwnerDetails -Paths ($files + @($piiImage)) -Details $ownerDetails
  Check ($hits.Count -eq 0) "None of the $($files.Count) files that ship, nor the image's binary and config, names the owner's setup ($($ownerDetails.Count) details and the 192.168 and C:\Users rules)" "Found ($($hits.Count)): $($hits -join '; '). Use a neutral example (//nas/share/Media, 192.0.2.x, C:\Users\you)."
}

# SHA256SUMS of everything that ships (sha256sum's format, LF only), then
# signed with the project's key, offline. Returns @{ Sums; Signature }.
function Write-SignedSums([string[]]$files, [string]$sums, [string]$privateDir, [switch]$Unsigned) {
  Step '8. Checksums, and the signature (the project''s key, offline, on this PC)'
  $text = (($files | ForEach-Object { '{0}  {1}' -f (Get-FileHash -Algorithm SHA256 $_).Hash.ToLower(), (Split-Path $_ -Leaf) }) -join "`n") + "`n"
  [IO.File]::WriteAllText($sums, $text, [Text.Encoding]::ASCII)
  Check (-not ([IO.File]::ReadAllBytes($sums) -contains 13)) "The checksums file has Unix line endings only ($(Split-Path $sums -Leaf))"
  $created.Files += $sums
  Passed "Wrote the checksums of the $($files.Count) files that ship"
  if ($Unsigned) {
    Say 'Not signed (-SkipSigning, rehearsal only).'
    return [pscustomobject]@{ Sums = $sums; Signature = '' }
  }
  $keys = Get-SigningPaths $privateDir
  if (-not (Test-Path -LiteralPath $keys.Key) -or -not (Test-Path -LiteralPath $keys.Password)) {
    Stop-Release "There is no signing key in the private folder ($privateDir\.dev)." 'Run tools\signing-setup.ps1 there first: once, yourself, in your own terminal (it asks for the key''s password).'
  }
  $pub = Join-Path $repo 'deploy\cosign.pub'
  $signature = Protect-ReleaseFile -File $sums -KeyPath $keys.Key -Password (Read-SigningPassword $keys.Password)
  $created.Files += $signature
  Check (Test-ReleaseSignature -File $sums -Bundle $signature -PublicKey $pub) "Signed the checksums, and the signature checks with deploy\cosign.pub ($(Split-Path $signature -Leaf))"
  return [pscustomobject]@{ Sums = $sums; Signature = $signature }
}
