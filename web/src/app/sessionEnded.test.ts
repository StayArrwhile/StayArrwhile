import { QueryClient } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { ApiError } from '@/api/client'
import { sessionEnded, type AppRouter } from './sessionEnded'

function fakeRouter(pathname: string) {
  const navigate = vi.fn()
  const r = { state: { location: { pathname, href: `${pathname}?x=1` } }, navigate } as unknown as AppRouter
  return { r, navigate }
}

const problem = (status: number) =>
  new ApiError(status, { type: 'about:blank', title: 'Please sign in', status, detail: '' })

const nobody = async () => null

describe('sessionEnded (item 98)', () => {
  it('a 401 with nobody signed in goes to sign-in, saying the session ended, and back after', async () => {
    const { r, navigate } = fakeRouter('/films')
    await sessionEnded(new QueryClient(), () => r, nobody)(problem(401))
    expect(navigate).toHaveBeenCalledWith({
      to: '/login',
      search: { next: '/films?x=1', reason: 'expired' },
      replace: true,
    })
  })

  it('a 401 while still signed in (a wrong password on Account) stays put', async () => {
    const { r, navigate } = fakeRouter('/account')
    await sessionEnded(
      new QueryClient(),
      () => r,
      async () => ({ id: 1 }),
    )(problem(401))
    expect(navigate).not.toHaveBeenCalled()
  })

  it('leaves sign-in, setup and other errors alone', async () => {
    for (const [path, err] of [
      ['/login', problem(401)],
      ['/setup', problem(401)],
      ['/films', problem(403)],
      ['/films', new Error('offline')],
    ] as const) {
      const { r, navigate } = fakeRouter(path)
      await sessionEnded(new QueryClient(), () => r, nobody)(err)
      expect(navigate).not.toHaveBeenCalled()
    }
  })
})
