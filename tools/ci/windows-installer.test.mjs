// node --test tools/githooks tools/ci   (CI's Quick tier runs these)
// The Windows installer's own tests (deploy/windows/*.test.ps1), run with
// whichever PowerShell is here: Windows PowerShell on the build PC, pwsh on
// GitHub's Linux runners. Skipped where there is none (the CI image).
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { test } from 'node:test'

const shell = ['pwsh', 'powershell'].find((s) => spawnSync(s, ['-NoProfile', '-Command', '$PSVersionTable.PSVersion.Major'], { encoding: 'utf8' }).status === 0)
const script = (name) => fileURLToPath(new URL(`../../deploy/windows/${name}`, import.meta.url))
const run = (name) => spawnSync(shell, ['-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', script(name)], { encoding: 'utf8' })

test("where the installer gets the image: the file, this PC, Docker Hub, ghcr.io (image-source.test.ps1)", { skip: !shell && 'no PowerShell here' }, () => {
  const r = run('image-source.test.ps1')
  assert.equal(r.status, 0, r.stdout + r.stderr)
  assert.match(r.stdout, /image-source: all passed/)
})

test("what the installer keeps from an edited compose file (compose-settings.test.ps1)", { skip: (!shell || process.platform !== 'win32') && 'Windows only' }, () => {
  const r = run('compose-settings.test.ps1')
  assert.equal(r.status, 0, r.stdout + r.stderr)
})
