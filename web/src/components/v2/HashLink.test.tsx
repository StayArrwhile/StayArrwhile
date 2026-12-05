import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { HashLink } from './HashLink'
import { OnThisPage } from './Settings'

describe('HashLink (item 94)', () => {
  let base: HTMLBaseElement
  beforeEach(() => {
    window.history.replaceState(null, '', '/stay/settings/connections?x=1')
    base = document.createElement('base')
    base.href = '/stay/'
    document.head.appendChild(base)
  })
  afterEach(() => {
    base.remove()
    window.history.replaceState(null, '', '/')
  })

  it("points at this page, not the <base href>'s Home", () => {
    render(<OnThisPage items={[{ id: 'media-servers', label: 'Media servers' }]} />)
    const a = screen.getByRole('link', { name: 'Media servers' }) as HTMLAnchorElement
    expect(a.getAttribute('href')).toBe('/stay/settings/connections?x=1#media-servers')
    expect(new URL(a.href).pathname).toBe('/stay/settings/connections')
  })

  it('moves to the fragment in place and focuses a focusable target', () => {
    render(
      <>
        <HashLink to="main">Skip to content</HashLink>
        <main id="main" tabIndex={-1}>
          page
        </main>
      </>,
    )
    fireEvent.click(screen.getByRole('link', { name: 'Skip to content' }))
    expect(window.location.pathname).toBe('/stay/settings/connections')
    expect(window.location.hash).toBe('#main')
    expect(document.activeElement).toBe(screen.getByRole('main'))
  })

  it('leaves a modified click to the browser', () => {
    render(<HashLink to="x">There</HashLink>)
    const a = screen.getByRole('link', { name: 'There' })
    let prevented: boolean | undefined
    const seen = (e: Event) => {
      prevented = e.defaultPrevented
      e.preventDefault() // jsdom can't open another document
    }
    window.addEventListener('click', seen)
    a.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, ctrlKey: true }))
    window.removeEventListener('click', seen)
    expect(prevented).toBe(false)
  })
})
