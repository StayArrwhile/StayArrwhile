import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { CustomFormat } from '@/api/films'
import { FormatEditor } from './FormatEditor'

const saved = vi.hoisted(() => [] as CustomFormat[])

vi.mock('@/api/films', async (importOriginal) => {
  const real = await importOriginal<typeof import('@/api/films')>()
  const rq = await import('@tanstack/react-query')
  return {
    ...real,
    useSaveFormat: () =>
      rq.useMutation({
        mutationFn: (f: CustomFormat) => {
          saved.push(f)
          return Promise.resolve(f)
        },
      }),
    useImportFormats: () => rq.useMutation({ mutationFn: () => Promise.resolve([]) }),
  }
})

const remux = {
  id: 3,
  name: 'Remux',
  includeCustomFormatWhenRenaming: false,
  specifications: [
    {
      name: 'Condition',
      implementation: 'ReleaseTitleSpecification',
      negate: false,
      required: false,
      value: 'remux',
    },
  ],
} as unknown as CustomFormat

describe('the custom format editor (137 W1-9)', () => {
  it.each([
    ['ResolutionSpecification', 'Resolution'],
    ['AudioSourceSpecification', 'Audio source'],
    ['SourceSpecification', 'Source'],
    ['QualityModifierSpecification', 'Modifier'],
    ['ReleaseFlagSpecification', 'The name says'],
  ])('saves the option shown after Kind becomes %s', async (kind, label) => {
    saved.length = 0
    render(
      <QueryClientProvider client={new QueryClient()}>
        <FormatEditor format={remux} onClose={() => undefined} />
      </QueryClientProvider>,
    )
    await userEvent.selectOptions(screen.getByLabelText('Kind'), kind)
    const shown = (screen.getByLabelText(label) as HTMLSelectElement).value
    await userEvent.click(screen.getByRole('button', { name: 'Save format' }))
    await waitFor(() => expect(saved.length).toBe(1))
    expect(saved[0]!.specifications[0]!.value).toBe(shown)
  })
})

// 137 W1-10: a dialog opened by a plain button (not a Radix Trigger) dropped
// keyboard focus to the page when it closed.
describe('closing the custom format editor', () => {
  it('puts focus back on the button that opened it', async () => {
    const { useState } = await import('react')
    function Harness() {
      const [open, setOpen] = useState(false)
      return (
        <>
          <button type="button" onClick={() => setOpen(true)}>
            Edit Remux
          </button>
          {open ? <FormatEditor format={remux} onClose={() => setOpen(false)} /> : null}
        </>
      )
    }
    render(
      <QueryClientProvider client={new QueryClient()}>
        <Harness />
      </QueryClientProvider>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Edit Remux' }))
    expect(await screen.findByRole('dialog')).toBeTruthy()
    await userEvent.keyboard('{Escape}')
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    const opener = screen.getByRole('button', { name: 'Edit Remux' })
    await waitFor(() => expect(document.activeElement).toBe(opener))
  })
})
