import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { EmptiedNote } from './EmptiedNote'

describe('what Empty now did (item 177)', () => {
  it('counts the empty folders it took with the files', () => {
    render(<EmptiedNote result={{ removed: 3, folders: 2 }} />)
    expect(screen.getByRole('status')).toHaveTextContent('● Removed 3 files and 2 empty folders.')
  })

  it('says one file, and leaves folders out when none went', () => {
    render(<EmptiedNote result={{ removed: 1, folders: 0 }} />)
    expect(screen.getByRole('status')).toHaveTextContent(/^● Removed 1 file\.$/)
  })

  it('says so in words when only folders went', () => {
    render(<EmptiedNote result={{ removed: 0, folders: 1 }} />)
    expect(screen.getByRole('status')).toHaveTextContent('● Removed no files and 1 empty folder.')
  })
})
