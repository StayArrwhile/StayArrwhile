import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import type { NotifySettings } from '@/api/household'
import { QuietHours, QuietStrip } from './QuietHours'
import { bandPieces, hhmm, inQuiet, lengthWords, quietLength, stripAt } from './quietWords'

describe('quiet hours on the noon-to-noon strip (item 101)', () => {
  it('draws a night across midnight as one unbroken band in the middle', () => {
    expect(stripAt(12 * 60)).toBe(0)
    expect(stripAt(0)).toBe(50)
    expect(bandPieces(23 * 60, 7 * 60)).toEqual([{ left: (11 / 24) * 100, width: (8 / 24) * 100 }])
  })

  it('draws a band that does not cross midnight in its place on the same strip', () => {
    const [p] = bandPieces(13 * 60, 17 * 60)
    expect(p?.left).toBeCloseTo((1 / 24) * 100)
    expect(p?.width).toBeCloseTo((4 / 24) * 100)
    // One across noon runs off the right and back on at the left.
    expect(bandPieces(9 * 60, 14 * 60)).toHaveLength(2)
  })

  it('the same start and end is no quiet hours', () => {
    expect(bandPieces(7 * 60, 7 * 60)).toEqual([])
    expect(inQuiet(7 * 60, 7 * 60, 7 * 60)).toBe(false)
    expect(quietLength(7 * 60, 7 * 60)).toBe(0)
  })

  it('says times and lengths in words', () => {
    expect(hhmm(23 * 60 + 30)).toBe('23:30')
    expect(lengthWords(quietLength(23 * 60, 7 * 60))).toBe('8 hours')
    expect(lengthWords(quietLength(22 * 60 + 30, 7 * 60))).toBe('8½ hours')
    expect(inQuiet(23 * 60, 7 * 60, 6 * 60 + 59)).toBe(true)
    expect(inQuiet(23 * 60, 7 * 60, 7 * 60)).toBe(false)
  })

  it('the strip is off when quiet hours are', () => {
    const { container } = render(<QuietStrip from={23 * 60} to={7 * 60} on={false} now={600} />)
    expect(container.querySelectorAll('[data-quiet-band]')).toHaveLength(0)
    expect(screen.getByRole('img')).toHaveAccessibleName('Quiet hours are off.')
  })
})

const base: NotifySettings = {
  quiet: { enabled: true, start: 23, end: 7, exceptions: ['fail'] },
  digest: { enabled: true, day: 6, hour: 9, new: true, next: true, want: true, sys: false, lastSent: 0 },
}

function Harness() {
  const [draft, setDraft] = useState(base)
  return (
    <>
      <QuietHours draft={draft} setDraft={setDraft} now={Date.UTC(2026, 10, 20, 20, 38)} tz="UTC" clock24 />
      <pre data-testid="saved">{JSON.stringify(draft.quiet)}</pre>
    </>
  )
}

describe('QuietHours (item 101)', () => {
  it('says the exceptions are sent at once, and the others wait until the end', () => {
    render(<Harness />)
    expect(screen.getByText(/The exceptions below are sent at once/)).toBeVisible()
    expect(screen.queryByText(/break through/i)).toBeNull()
    expect(screen.getByRole('heading', { name: 'Still send at once' })).toBeVisible()
    const storm = screen.getByText('Storm warning').parentElement!
    expect(storm).toHaveTextContent('Waits until 07:00')
    const fail = screen.getByText('Failed / import blocked').parentElement!
    expect(fail).toHaveTextContent('Sends at once')
    expect(screen.getByRole('status')).toHaveTextContent(
      'Now 20:38 · outside quiet hours, so everything is sent at once. From 23:00, notifications wait until 07:00.',
    )
  })

  it('picks half hours from the dropdowns with the keyboard, and the strip follows', async () => {
    const user = userEvent.setup()
    render(<Harness />)
    const from = screen.getByLabelText('From')
    from.focus()
    await user.keyboard('{ArrowDown}')
    await user.selectOptions(from, '1350') // 22:30
    await user.selectOptions(screen.getByLabelText('To'), '390') // 06:30
    expect(JSON.parse(screen.getByTestId('saved').textContent!)).toMatchObject({
      start: 22,
      startMinute: 30,
      end: 6,
      endMinute: 30,
    })
    expect(screen.getByRole('img')).toHaveAccessibleName(/Quiet from 22:30 to 06:30, 8 hours/)
    expect(screen.getByText('Storm warning').parentElement!).toHaveTextContent('Waits until 06:30')
  })

  it('start equal to end holds nothing', async () => {
    const user = userEvent.setup()
    render(<Harness />)
    await user.selectOptions(screen.getByLabelText('To'), '1380') // 23:00
    expect(screen.getByRole('status')).toHaveTextContent(
      'they start and end at the same time, so nothing is held',
    )
    expect(screen.getByRole('img')).toHaveAccessibleName('Quiet hours are off.')
  })
})
