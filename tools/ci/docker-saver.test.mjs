import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { saverVerdict } from './docker-saver.mjs'

const script = fileURLToPath(new URL('./docker-saver.mjs', import.meta.url))

test('Resource Saver: only an explicit false passes', () => {
  const cases = [
    {
      name: 'off',
      text: '{"UseResourceSaver": false, "AutoStart": true}',
      ok: true,
      says: /is off/,
    },
    {
      name: 'on',
      text: '{"UseResourceSaver": true}',
      ok: false,
      says: /UseResourceSaver is true/,
    },
    {
      name: 'missing key is the default, on',
      text: '{"AutoStart": true}',
      ok: false,
      says: /not set, so it is on by default/,
    },
    {
      name: 'a string is not false',
      text: '{"UseResourceSaver": "false"}',
      ok: false,
      says: /is "false"/,
    },
    { name: 'not JSON', text: '{', ok: false, says: /isn't valid JSON/ },
    {
      name: 'not an object',
      text: '[]',
      ok: false,
      says: /isn't a JSON object/,
    },
    { name: 'null', text: 'null', ok: false, says: /isn't a JSON object/ },
  ]
  for (const c of cases) {
    const v = saverVerdict(c.text)
    assert.equal(v.ok, c.ok, c.name)
    assert.match(v.message, c.says, c.name)
    if (!c.ok && /Resource Saver is on/.test(v.message)) assert.match(v.message, /Settings · Resources · Resource Saver/, c.name)
  }
})

test('Resource Saver: the command exits 0 when off, 1 when on or missing', () => {
  const dir = mkdtempSync(join(tmpdir(), 'docker-saver-'))
  try {
    const off = join(dir, 'off.json')
    const on = join(dir, 'on.json')
    writeFileSync(off, '{"UseResourceSaver": false}')
    writeFileSync(on, '{}')
    const run = (file) =>
      spawnSync(process.execPath, [script, '--settings', file], {
        encoding: 'utf8',
      })
    assert.equal(run(off).status, 0)
    const r = run(on)
    assert.equal(r.status, 1)
    assert.match(r.stderr, /Resource Saver is on/)
    const gone = run(join(dir, 'nope.json'))
    assert.equal(gone.status, 1)
    assert.match(gone.stderr, /wasn't found/)
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
})
