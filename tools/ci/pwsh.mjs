// PowerShell for the Node tests: the release's and the installer's own tests
// run with whichever PowerShell is here (pwsh on GitHub's Linux runners,
// Windows PowerShell on the release PC).
//
// Each PowerShell started here gets a cache folder of its own. On Linux, pwsh
// writes a start-up cache (StartupProfileData) under $XDG_CACHE_HOME, and two
// started at the same moment can leave it half written: the next one dies at
// start with "The given assembly name was invalid" for a garbled
// Newtonsoft.Json name. node --test runs the test files side by side, so two
// of these tests did exactly that on main's push run of 7 Dec. Windows
// PowerShell doesn't read the variable, so the release PC is unchanged.
import { spawnSync } from 'node:child_process'
import { mkdtempSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

// ownEnv is this process's environment with a fresh, empty cache folder.
export function ownEnv() {
  return { ...process.env, XDG_CACHE_HOME: mkdtempSync(join(tmpdir(), 'pwsh-cache-')) }
}

// runPs runs a PowerShell with args, alone in its cache.
export function runPs(shell, args) {
  return spawnSync(shell, args, { encoding: 'utf8', env: ownEnv() })
}

// findShell is the first PowerShell that starts here (pwsh, then Windows
// PowerShell), or undefined when there is none (the CI image).
export function findShell() {
  return ['pwsh', 'powershell'].find((s) => runPs(s, ['-NoProfile', '-Command', '$PSVersionTable.PSVersion.Major']).status === 0)
}
