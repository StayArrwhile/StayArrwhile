import { render, screen } from '@testing-library/react'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { DividedGrid } from './DividedGrid'

describe('DividedGrid (item 99)', () => {
  it('draws its cells on the panel, never on the divider colour', () => {
    render(
      <DividedGrid as="ul" cols={{ phone: 2, bar: 3 }} aria-label="Servers">
        <li>One</li>
      </DividedGrid>,
    )
    const grid = screen.getByRole('list', { name: 'Servers' })
    expect(grid.className).toContain('bg-panel')
    expect(grid.className).not.toContain('bg-line')
    expect(grid.className).toContain('[--dg-cols:1]')
    expect(grid.className).toContain('phone:[--dg-cols:2]')
    expect(grid.className).toContain('bar:[--dg-cols:3]')
    // Cells grow to fill their row: a lone or odd last cell spans it.
    expect(grid.className).toMatch(/\[&>\*\]:flex-\[1_1_/)
  })

  it('sets the smallest cell width when asked', () => {
    render(
      <DividedGrid minCell="170px" data-testid="g">
        <div>a</div>
      </DividedGrid>,
    )
    expect(screen.getByTestId('g').style.getPropertyValue('--dg-min')).toBe('170px')
  })

  // The old trick drew dividers with a bg-line ground behind gap-px cells, and
  // an empty cell showed as a divider-coloured box. Only rows that never wrap
  // (segmented buttons) and single columns may still use it.
  it('no wrapping grid uses the gap-px bg-line trick any more', () => {
    const root = join(__dirname, '..', '..')
    const files: string[] = []
    const walk = (d: string) => {
      for (const f of readdirSync(d)) {
        const p = join(d, f)
        if (statSync(p).isDirectory()) walk(p)
        else if (f.endsWith('.tsx') && !f.includes('.test.') && !f.includes('.stories.')) files.push(p)
      }
    }
    walk(root)
    const allowed = ['GlassPanel.tsx', 'Tabs.tsx', 'Logs.tsx']
    const offenders = files.filter((p) => {
      if (allowed.some((a) => p.endsWith(a))) return false
      return /className="[^"]*\bgap-px\b[^"]*\bbg-line\b/.test(readFileSync(p, 'utf8'))
    })
    expect(offenders).toEqual([])
  })
})
