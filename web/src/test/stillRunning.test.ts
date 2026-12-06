import type { TestCase, TestModule } from 'vitest/node'
import StillRunning from './stillRunning'

const file = (name: string) => ({ moduleId: `/web/${name}`, relativeModuleId: name }) as unknown as TestModule
const test = (id: string, m: TestModule, fullName: string) =>
  ({ id, module: m, fullName }) as unknown as TestCase

describe('stillRunning', () => {
  it('names the files and tests still running, and none that ended', () => {
    const r = new StillRunning()
    const done = file('src/a.test.ts')
    const hung = file('src/b.test.ts')
    const loading = file('src/c.test.ts')
    for (const m of [done, hung, loading]) r.onTestModuleQueued(m)
    r.onTestCaseReady(test('a1', done, 'a > passes'))
    r.onTestCaseResult(test('a1', done, 'a > passes'))
    r.onTestModuleEnd(done)
    r.onTestCaseReady(test('b1', hung, 'b > finishes'))
    r.onTestCaseResult(test('b1', hung, 'b > finishes'))
    r.onTestCaseReady(test('b2', hung, 'b > waits for ever'))

    const lines = r.report().split('\n')
    expect(lines).toContain('vitest was stopped (SIGTERM) with these still running:')
    expect(lines).toContain('  src/b.test.ts')
    expect(lines).toContain('    b > waits for ever')
    expect(lines).toContain('  src/c.test.ts')
    expect(lines.join('\n')).not.toMatch(/a\.test|a > passes|b > finishes/)
  })

  it('says so when no file was running', () => {
    expect(new StillRunning().report()).toMatch(/no test file/)
  })
})
