import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { FileFactsStatus } from '@/api/system'
import { FileDetails } from './FileDetails'
import { fileDetailsWords } from './words'

const reading: FileFactsStatus = {
  state: 'reading',
  paused: false,
  total: 4180,
  read: 120,
  failed: 2,
  pace: 'gentle',
  perMinute: 3,
  message: 'Read 120 of 4,180 files · 2 couldn’t be read',
  jobId: 9,
  ffprobe: 'ffprobe 6.1.2',
  ffprobeError: '',
}

// A stand-in server: what GET answers, and the calls Pause and Resume made.
const server = vi.hoisted(() => ({ status: null as unknown, calls: [] as string[] }))

vi.mock('@/api/system', async () => {
  const rq = await import('@tanstack/react-query')
  const key = ['system', 'file-facts'] as const
  const action = (name: 'pause' | 'resume') => () => {
    const qc = rq.useQueryClient()
    return rq.useMutation({
      mutationFn: () => {
        server.calls.push(name)
        const cur = server.status as FileFactsStatus
        server.status =
          name === 'pause'
            ? { ...cur, state: 'paused', paused: true, jobId: 0, message: 'Paused · read 120 of 4,180 files' }
            : { ...cur, state: 'reading', paused: false, message: 'Read 120 of 4,180 files' }
        return Promise.resolve(server.status as FileFactsStatus)
      },
      onSuccess: (st: FileFactsStatus) => qc.setQueryData(key, st),
    })
  }
  return {
    fileFactsQuery: rq.queryOptions({
      queryKey: key,
      queryFn: () => Promise.resolve(server.status as FileFactsStatus),
    }),
    usePauseFileFacts: action('pause'),
    useResumeFileFacts: action('resume'),
  }
})

function show() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <FileDetails />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  server.status = reading
  server.calls = []
})

describe('fileDetailsWords', () => {
  const base = { total: 4180, read: 120, failed: 2, pace: 'gentle', perMinute: 3 } as const
  it('gives every state a symbol and a word, never colour alone', () => {
    expect(fileDetailsWords({ ...base, state: 'reading' })).toMatchObject({ symbol: '◐', word: 'Reading' })
    expect(fileDetailsWords({ ...base, state: 'waiting' })).toMatchObject({ symbol: '◐', word: 'Waiting' })
    expect(fileDetailsWords({ ...base, state: 'paused' })).toMatchObject({ symbol: '○', word: 'Paused' })
    expect(fileDetailsWords({ ...base, state: 'unavailable' })).toMatchObject({
      symbol: '▲',
      word: 'ffprobe missing',
      tone: 'warn',
    })
    expect(fileDetailsWords({ ...base, state: 'idle' })).toMatchObject({ symbol: '○', word: 'Between runs' })
    expect(fileDetailsWords({ ...base, state: 'idle', read: 4178 })).toMatchObject({
      symbol: '●',
      word: 'Up to date',
      tone: 'ok',
    })
  })

  it('says the pace in plain words, and that nothing is changed', () => {
    const gentle = fileDetailsWords({ ...base, state: 'reading' })
    expect(gentle.help).toContain('3 files a minute while Background work is Gentle')
    expect(gentle.help).toContain('no file is ever changed')
    expect(fileDetailsWords({ ...base, state: 'reading', pace: 'normal', perMinute: 30 }).help).toContain(
      '30 files a minute while Background work is Normal',
    )
  })

  it('counts read and unreadable files as progress, and survives an empty library', () => {
    expect(fileDetailsWords({ ...base, state: 'reading', total: 200, read: 98, failed: 2 }).progress).toBe(
      0.5,
    )
    expect(fileDetailsWords({ ...base, state: 'idle', total: 0, read: 0, failed: 0 })).toMatchObject({
      progress: 0,
      word: 'Between runs',
    })
  })
})

describe('FileDetails', () => {
  it('shows the state, the message and the progress, with a real Pause button', async () => {
    show()
    expect(await screen.findByText('Read 120 of 4,180 files · 2 couldn’t be read')).toBeVisible()
    expect(screen.getByRole('heading', { name: 'File details' })).toBeVisible()
    expect(screen.getByRole('status')).toHaveTextContent('◐ Reading')
    const bar = screen.getByRole('progressbar', { name: 'File details read' })
    expect(bar).toHaveAttribute('aria-valuetext', '120 of 4180 files read, 2 could not be read')
    // The button's spoken name starts with the word it shows.
    const pause = screen.getByRole('button', { name: 'Pause reading file details' })
    expect(pause).toHaveTextContent('Pause')
    expect(pause.tagName).toBe('BUTTON')
  })

  it('pauses, then offers Resume, and resumes', async () => {
    const user = userEvent.setup()
    show()
    await user.click(await screen.findByRole('button', { name: 'Pause reading file details' }))
    expect(await screen.findByText('Paused · read 120 of 4,180 files')).toBeVisible()
    expect(screen.getByRole('status')).toHaveTextContent('○ Paused')
    expect(screen.queryByRole('button', { name: /Pause/ })).toBeNull()

    await user.click(screen.getByRole('button', { name: 'Resume reading file details' }))
    expect(await screen.findByRole('button', { name: 'Pause reading file details' })).toBeVisible()
    expect(server.calls).toEqual(['pause', 'resume'])
  })

  it('offers no Pause when ffprobe is missing, and says why', async () => {
    server.status = {
      ...reading,
      state: 'unavailable',
      jobId: 0,
      ffprobe: '',
      ffprobeError: 'ffprobe isn’t installed',
      message: 'ffprobe isn’t installed, so files can’t be read. Their details come from release names.',
    }
    show()
    expect(await screen.findByText(/so files can’t be read/)).toBeVisible()
    expect(screen.getByRole('status')).toHaveTextContent('▲ ffprobe missing')
    expect(screen.queryByRole('button')).toBeNull()
  })
})
