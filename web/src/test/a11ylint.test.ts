import { ESLint } from 'eslint'
import { describe, expect, it } from 'vitest'

// The accessibility linter must really run. eslint-plugin-jsx-a11y doesn't
// list this ESLint as a peer yet (package.json's overrides let it install),
// and a linter that silently stopped reporting would be worse than none. A
// component with known faults is linted with the project's own config, and
// each fault must be reported by jsx-a11y.
const faulty = `
export function Faulty() {
  return (
    <div onClick={() => console.log('clicked')}>
      <img src="/poster.webp" />
      <a>Read more</a>
    </div>
  )
}
`

describe('the accessibility linter', () => {
  it('reports known faults under the ESLint the project runs', async () => {
    const eslint = new ESLint({ cwd: process.cwd() }) // web/, where the tests run
    const [res] = await eslint.lintText(faulty, { filePath: 'src/features/a11y-lint-check.tsx' })
    const rules = new Set(res!.messages.map((m) => m.ruleId))
    for (const rule of [
      'jsx-a11y/alt-text', // an image with no alt
      'jsx-a11y/click-events-have-key-events', // a click with no key
      'jsx-a11y/no-static-element-interactions', // on a plain div
      'jsx-a11y/anchor-is-valid', // a link to nowhere
    ]) {
      expect(rules, `${rule} under ESLint ${ESLint.version}`).toContain(rule)
    }
  })
})
