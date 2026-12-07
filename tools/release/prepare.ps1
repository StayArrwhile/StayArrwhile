# tools\release.ps1 -Prepare: the release's pull request. The version commit
# lands on main through a pull request and its checks, like every change
# (main's rules have no exception for releases).
#
# Run it on the release's branch, work/release-vX.Y.Z, made from main, once
# the release notes are written there:
#   docs/release-notes-X.Y.Z.md       the full notes
#   docs/releases/vX.Y.Z/notes.md     the GitHub release's text: the link to
#                                     the full notes, then Added and Fixed,
#                                     one plain line per public issue
# It writes the version everywhere it is named, commits that, pushes the
# branch and opens the pull request (or says it is already open).

# Where a release's full notes are, pinned to its tag.
function Get-FullNotesUrl([string]$version) {
  return "https://github.com/$($script:GhRepo)/blob/$version/docs/release-notes-$($version.Substring(1)).md"
}
# The GitHub release's text starts with the link to the full notes, above
# Added and Fixed. The release page shows only that text: without the link,
# what changes on its own (only the full notes say it) was missing there for
# anyone upgrading from it. -Prepare, a rehearsal and the release check it.
# $then: the next step, where it runs.
function Test-NotesLink([string]$text, [string]$version, [string]$then = '') {
  $url = Get-FullNotesUrl $version
  $file = "docs/releases/$version/notes.md"
  $first = "$(@($text.TrimStart([char]0xFEFF) -split '\r?\n' | Where-Object { $_.Trim() })[0])".Trim()
  $links = @([regex]::Matches($first, '\]\(([^)\s]+)\)') | ForEach-Object { $_.Groups[1].Value })
  if ($links -ccontains $url) { Passed "$file starts with the link to the full notes, at the tag ($url)"; return }
  $why = if (-not $first) { 'It is empty.' } elseif ($links.Count) { "Its first line links $($links -join ', '), not $version's full notes at its tag." } else { "Its first line is '$first', with no link to the full notes." }
  Stop-Release "Failed: $file starts with the link to the full notes, at the tag. $why" `
    ("Start it with this line, then a blank line, then ## Added and ## Fixed (docs\releasing.md, section 1):`n" +
    "  **Before you upgrade, read the [full release notes]($url): what changes on its own, and everything else in this release.**" +
    $(if ($then) { "`n  $then" }))
}

# The files that name the version, and how each line looks.
function Get-VersionEdits([string]$version) {
  $plain = $version.Substring(1)
  return @(
    @{ File = 'Makefile'; Pattern = '(?m)^RELEASE(\s*):=(\s*)v\d+\.\d+\.\d+\s*$'; Replace = "RELEASE`$1:=`$2$version" },
    @{ File = 'deploy/Dockerfile'; Pattern = '(?m)^ARG VERSION=v\d+\.\d+\.\d+\s*$'; Replace = "ARG VERSION=$version" },
    @{ File = 'internal/api/openapi.yaml'; Pattern = '(?m)^(  version: )"?\d+\.\d+\.\d+"?\s*$'; Replace = "`${1}$plain" },
    @{ File = '.github/ISSUE_TEMPLATE/bug.yml'; Pattern = '(?m)^(\s+placeholder: )v\d+\.\d+\.\d+\s*$'; Replace = "`${1}$version" }
  )
}

# Writes the version into a checkout; returns the files it changed.
function Set-ReleaseVersion([string]$root, [string]$version, [string]$previous) {
  $changed = @()
  foreach ($e in (Get-VersionEdits $version)) {
    $path = Join-Path $root $e.File
    $text = [IO.File]::ReadAllText($path)
    if ($text -notmatch $e.Pattern) { Stop-Release "$($e.File) has no version line to change (it looks for $($e.Pattern))." 'Has the file changed shape? Update tools\release\prepare.ps1 to match.' }
    $next = [regex]::Replace($text, $e.Pattern, $e.Replace)
    if ($next -ne $text) { [IO.File]::WriteAllText($path, $next, (New-Object Text.UTF8Encoding $false)); $changed += $e.File }
  }
  # The Windows bundle's README names the newest release in its examples.
  $readme = Join-Path $root 'deploy/windows/README.md'
  if ($previous -and (Test-Path $readme)) {
    $text = [IO.File]::ReadAllText($readme)
    $next = $text.Replace($previous, $version)
    if ($next -ne $text) { [IO.File]::WriteAllText($readme, $next, (New-Object Text.UTF8Encoding $false)); $changed += 'deploy/windows/README.md' }
  }
  return $changed
}

