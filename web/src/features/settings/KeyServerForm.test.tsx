import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/api/client'
import { KeyServerForm } from './MediaServers'

afterEach(() => vi.restoreAllMocks())

function answer(problem: Record<string, unknown>) {
  return vi.spyOn(api, 'POST').mockResolvedValue({
    error: { status: 422, ...problem },
    response: new Response(null, { status: 422 }),
  } as never)
}

const show = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <KeyServerForm kind="jellyfin" />
    </QueryClientProvider>,
  )

// What ConnectJellyfin answers when the username or password is empty.
const noKey = {
  title: 'Add an API key',
  detail: "Jellyfin needs an API key, or an administrator's username and password.",
  fields: [{ field: 'apiKey', message: 'Add an API key, or sign in as an administrator.' }],
}

describe('Connect Jellyfin as an administrator (137 W1-8)', () => {
  it('says what the empty password box needs', async () => {
    const post = answer(noKey)
    show()
    await userEvent.click(screen.getByRole('button', { name: 'Admin username and password' }))
    await userEvent.type(screen.getByLabelText('Server URL'), 'http://127.0.0.1:8096')
    await userEvent.type(screen.getByLabelText('Username'), 'admin')
    await userEvent.click(screen.getByRole('button', { name: 'Test and save' }))
    await waitFor(() => expect(post).toHaveBeenCalled())
    expect(await screen.findByText('Type that administrator’s password.')).toBeTruthy()
    expect(screen.queryByText('Type the username of a Jellyfin administrator.')).toBeNull()
  })

  it('says a problem no box speaks for under the form', async () => {
    answer({
      title: 'Jellyfin refused the sign-in',
      detail: 'Check the username and password.',
      fields: [{ field: 'apiKey', message: 'x' }],
    })
    show()
    await userEvent.click(screen.getByRole('button', { name: 'Admin username and password' }))
    await userEvent.type(screen.getByLabelText('Server URL'), 'http://127.0.0.1:8096')
    await userEvent.type(screen.getByLabelText('Username'), 'admin')
    await userEvent.type(screen.getByLabelText('Password'), 'secret')
    await userEvent.click(screen.getByRole('button', { name: 'Test and save' }))
    expect(await screen.findByText(/Check the username and password/)).toBeTruthy()
  })
})
