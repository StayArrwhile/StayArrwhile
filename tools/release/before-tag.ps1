# What the release command checks on the release PC before it pushes the tag,
# which can't be taken back (tools\release.ps1 dot-sources this after
# common.ps1 and github.ps1): that Images will publish the tag at all (the
# repo variable PUBLISH_IMAGES), and that anyone can read both registries,
# or that a registry's repository isn't there yet, as its own API says (the
# first publish makes it). Read-only: nothing is started or written.

# Whether a program is installed here (else $LASTEXITCODE would be an older command's).
function Test-Program([string]$name) {
  return [bool](Get-Command $name -CommandType Application -ErrorAction SilentlyContinue)
}

# '' when the repo variable PUBLISH_IMAGES is true (Images publishes a
# pushed tag), else why not, in plain words.
function Get-PublishImagesWhy {
  $ErrorActionPreference = 'Continue'
  $out = (@(& gh variable get PUBLISH_IMAGES -R $script:GhRepo 2>&1 | ForEach-Object { "$_" }) -join ' ').Trim()
  if ($LASTEXITCODE -ne 0) { return "gh couldn't read the repo variable PUBLISH_IMAGES ($out)." }
  if ($out -ne 'true') { return "The repo variable PUBLISH_IMAGES is '$out', not true, so Images would publish nothing for the tag." }
  return ''
}

# '' when Docker Hub's sign-in (DOCKERHUB_USERNAME, DOCKERHUB_TOKEN) is
# among the repo's secrets or the "registries" Environment's, else why not.
# Only the names are read: a secret's value can't be.
function Get-HubSecretsWhy {
  $have = @()
  $repoSecrets = Gh-Json @('secret', 'list', '-R', $script:GhRepo, '--json', 'name')
  $envSecrets = Gh-Json @('secret', 'list', '-R', $script:GhRepo, '--env', 'registries', '--json', 'name')
  if ($null -eq $repoSecrets -and $null -eq $envSecrets) { return "gh couldn't list the repo's secrets (it needs a maintainer's sign-in)." }
  foreach ($s in @($repoSecrets) + @($envSecrets)) { if ($s) { $have += "$($s.name)" } }
  $missing = @('DOCKERHUB_USERNAME', 'DOCKERHUB_TOKEN' | Where-Object { $have -notcontains $_ })
  if ($missing.Count) { return "Docker Hub's sign-in isn't among the repo's secrets: $($missing -join ' and ') missing." }
  return ''
}

# An HTTP error's status code (0 when there was no answer).
function Get-HttpStatus($err) {
  try { return [int]$err.Exception.Response.StatusCode } catch { return 0 }
}

# Whether a registry's repository exists, as the registry's own API says:
# 'absent', 'present', or 'unknown' (with Why). Docker Hub's API is asked as
# anyone, and answers 404 for a private repository as well: its 'absent' is
# "not there yet, or private" (a private one is caught after the tag, when
# the assets run reads the image as anyone and says to make it public).
# GitHub's packages through gh, which needs the read:packages scope.
function Get-RepositoryState([string]$repoName) {
  $e = Get-RegistryEndpoint $repoName
  $owner, $name = $e.Path -split '/', 2
  if ($repoName -like 'docker.io/*') {
    try {
      $null = Invoke-WebRequest -UseBasicParsing -Uri "https://hub.docker.com/v2/repositories/$owner/$name/" -TimeoutSec 60
      return [pscustomobject]@{ State = 'present'; Why = '' }
    } catch {
      $code = Get-HttpStatus $_
      if ($code -eq 404) { return [pscustomobject]@{ State = 'absent'; Why = '' } }
      return [pscustomobject]@{ State = 'unknown'; Why = "Docker Hub's API answered $code" }
    }
  }
  $ErrorActionPreference = 'Continue'
  $null = & gh api "orgs/$owner" 2>&1
  if ($LASTEXITCODE -ne 0) { return [pscustomobject]@{ State = 'unknown'; Why = "gh couldn't read the organisation $owner" } }
  $out = (@(& gh api "orgs/$owner/packages/container/$([uri]::EscapeDataString($name))" 2>&1 | ForEach-Object { "$_" }) -join ' ')
  if ($LASTEXITCODE -eq 0) { return [pscustomobject]@{ State = 'present'; Why = '' } }
  if ($out -match 'HTTP 404') { return [pscustomobject]@{ State = 'absent'; Why = '' } }
  if ($out -match 'read:packages') { return [pscustomobject]@{ State = 'unknown'; Why = 'gh may not read packages: run gh auth refresh -h github.com -s read:packages, then this again' } }
  return [pscustomobject]@{ State = 'unknown'; Why = "GitHub's packages API said: $out" }
}

