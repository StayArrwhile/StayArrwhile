# The release PC's part of the release's files (tools\release.ps1
# dot-sources this after common.ps1, github.ps1, tools\security\signing.ps1
# and tools\security\bundle-pii.ps1): the files the Release workflow made on
# GitHub's runners, checked against the SHA-256 it recorded and against the
# image digest the registries hold; the privacy check, which needs the
# owner's details and so runs only here; the checksums, signed offline; and
# the draft, made whole again if an earlier run left it half done.

Add-Type -AssemblyName System.IO.Compression.FileSystem

# The release's files, by name, as the assets run makes them.
function Get-ShippedNames([string]$tag) {
  $name = "stayarrwhile-$tag-windows-amd64"
  return @("$name.zip", "$name-offline.zip", "stayarrwhile-$tag-security.md", "stayarrwhile-$tag-security.json",
    "$name-sbom-image.cdx.json", "$name-sbom-binary.cdx.json", "$name-image-digest.txt")
}

# A zip's bundle.json, read without unpacking it ($null when it has none).
function Read-ZipBundle([string]$zip) {
  $z = [IO.Compression.ZipFile]::OpenRead($zip)
  try {
    $entry = @($z.Entries | Where-Object { ($_.FullName -replace '\\', '/') -eq 'bundle.json' }) | Select-Object -First 1
    if (-not $entry) { return $null }
    $reader = New-Object IO.StreamReader($entry.Open())
    try { return ($reader.ReadToEnd() | ConvertFrom-Json) } finally { $reader.Dispose() }
  } finally { $z.Dispose() }
}

# Every file release.json lists is here, whole (the SHA-256 the assets run
# recorded), nothing else is, and every file a release ships is among them.
# Returns the shipped files' paths.
function Test-ReleaseFiles([string]$dir, $info, [string]$tag, [string]$commit) {
  Check ($info.version -eq $tag -and $info.commit -eq $commit) "release.json is $tag's, from $($commit.Substring(0, 7))" "It says $($info.version) at $($info.commit)."
  $listed = @($info.files | ForEach-Object { "$($_.name)" })
  $here = @(Get-ChildItem -File -LiteralPath $dir | Where-Object { $_.Name -ne 'release.json' } | ForEach-Object { $_.Name })
  $extra = @($here | Where-Object { $listed -notcontains $_ })
  $missing = @($listed | Where-Object { $here -notcontains $_ })
  Check ($extra.Count -eq 0 -and $missing.Count -eq 0) "The $($listed.Count) files release.json lists are here, and nothing else" "Missing: $($missing -join ', '). Not listed: $($extra -join ', ')."
  $bad = @($info.files | Where-Object { (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $dir $_.name)).Hash.ToLower() -ne "$($_.sha256)" } | ForEach-Object { $_.name })
  Check ($bad.Count -eq 0) 'Each one''s SHA-256 is the one the assets run recorded' "Different: $($bad -join ', '). Run this again to download them again."
  $want = Get-ShippedNames $tag
  $absent = @($want | Where-Object { $listed -notcontains $_ })
  Check ($absent.Count -eq 0) "Every file a release ships is among them ($($want.Count))" "Missing: $($absent -join ', ')."
  return @($want | ForEach-Object { Join-Path $dir $_ })
}

# The image every file names is release.json's, and (a release) the one both
# registries hold for the tag, read here as anyone would read it. Returns it.
function Test-ReleaseDigest([string]$dir, $info, [string]$tag, [switch]$Rehearsal) {
  $digest = "$($info.digest)"
  Check ($digest -match '^sha256:[0-9a-f]{64}$') "release.json names the image $digest"
  $name = "stayarrwhile-$tag-windows-amd64"
  foreach ($zip in @("$name.zip", "$name-offline.zip")) {
    $b = Read-ZipBundle (Join-Path $dir $zip)
    Check ($b -and $b.version -eq $tag -and $b.imageDigest -eq $digest) "$zip's bundle.json names $tag and that digest"
  }
  $lines = @([IO.File]::ReadAllLines((Join-Path $dir "$name-image-digest.txt")) | Where-Object { $_.Trim() })
  Check ($lines.Count -ge 1 -and @($lines | Where-Object { $_ -notmatch "@$([regex]::Escape($digest))$" }).Count -eq 0) "$name-image-digest.txt names that digest only"
  if ($Rehearsal) {
    Say 'A rehearsal''s image was in a throwaway registry inside the runner: no registry to read here.'
    return $digest
  }
  foreach ($r in @($script:ImageRepos.hub, $script:ImageRepos.ghcr)) {
    $d = Get-RegistryDigest $r $tag
    Check ($d -eq $digest) "${r}:$tag is that digest, read here as anyone would read it" "The registry says '$d'."
  }
  return $digest
}

