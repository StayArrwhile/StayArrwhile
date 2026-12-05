import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { HrefLink } from './LibraryRows'

describe('HrefLink (138 W2-5)', () => {
  it('keeps the query and the place on the page', async () => {
    const root = createRootRoute({
      component: () => (
        <>
          <HrefLink href="/settings/autopilot#vpn">Open the VPN guard</HrefLink>
          <HrefLink href="/films?state=wanted">Wanted films</HrefLink>
        </>
      ),
    })
    const router = createRouter({ routeTree: root, history: createMemoryHistory({ initialEntries: ['/'] }) })
    await router.load()
    render(<RouterProvider router={router} />)
    expect(screen.getByRole('link', { name: 'Open the VPN guard' }).getAttribute('href')).toBe(
      '/settings/autopilot#vpn',
    )
    expect(screen.getByRole('link', { name: 'Wanted films' }).getAttribute('href')).toBe(
      '/films?state=wanted',
    )
  })
})
