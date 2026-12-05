import { render, screen, waitFor } from '@testing-library/react'
import { ApiError } from '@/api/client'
import { TextField } from '@/components/primitives'
import { InlineProblem } from './ErrorPanel'
import { useFocusFirstInvalid } from './useFocusFirstInvalid'

function Form({ error }: { error: unknown }) {
  useFocusFirstInvalid(error)
  const e = error instanceof ApiError ? error : null
  return (
    <form>
      <TextField label="Name" defaultValue="qBittorrent" error={e?.field('name')} />
      <TextField label="Host" defaultValue="" error={e?.field('host')} />
      <InlineProblem error={error} />
    </form>
  )
}

// Field notes item 8: the field at fault was off screen and the banner
// only said "Some fields need attention".
describe('a refused save', () => {
  it('focuses the first field in error', async () => {
    const err = new ApiError(422, {
      title: 'One field needs attention',
      detail: 'Enter just the host name or address, e.g. 192.0.2.20.',
      fields: [{ field: 'host', message: 'Enter just the host name or address, e.g. 192.0.2.20.' }],
    })
    render(<Form error={err} />)
    await waitFor(() => expect(screen.getByLabelText('Host')).toHaveFocus())
  })

  it('says what failed in the banner', () => {
    const err = new ApiError(422, {
      title: 'The connection test failed',
      detail: 'qBittorrent refused the username or password.',
      fix: 'Check the host, port, user name and password, then try again. Nothing was saved.',
    })
    render(<Form error={err} />)
    expect(screen.getByRole('alert')).toHaveTextContent(
      'The connection test failed. qBittorrent refused the username or password.',
    )
    expect(screen.getByLabelText('Name')).not.toHaveFocus()
  })
})
