import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  RouterProvider,
} from '@tanstack/react-router'
import { act, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { useHashTarget } from './useHashTarget'

/** A page whose group only appears once its data has "arrived". */
function Slow() {
  const [ready, setReady] = useState(false)
  return (
    <>
      <button type="button" onClick={() => setReady(true)}>
        Data arrives
      </button>
      {ready ? <section id="naming">Naming</section> : null}
    </>
  )
}

function Shell() {
  useHashTarget()
  return <Outlet />
}

describe('useHashTarget (v0.3.3)', () => {
  it('scrolls to the group named in the address once it has rendered', async () => {
    const scrolled = vi.fn()
    Element.prototype.scrollIntoView = scrolled
    const root = createRootRoute({ component: Shell })
    const page = createRoute({ getParentRoute: () => root, path: '/settings/media', component: Slow })
    const router = createRouter({
      routeTree: root.addChildren([page]),
      history: createMemoryHistory({ initialEntries: ['/settings/media#naming'] }),
    })
    render(<RouterProvider router={router} />)
    const arrive = await screen.findByRole('button', { name: 'Data arrives' })
    expect(scrolled).not.toHaveBeenCalledWith({ block: 'start' })
    await act(async () => arrive.click())
    expect(scrolled).toHaveBeenCalledWith({ block: 'start' })
    expect(scrolled.mock.contexts.at(-1)).toBe(document.getElementById('naming'))
  })
})
