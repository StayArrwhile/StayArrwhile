// A vitest reporter that names what was still running when a run is
// stopped from outside. CI runs vitest under timeout(1), which sends
// SIGTERM, and vitest exits on SIGTERM without a word: a run that hung
// named nothing. Otherwise it prints nothing (Ctrl+C is SIGINT, not this).
import type { Reporter, TestCase, TestModule } from 'vitest/node'

export default class StillRunning implements Reporter {
  // Test files a worker has taken and not finished, by module id (a file
  // still loading counts), and their tests that have started and not ended.
  private readonly files = new Map<string, string>()
  private readonly tests = new Map<string, { file: string; name: string }>()

  onInit() {
    process.once('SIGTERM', () => process.stderr.write(this.report()))
  }

  onTestModuleQueued(m: TestModule) {
    this.files.set(m.moduleId, m.relativeModuleId)
  }

  onTestModuleEnd(m: TestModule) {
    this.files.delete(m.moduleId)
  }

  onTestCaseReady(t: TestCase) {
    this.tests.set(t.id, { file: t.module.moduleId, name: t.fullName })
  }

  onTestCaseResult(t: TestCase) {
    this.tests.delete(t.id)
  }

  /** What was still running, in words. */
  report(): string {
    const lines = ['', 'vitest was stopped (SIGTERM) with these still running:']
    for (const [id, file] of this.files) {
      lines.push(`  ${file}`)
      for (const t of this.tests.values()) if (t.file === id) lines.push(`    ${t.name}`)
    }
    if (this.files.size === 0)
      lines.push('  no test file: it was stopped before the first started, or after the last ended')
    return lines.join('\n') + '\n'
  }
}
