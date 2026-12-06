import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { proxiesFrom, proxiesText } from './proxyList'
import { TrustedProxiesField } from './TrustedProxiesField'

function Harness({
  start = [] as string[],
  setBy,
  error,
}: {
  start?: string[]
  setBy?: string
  error?: string
}) {
  const [list, setList] = useState<string[]>(start)
  return (
    <>
      <TrustedProxiesField value={list} onChange={setList} setBy={setBy} error={error} />
      <button type="button" onClick={() => setList(start)}>
        Discard changes
      </button>
      <button type="button" onClick={() => setList(['172.18.0.0/16'])}>
        Saved
      </button>
      <pre data-testid="list">{JSON.stringify(list)}</pre>
    </>
  )
}

describe('the trusted proxies list', () => {
  it('reads entries separated by commas or spaces', () => {
    expect(proxiesFrom(' 172.18.0.0/16,192.0.2.10  fd00::5,, ')).toEqual([
      '172.18.0.0/16',
      '192.0.2.10',
      'fd00::5',
    ])
    expect(proxiesFrom('')).toEqual([])
    expect(proxiesText(['172.18.0.0/16', '192.0.2.10'])).toBe('172.18.0.0/16, 192.0.2.10')
  })

  it('is a labelled field that keeps the text as typed', async () => {
    render(<Harness />)
    const field = screen.getByRole('textbox', { name: 'Trusted proxies' })
    expect(field).toHaveAccessibleDescription(/your proxy's own address .* such as 172\.30\.0\.2/)
    expect(field).toHaveAccessibleDescription(/a Docker network's range also holds its gateway/)
    await userEvent.type(field, '172.18.0.5/16, ')
    expect(field).toHaveValue('172.18.0.5/16, ')
    await userEvent.type(field, '192.0.2.10')
    expect(screen.getByTestId('list')).toHaveTextContent('["172.18.0.5/16","192.0.2.10"]')
  })

  it('follows the list when it changes from outside', async () => {
    render(<Harness start={['192.0.2.10']} />)
    const field = screen.getByRole('textbox', { name: 'Trusted proxies' })
    expect(field).toHaveValue('192.0.2.10')
    await userEvent.type(field, ', 172.18.0.5/16')
    await userEvent.click(screen.getByRole('button', { name: 'Discard changes' }))
    expect(field).toHaveValue('192.0.2.10')
    // A save that tidied what was typed shows the tidied list.
    await userEvent.click(screen.getByRole('button', { name: 'Saved' }))
    expect(field).toHaveValue('172.18.0.0/16')
  })

  it("says when an environment variable sets it, and can't be edited here", () => {
    render(<Harness start={['172.18.0.0/16']} setBy="STAYARR_TRUSTED_PROXIES" />)
    const field = screen.getByRole('textbox', { name: 'Trusted proxies' })
    expect(field).toBeDisabled()
    expect(field).toHaveAccessibleDescription(
      /Set by STAYARR_TRUSTED_PROXIES, and used while the switch above is on/,
    )
  })

  it('shows why a list was refused', () => {
    render(<Harness start={['0.0.0.0/0']} error="0.0.0.0/0 trusts every address." />)
    const field = screen.getByRole('textbox', { name: 'Trusted proxies' })
    expect(field).toBeInvalid()
    expect(field).toHaveAccessibleDescription(/trusts every address/)
  })
})
