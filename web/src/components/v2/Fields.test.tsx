import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { RadioList, TextBox } from './Fields'

describe('TextBox', () => {
  it('is named by its label, with help and a problem read with it', () => {
    render(<TextBox label="Name" help="What the list calls it." error="Already taken." />)
    const box = screen.getByRole('textbox', { name: 'Name' })
    expect(box).toHaveAttribute('aria-invalid', 'true')
    expect(box).toHaveAccessibleDescription('Already taken. What the list calls it.')
  })

  it('a hidden label still names it', () => {
    render(<TextBox label="Site address" hideLabel />)
    expect(screen.getByRole('textbox', { name: 'Site address' })).toBeInTheDocument()
    expect(screen.getByText('Site address')).toHaveClass('sr-only')
  })
})

function Choices() {
  const [v, setV] = useState('a')
  return (
    <RadioList
      legend="Site address"
      value={v}
      onChange={setV}
      choices={[
        { value: 'a', label: 'a.example' },
        { value: 'other', label: 'Another address' },
      ]}
    >
      {v === 'other' ? <TextBox label="Site address" hideLabel /> : null}
    </RadioList>
  )
}

describe('RadioList', () => {
  it('a group named by its legend, the first chosen, a choice opening its field', async () => {
    render(<Choices />)
    expect(screen.getByRole('group', { name: 'Site address' })).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: 'a.example' })).toBeChecked()
    expect(screen.queryByRole('textbox')).toBeNull()
    await userEvent.click(screen.getByText('Another address'))
    expect(screen.getByRole('radio', { name: 'Another address' })).toBeChecked()
    expect(screen.getByRole('textbox', { name: 'Site address' })).toBeInTheDocument()
  })
})

it('both are drawn in a story', () => {
  const s = readFileSync(join(__dirname, 'Fields.stories.tsx'), 'utf8')
  expect(s).toMatch(/<TextBox[\s/>]/)
  expect(s).toMatch(/<RadioList[\s/>]/)
})
