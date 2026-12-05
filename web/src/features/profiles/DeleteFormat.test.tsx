import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import type { CustomFormat, Profile } from '@/api/films'
import { DeleteFormat } from './DeleteFormat'
import { deleteFormatWords } from './formatWords'

afterEach(() => vi.restoreAllMocks())

const remux = { id: 3, name: 'Remux' } as unknown as CustomFormat
const vinyl = { id: 4, name: 'Vinyl' } as unknown as CustomFormat
const profile = (name: string, score?: number, id = 3) =>
  ({
    id: name.length,
    name,
    formatScores: score === undefined ? {} : { [String(id)]: score },
  }) as unknown as Profile

/** GET /profiles answers films' profiles, and ?kind=music music's. */
function serveProfiles(films: Profile[], music: Profile[], status = 200) {
  return vi.spyOn(api, 'GET').mockImplementation(((
    path: string,
    opts?: { params?: { query?: { kind?: string } } },
  ) => {
    if (path !== '/profiles') throw new Error(`unexpected GET ${path}`)
    const data = opts?.params?.query?.kind === 'music' ? music : films
    return Promise.resolve(
      status === 200
        ? { data, response: new Response(null, { status }) }
        : { error: { title: 'Server error', detail: 'It broke.' }, response: new Response(null, { status }) },
    )
  }) as never)
}

function renderDelete(format: CustomFormat) {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <DeleteFormat format={format} />
    </QueryClientProvider>,
  )
}

// 137 W1-15: Delete removed a custom format on one click, even one profiles scored.
describe('Delete a custom format', () => {
  it('names the profiles that score it, and how', () => {
    expect(
      deleteFormatWords(remux, [profile('HD-1080p', 1500), profile('Ultra-HD', -10000), profile('Any')]),
    ).toBe(
      'HD-1080p and Ultra-HD score it (HD-1080p +1500, Ultra-HD −10000). Deleting it takes it out of those profiles, and releases are judged without it.',
    )
    expect(deleteFormatWords(remux, [profile('Any')])).toBe(
      'No profile scores it, so releases are judged the same without it.',
    )
  })

  it('asks first; Keep it deletes nothing, Delete deletes', async () => {
    serveProfiles([profile('HD-1080p', 1500)], [])
    const del = vi.spyOn(api, 'DELETE').mockResolvedValue({
      data: null,
      response: new Response(null, { status: 204 }),
    } as never)
    renderDelete(remux)
    await userEvent.click(screen.getByRole('button', { name: 'Delete Remux' }))
    expect(await screen.findByRole('alertdialog', { name: 'Delete Remux?' })).toBeTruthy()
    expect(await screen.findByText(/HD-1080p scores it \(HD-1080p \+1500\)/)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Keep it' }))
    expect(del).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Delete Remux' }))
    await screen.findByText(/HD-1080p scores it/)
    await userEvent.click(await screen.findByRole('button', { name: 'Delete Remux' }))
    await waitFor(() => expect(del).toHaveBeenCalledTimes(1))
  })

  // 160 W-4 (with 151): the confirm read only the films' profiles, so a
  // format scored only by music profiles (or every format, on the Music
  // tab) was "scored by no profile", and a ban could go without a word.
  it('reads both the films’ and the music profiles', async () => {
    serveProfiles([profile('HD-1080p', -10000, 3)], [profile('Lossless', -50, 4)])
    renderDelete(vinyl)
    await userEvent.click(screen.getByRole('button', { name: 'Delete Vinyl' }))
    expect(await screen.findByText(/Lossless scores it \(Lossless −50\)/)).toBeTruthy()
    expect(screen.queryByText(/No profile scores it/)).toBeNull()
  })

  it('says it couldn’t check, and won’t delete, when the profiles can’t be read', async () => {
    serveProfiles([], [], 500)
    const del = vi.spyOn(api, 'DELETE')
    renderDelete(remux)
    await userEvent.click(screen.getByRole('button', { name: 'Delete Remux' }))
    expect(await screen.findByText(/couldn’t check which profiles score it/)).toBeTruthy()
    expect(screen.queryByText(/No profile scores it/)).toBeNull()
    const action = screen.getAllByRole('button', { name: 'Delete Remux' }).at(-1)!
    expect(action.hasAttribute('disabled')).toBe(true)
    expect(del).not.toHaveBeenCalled()
  })
})
