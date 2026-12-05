<#
.SYNOPSIS
  Runs the stress harness in Docker with a CPU limit (the Windows way to do
  `make stress`). Results land in .stress\ (summary.md, failures\*.txt).

.EXAMPLE
  tools\stress\run.ps1                                   # whole suite, 10 times, 4 CPUs, 4 busy loops
  tools\stress\run.ps1 -Cpus 2 -- -n 30 -load 4 -pkgs ./internal/downloads,./internal/jobs
  tools\stress\run.ps1 -- -n 20 -pkgs ./internal/app -run TestImportWaitsForTheMove

  Everything after -- goes to the harness (go run ./tools/stress -h lists it).
#>
param(
    [double]$Cpus = 4,
    [string]$Name = 'stayarr-stress',
    [string]$Image = 'stayarrwhile-stress',
    [string]$Out = '.stress',
    [Parameter(ValueFromRemainingArguments = $true)][string[]]$Harness = @('-n', '10', '-load', '4')
)
$ErrorActionPreference = 'Stop'
$root = Resolve-Path (Join-Path $PSScriptRoot '..\..')
$outDir = Join-Path $root $Out
New-Item -ItemType Directory -Force $outDir | Out-Null

# Docker writes its progress to stderr. Under Windows PowerShell 5.1 with
# 'Stop', that stderr became a NativeCommandError and ended the script at
# once (field notes item 88): run the docker calls with 'Continue', show
# their output as plain lines, and let the exit codes decide (as
# tools\release.ps1 does).
function Invoke-Native([scriptblock]$Command) {
    $ErrorActionPreference = 'Continue'
    & $Command 2>&1 | ForEach-Object { Write-Host "$_" }
    return $LASTEXITCODE
}

$code = Invoke-Native { docker build -f (Join-Path $root 'deploy\stress.Dockerfile') -t $Image $root }
if ($code -ne 0) { throw 'The stress image did not build.' }
$code = Invoke-Native { docker run --rm --name $Name --cpus $Cpus -v "${outDir}:/out" $Image @Harness }
Write-Host "Results: $(Join-Path $outDir 'summary.md')"
exit $code