# Nothing that ships names the owner's setup: every file (zips opened) and
# the image's own binary (the web app is inside it) and config, as the run
# that tested them copied them out.
function Test-ShippedPrivacy([string[]]$files, [string]$imageDir, $ownerDetails) {
  Step "Checking that nothing that ships names the owner's setup"
  Check (Test-Path -LiteralPath (Join-Path $imageDir 'stayarrwhile')) "The image's binary and config are here, from the run that tested the image"
  $hits = Find-OwnerDetails -Paths ($files + @($imageDir)) -Details $ownerDetails
  Check ($hits.Count -eq 0) "None of the $($files.Count) files, nor the image's binary and config, names the owner's setup ($($ownerDetails.Count) details and the 192.168 and C:\Users rules)" "Found ($($hits.Count)): $($hits -join '; '). Use a neutral example (//nas/share/Media, 192.0.2.x, C:\Users\you)."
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
  $pub = Join-Path $repo 'deploy/cosign.pub'
  $signature = Protect-ReleaseFile -File $sums -KeyPath $keys.Key -Password (Read-SigningPassword $keys.Password)
  $created.Files += $signature
  Check (Test-ReleaseSignature -File $sums -Bundle $signature -PublicKey $pub) "Signed the checksums, and the signature checks with deploy\cosign.pub ($(Split-Path $signature -Leaf))"
  return [pscustomobject]@{ Sums = $sums; Signature = $signature }
}

# The draft pre-release with every file. A draft an earlier run left (gh
# release create stopped half way) is made whole: its text again, and every
# file uploaded again (--clobber). A published release stops it.
function Publish-Draft([string]$tag, [string]$notes, [string[]]$assets) {
  $state = Get-ReleaseState $tag
  if ($state -eq 'published') { Stop-Release "$tag is already published on GitHub." 'A version is released once.' }
  if ($state -eq 'unknown') { Stop-Release "Couldn't ask GitHub whether $tag has a release." 'Check gh auth status, then run this again: the files stay in dist\.' }
  if ($state -eq 'draft') {
    $resume = Get-DraftResumeArgs $tag $notes $assets
    $edit = $resume.Edit
    $upload = $resume.Upload
    $null = Quiet { gh @edit }
    Check ($LASTEXITCODE -eq 0) "The draft an earlier run made has this release's title and notes again" 'gh release edit failed. The files stay in dist\: run this command again.'
    $null = Quiet { gh @upload }
    Check ($LASTEXITCODE -eq 0) "Uploaded its $($assets.Count) files to it again (--clobber)" 'gh release upload failed. The files stay in dist\: run this command again.'
  } else {
    $create = Get-DraftArgs $tag $notes $assets
    $out = Quiet { gh @create }
    Check ($LASTEXITCODE -eq 0) "Made the draft pre-release ${tag}: $("$out".Trim())" 'gh release create failed. The files stay in dist\: run this command again; it finishes a draft that was made.'
  }
  $view = Gh-Json @('release', 'view', $tag, '-R', $script:GhRepo, '--json', 'isDraft,assets')
  $names = @($view.assets | ForEach-Object { "$($_.name)" })
  $absent = @($assets | ForEach-Object { Split-Path $_ -Leaf } | Where-Object { $names -notcontains $_ })
  Check ($view -and $view.isDraft -and $absent.Count -eq 0) "The draft holds all $($assets.Count) files" "Missing on GitHub: $($absent -join ', '). Run this command again: it uploads them."
}
