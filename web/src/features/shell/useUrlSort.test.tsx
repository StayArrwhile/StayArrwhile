import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { act, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { useUrlSort } from './useUrlSort'

function Two() {
  const [mine, setMine] = useUrlSort()
  const [defs, setDefs] = useUrlSort(null, undefined, 'def')
  return (
    <>
      <p>yours: {mine ? `${mine.key} ${mine.dir}` : 'none'}</p>
      <p>definitions: {defs ? `${defs.key} ${defs.dir}` : 'none'}</p>
      <button type="button" onClick={() => setDefs({ key: 'name', dir: 'desc' })}>
        Sort definitions
      </button>
      <button type="button" onClick={() => setMine({ key: 'priority', dir: 'asc' })}>
        Sort yours
      </button>
    </>
  )
}

// 137 W1-17: the Indexers page's two tables shared one ?sort.
describe('useUrlSort with a prefix', () => {
  it("keeps a second table's sort apart from the first's", async () => {
    const root = createRootRoute({ component: Two })
    const router = createRouter({
      routeTree: root,
      history: createMemoryHistory({ initialEntries: ['/indexers?sort=name&dir=asc'] }),
    })
    await router.load()
    render(<RouterProvider router={router} />)
    expect(screen.getByText('yours: name asc')).toBeTruthy()
    expect(screen.getByText('definitions: none')).toBeTruthy()
    await act(async () => screen.getByRole('button', { name: 'Sort definitions' }).click())
    expect(await screen.findByText('definitions: name desc')).toBeTruthy()
    expect(screen.getByText('yours: name asc')).toBeTruthy()
    await act(async () => screen.getByRole('button', { name: 'Sort yours' }).click())
    expect(await screen.findByText('yours: priority asc')).toBeTruthy()
    expect(screen.getByText('definitions: name desc')).toBeTruthy()
    expect(router.state.location.search).toMatchObject({
      sort: 'priority',
      dir: 'asc',
      defSort: 'name',
      defDir: 'desc',
    })
  })
})