# What anyone reading a registry finds for $tag: @{ State; Why }, State
# 'missing' (the repository answers anyone, and has no such tag yet),
# 'absent' (no such repository yet as its own API says; for Docker Hub, or
# a private one), 'present' (the tag is there already), or 'unreadable'.
function Get-RegistryReadState([string]$repoName, [string]$tag) {
  $e = Get-RegistryEndpoint $repoName
  $code = 0
  try {
    $token = (Invoke-RestMethod -UseBasicParsing -Uri $e.Token -TimeoutSec 60).token
    $null = Invoke-WebRequest -UseBasicParsing -Method Head -Uri "$($e.Base)/v2/$($e.Path)/manifests/$tag" -Headers @{ Authorization = "Bearer $token"; Accept = $script:ManifestTypes } -TimeoutSec 60
    return [pscustomobject]@{ State = 'present'; Why = '' }
  } catch { $code = Get-HttpStatus $_ }
  if ($code -eq 404) { return [pscustomobject]@{ State = 'missing'; Why = '' } }
  if ($code -ne 401 -and $code -ne 403) { return [pscustomobject]@{ State = 'unreadable'; Why = "it answered $(if ($code) { $code } else { 'nothing' })" } }
  # Refused: a private repository, or one that isn't there yet. Its API says which.
  $repoState = Get-RepositoryState $repoName
  if ($repoState.State -eq 'absent') { return [pscustomobject]@{ State = 'absent'; Why = '' } }
  if ($repoState.State -eq 'present') { return [pscustomobject]@{ State = 'unreadable'; Why = 'the repository is there, but anyone reading it is refused: make it public' } }
  return [pscustomobject]@{ State = 'unreadable'; Why = "it refused a read without a sign-in, and whether the repository is there isn't known ($($repoState.Why))" }
}

# Before the tag: Images will publish it, and both registries will take it
# where anyone can read it. Stops in plain words otherwise; a rehearsal
# (-Report) only says what a release would stop on.
function Test-PublishReady([string]$tag, [switch]$Report) {
  $stop = {
    param($what, $fix)
    if ($Report) { Say "A real release would stop here: $what" } else { Stop-Release $what $fix }
  }
  $why = Get-PublishImagesWhy
  if ($why) { & $stop $why 'Set it to true (Settings, Secrets and variables, Actions, Variables: PUBLISH_IMAGES), then run this again. Nothing was tagged.' }
  else { Passed 'The repo variable PUBLISH_IMAGES is true: Images publishes the tag' }
  $why = Get-HubSecretsWhy
  if ($why) { & $stop $why 'Without them the tag''s Images run fails and publishes nothing. Add them (Settings, Secrets and variables, Actions), then run this again. Nothing was tagged.' }
  else { Passed 'Docker Hub''s sign-in secrets are there (DOCKERHUB_USERNAME, DOCKERHUB_TOKEN)' }
  foreach ($r in @($script:ImageRepos.hub, $script:ImageRepos.ghcr)) {
    $s = Get-RegistryReadState $r $tag
    switch ($s.State) {
      'missing' { Passed "$r answers anyone, and has no $tag yet" }
      'absent' { Passed "$r isn't there yet as its API says (for Docker Hub: or private): the first publish makes it; make it public (docs\releasing.md)" }
      'present' { & $stop "$r already has $tag." 'A version is published once: release the next patch. Nothing was tagged.' }
      default { & $stop "$r can't be read as anyone would read it: $($s.Why)." 'Fix that first (docs\releasing.md, "What the release PC needs"), then run this again. Nothing was tagged.' }
    }
  }
}
