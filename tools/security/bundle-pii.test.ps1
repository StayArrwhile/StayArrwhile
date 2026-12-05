<#
.SYNOPSIS
  Tests the bundle's privacy check (tools\security\bundle-pii.ps1) on fake
  bundles in a temp folder, with made-up details: a fake git repository, a
  fake install .env and a fake owner-details file. Nothing real is read.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File tools\security\bundle-pii.test.ps1
#>
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'bundle-pii.ps1')

$failures = 0
function Expect([bool]$ok, [string]$what) {
  if ($ok) { Write-Host "  ok    $what" -ForegroundColor Green } else { Write-Host "  FAIL  $what" -ForegroundColor Red; $script:failures++ }
}
function Write-Text([string]$file, [string]$text) {
  New-Item -ItemType Directory -Force -Path (Split-Path $file) | Out-Null
  [IO.File]::WriteAllText($file, $text, (New-Object Text.UTF8Encoding $false))
}
function Has([string[]]$hits, [string]$file, [string]$why) {
  return @($hits | Where-Object { $_ -like "$file*" -and $_ -like "*$why*" }).Count -gt 0
}

$root = Join-Path ([IO.Path]::GetTempPath()) ('stayarr-piitest-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $root | Out-Null
try {
  # A fake repository: the project's address, a personal one in an old commit, a noreply one.
  $repo = Join-Path $root 'repo'
  New-Item -ItemType Directory -Path $repo | Out-Null
  $ErrorActionPreference = 'Continue'
  git -C $repo init --quiet 2>$null
  git -C $repo config user.email 'project@example.org'
  git -C $repo config user.name 'Project'
  git -C $repo config commit.gpgsign false
  Write-Text (Join-Path $repo 'a.txt') 'a'
  git -C $repo add a.txt 2>$null
  git -C $repo -c user.email='someone.personal@example.net' commit --quiet -m 'old' 2>$null
  Write-Text (Join-Path $repo 'b.txt') 'b'
  git -C $repo add b.txt 2>$null
  git -C $repo -c user.email='bot@users.noreply.example.com' commit --quiet -m 'bot' 2>$null
  $ErrorActionPreference = 'Stop'

  $envFile = Join-Path $root 'install\.env'
  Write-Text $envFile "STAYARR_IMAGE=stayarrwhile:v0.0.1`nSTAYARR_MEDIA_SHARE=//fileserver9/OwnersShare/Library/Media`nSTAYARR_MEDIA_NAMES=//fileserver9/OwnersShare/Library/Media|Q:/Library/Media`n"
  $extra = Join-Path $root 'owner-details.txt'
  Write-Text $extra "# what this PC can't know`n`nSecretShareName`nab`n"

  $details = Get-OwnerDetails -Repo $repo -InstallEnv $envFile -ExtraFile $extra -UserName 'jdoe42' -Addresses @('10.9.8.7')
  $values = @($details | ForEach-Object { $_.Value })
  Expect ($values -contains 'jdoe42') 'the Windows user name is a detail'
  Expect ($values -contains 'someone.personal@example.net') "an old commit's personal e-mail is a detail"
  Expect ($values -notcontains 'project@example.org') "the project's own address isn't"
  Expect (@($values | Where-Object { $_ -match 'noreply' }).Count -eq 0) 'noreply addresses aren''t'
  Expect ($values -contains '10.9.8.7') "this PC's address is a detail"
  Expect ($values -contains 'fileserver9' -and $values -contains 'OwnersShare') "the install's share server and name are details"
  Expect ($values -contains '\\fileserver9\OwnersShare' -and $values -contains '//fileserver9/OwnersShare') 'the share path is a detail in both slash styles'
  Expect ($values -contains 'Q:\Library\Media') 'a mapped drive path from STAYARR_MEDIA_NAMES is a detail'
  Expect ($values -contains 'SecretShareName') 'a line of the owner-details file is a detail'
  Expect ($values -notcontains 'ab' -and @($values | Where-Object { $_ -like '#*' }).Count -eq 0) 'comments and too-short lines are left out'
  Expect ($values -notcontains 'Library' -and $values -notcontains 'Media') 'nothing below the share name becomes a detail by itself'
  $generic = Get-OwnerDetails -Repo $repo -InstallEnv '' -ExtraFile '' -UserName 'x' -Addresses @()
  $gv = @($generic | ForEach-Object { $_.Value })
  Expect ($gv -notcontains 'x') 'a one- or two-letter user name is left out (it would match everywhere)'

  # A clean bundle: neutral examples, and the app's placeholders in the documentation range.
  $clean = Join-Path $root 'clean'
  Write-Text (Join-Path $clean 'README.md') "the media folder, such as //nas/share/Media or M:\Media\Movies; for example http://192.0.2.10:6262; C:/Users/you/Downloads and C:\Users\Public`n"
  Write-Text (Join-Path $clean 'install.ps1') "[string]`$MediaShare = '//nas/share/Media'`n(for example you, or NAS\you)`n"
  Write-Text (Join-Path $clean 'security.md') "the example placeholder 192.0.2.20 in the connection forms; http://192.0.2.10:8096.`n"
  $bin = [byte[]](0..255) + [Text.Encoding]::ASCII.GetBytes('placeholder="192.0.2.20" /users/ /api/v1/') + [byte[]](0, 1, 2)
  [IO.File]::WriteAllBytes((Join-Path $clean 'stayarrwhile'), $bin)
  # The image tarball is skipped (its binary is checked on its own).
  [IO.File]::WriteAllBytes((Join-Path $clean 'image.tar.gz'), [Text.Encoding]::ASCII.GetBytes('jdoe42 192.168.5.5'))
  Expect ((Find-OwnerDetails -Paths @($clean) -Details $details).Count -eq 0) 'a bundle with only neutral examples and the placeholders passes'

  # The v0.4.1 kind of bundle: each detail, in a file of its own.
  $dirty = Join-Path $root 'dirty'
  Write-Text (Join-Path $dirty 'README.md') "the media folder, //fileserver9/OwnersShare/Library/Media by default`n"
  Write-Text (Join-Path $dirty 'install.ps1') "Read-Host '  Share user name (for example JDOE42, or NAS\jdoe42)'`n"
  Write-Text (Join-Path $dirty 'music-lists\add.ps1') "'Check the address (-StayArrwhile http://192.168.77.210:6262)'`n"
  Write-Text (Join-Path $dirty 'notes.md') "mail someone.personal@example.net`n"
  Write-Text (Join-Path $dirty 'drive.md') "root folders such as \\fileserver9\OwnersShare\Library or Q:\Library\Media\Movies`n"
  Write-Text (Join-Path $dirty 'profile.md') "logs in C:\Users\anotherperson\AppData`n"
  Write-Text (Join-Path $dirty 'near.md') "an example on a home network, 192.168.50.20`n"
  Write-Text (Join-Path $dirty 'extra.md') "secretsharename`n"
  [IO.File]::WriteAllText((Join-Path $dirty 'utf16.log'), "address 10.9.8.7`n", [Text.Encoding]::Unicode)
  $hits = Find-OwnerDetails -Paths @($dirty) -Details $details
  Expect (Has $hits 'dirty/README.md' 'share') "the old README's share path is found"
  Expect (Has $hits 'dirty/install.ps1' 'Windows user name') 'the user name is found, whatever its case'
  Expect (Has $hits 'dirty/music-lists/add.ps1' '192.168 address') 'a 192.168 address that isn''t a placeholder is found'
  Expect (Has $hits 'dirty/notes.md' 'e-mail') "the history's personal e-mail is found"
  Expect (Has $hits 'dirty/drive.md' 'share') 'a backslash share path and a mapped drive path are found'
  Expect (Has $hits 'dirty/profile.md' 'profile path') 'another account''s profile path is found, with no detail given'
  Expect (Has $hits 'dirty/near.md' '192.168 address') 'any 192.168 address is found, an example one too (examples use 192.0.2.x)'
  Expect (Has $hits 'dirty/extra.md' 'owner-details') 'a line of the owner-details file is found'
  Expect (Has $hits 'dirty/utf16.log' 'address of this PC') 'a UTF-16 file is read too'
  Expect (@($hits | Where-Object { $_ -match 'jdoe42|fileserver9|OwnersShare|someone\.personal|10\.9\.8\.7|77\.210' }).Count -eq 0) 'the hits never print a value'

  # Inside a zip, as the release checks it.
  $zip = Join-Path $root 'bundle.zip'
  Compress-Archive -Path (Join-Path $dirty '*') -DestinationPath $zip
  $zhits = Find-OwnerDetails -Paths @($zip) -Details $details
  Expect (Has $zhits 'bundle.zip/README.md' 'share') 'a zip is opened and its files checked'
  Expect ((Find-OwnerDetails -Paths @((Join-Path $root 'not-there.md')) -Details $details).Count -eq 1) 'a missing file is a hit, not a pass'

  # The real bundle sources as they are now (deploy\windows) pass on the rules alone.
  $deploy = Join-Path $PSScriptRoot '..\..\deploy\windows'
  $src = @('README.md', 'install.ps1', 'install.cmd', 'docker-compose.yml', 'arr-pause', 'music-lists') | ForEach-Object { Join-Path $deploy $_ }
  $own = Find-OwnerDetails -Paths $src -Details @()
  Expect ($own.Count -eq 0) "deploy\windows has no 192.168 address, and no profile path but C:\Users\you$(if ($own.Count) { ': ' + ($own -join '; ') })"

  # ...and v0.4.1's, which shipped the owner's addresses, fail on the rules alone.
  $old = Join-Path $root 'v0.4.1'
  $ErrorActionPreference = 'Continue'
  $repoRoot = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
  $have = git -C $repoRoot cat-file -t 'v0.4.1^{commit}' 2>$null
  if ("$have".Trim() -eq 'commit') {
    foreach ($f in @('README.md', 'install.ps1', 'music-lists/add-popular-music.ps1')) {
      $text = (git -C $repoRoot show "v0.4.1:deploy/windows/$f" 2>$null) -join "`n"
      Write-Text (Join-Path $old $f) $text
    }
    $ErrorActionPreference = 'Stop'
    $ohits = Find-OwnerDetails -Paths @($old) -Details @()
    Expect ((Has $ohits 'v0.4.1/README.md' '192.168') -and (Has $ohits 'v0.4.1/install.ps1' '192.168') -and (Has $ohits 'v0.4.1/music-lists/add-popular-music.ps1' '192.168')) "v0.4.1's README, install.ps1 and add-popular-music.ps1 fail ($($ohits.Count) hits)"
  } else {
    $ErrorActionPreference = 'Stop'
    Write-Host '  skip  no v0.4.1 tag in this clone' -ForegroundColor Yellow
  }
} finally {
  Remove-Item -Recurse -Force -LiteralPath $root
}

if ($failures) { Write-Host "$failures failed" -ForegroundColor Red; exit 1 }
Write-Host 'All passed.' -ForegroundColor Green
