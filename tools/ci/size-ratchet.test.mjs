import assert from 'node:assert/strict'
import { test } from 'node:test'
import { LIMIT, counted, lines, measure, readLimits, verdict } from './size-ratchet.mjs'

test('counts hand-written code, not tests, stories or generated files', () => {
  for (const p of ['internal/bulk/move.go', 'web/src/api/events.ts', 'web/src/features/home/OwnerHome.tsx', 'tools/preflight.mjs', 'deploy/windows/install.ps1'])
    assert.ok(counted(p), p)
  for (const p of [
    'internal/bulk/move_test.go',
    'web/src/api/liveEvents.test.tsx',
    'tools/ci/size-ratchet.test.mjs',
    'web/src/components/v2/Shell.stories.tsx',
    'internal/db/gen/bulk.sql.go',
    'internal/api/gen/api.gen.go',
    'web/src/api/schema.d.ts',
    'testdata/parser/stayarr.jsonl',
    'web/e2e/phase4.spec.ts',
    'docs/field-notes.md',
    'internal/api/openapi.yaml',
  ])
    assert.ok(!counted(p), p)
})

test('counts lines as wc -l does', () => {
  assert.equal(lines(''), 0)
  assert.equal(lines('a\n'), 1)
  assert.equal(lines('a\nb'), 2)
  assert.equal(lines('a\nb\n'), 2)
})

test('a file that grows past its limit fails, and keeps its limit', () => {
  const { problems, next } = verdict({ 'a.go': 1201 }, { 'a.go': 1200 })
  assert.equal(problems.length, 1)
  assert.match(problems[0], /a\.go grew to 1201 lines, past its limit of 1200/)
  assert.equal(next['a.go'], 1200)
})

test('a new file over the limit fails; one under it is fine', () => {
  assert.match(verdict({ 'new.go': LIMIT + 1 }, {}).problems[0], /new\.go has 801 lines; a file over 800 lines needs splitting/)
  assert.deepEqual(verdict({ 'new.go': LIMIT }, {}).problems, [])
})

test('a file that shrank asks for its limit to be lowered, and the update lowers it', () => {
  const { problems, next } = verdict({ 'a.go': 1100, 'b.go': 700 }, { 'a.go': 1200, 'b.go': 900, 'gone.go': 950 })
  assert.equal(problems.length, 3)
  assert.match(problems.join('\n'), /a\.go shrank to 1100 lines \(limit 1200\): lower its limit/)
  assert.match(problems.join('\n'), /b\.go is down to 700 lines, under 800: drop its limit/)
  assert.match(problems.join('\n'), /gone\.go has a limit but isn't here any more/)
  assert.deepEqual(next, { 'a.go': 1100 })
})

test('the repository holds its limits', () => {
  const { problems } = verdict(measure(), readLimits())
  assert.deepEqual(problems, [])
})