function Invoke-Prepare([string]$version) {
  Step "The release pull request for $version"
  $plain = $version.Substring(1)
  $branch = Git-Out rev-parse --abbrev-ref HEAD
  Check ($branch -eq "work/release-$version") "This is the release's branch, work/release-$version" "It is '$branch'. Make it from main: git switch -c work/release-$version origin/main, write the notes there, then run this again."
  $null = Quiet { git -C $repo fetch --quiet --tags $Remote }
  $null = Quiet { git -C $repo rev-parse -q --verify "refs/tags/$version" }
  Check ($LASTEXITCODE -ne 0) "The tag $version doesn't exist yet"
  $null = Quiet { git -C $repo merge-base --is-ancestor "$Remote/main" HEAD }
  Check ($LASTEXITCODE -eq 0) "The branch has main's newest commit" "Merge main into it first: git merge $Remote/main"
  $dirty = Git-Out status --porcelain
  Check (-not $dirty) 'Nothing is left uncommitted' "Commit the notes (or remove these) first:`n$dirty"
  foreach ($notes in @("docs/release-notes-$plain.md", "docs/releases/$version/notes.md")) {
    Check (Test-Path (Join-Path $repo $notes)) "$notes is written" 'Write it on this branch and commit it, then run this again (docs\releasing.md says what goes in each).'
  }
  Test-NotesLink ([IO.File]::ReadAllText((Join-Path $repo "docs/releases/$version/notes.md"))) $version 'Commit that on this branch, then run this again.'
  $previous = Git-Out describe --tags --abbrev=0 --match 'v[0-9]*' HEAD
  $changed = Set-ReleaseVersion $repo $version $previous
  if ($changed.Count) {
    $null = Quiet { git -C $repo add -- @changed }
    $msg = Join-Path ([IO.Path]::GetTempPath()) "stayarr-release-msg-$stamp.txt"
    [IO.File]::WriteAllText($msg, "${version}: the version, everywhere it is named`n`nThe release's version in the Makefile, the image's build argument, the API`ndescription, the bug form and the Windows bundle's examples.`n")
    $null = Quiet { git -C $repo commit -q -F $msg }
    $code = $LASTEXITCODE
    Remove-Item -Force $msg
    Check ($code -eq 0) "Committed the version in $($changed -join ', ')" 'The commit was refused: its hook says why above.'
  } else {
    Passed "The version already says $version everywhere"
  }
  # Through Quiet: git push writes its progress to stderr, which Windows
  # PowerShell 5.1 would turn into a stop under $ErrorActionPreference = 'Stop'.
  $null = Quiet { git -C $repo push -u $Remote "work/release-$version" }
  Check ($LASTEXITCODE -eq 0) "Pushed work/release-$version" "git push -u $Remote work/release-$version failed: run it yourself to see why, then this again."
  $open = Gh-Json @('pr', 'list', '-R', $script:GhRepo, '--head', "work/release-$version", '--state', 'open', '--json', 'url')
  if ($open -and @($open).Count) {
    Passed "Its pull request is open: $(@($open)[0].url)"
  } else {
    $body = Join-Path ([IO.Path]::GetTempPath()) "stayarr-release-pr-$stamp.md"
    [IO.File]::WriteAllText($body, "## What`n`nStayArrwhile $version`: its release notes, and the version everywhere it is named.`n`nAfter it merges and main's CI and Nightly are green on the merge, ``tools\release.ps1 -Version $version`` tags it and makes the release (docs/releasing.md).`n")
    $url = Quiet { gh pr create -R $script:GhRepo --base main --head "work/release-$version" --title "${version}: release notes and version" --body-file $body }
    Remove-Item -Force $body
    Check ($LASTEXITCODE -eq 0) "Opened its pull request: $("$url".Trim())"
  }
  Say ''
  Say 'Next: when its checks are green, it merges like any pull request. Then, on main:'
  Say "  powershell -ExecutionPolicy Bypass -File tools\release.ps1 -Version $version"
}
