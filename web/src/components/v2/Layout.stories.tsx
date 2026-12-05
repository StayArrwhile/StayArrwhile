import type { Meta, StoryObj } from '@storybook/react-vite'
import { DividedGrid } from './DividedGrid'
import { HashLink } from './HashLink'

// Layout helpers (v0.4.1): cells set apart by hairlines (item 99), and a
// link to a place on this page that works under a URL base (item 94).
const meta: Meta = { title: 'Version 2/Layout', parameters: { layout: 'padded' } }
export default meta
type Story = StoryObj

function Cell({ name, note }: { name: string; note: string }) {
  return (
    <div className="flex flex-col gap-1 p-4">
      <span className="font-semibold">{name}</span>
      <span className="t-small">{note}</span>
    </div>
  )
}

const servers = [
  { name: 'Harbour Plex', note: '● Reachable · Plex 1.41' },
  { name: 'JF-HALYARD', note: '● Reachable · Jellyfin 10.10' },
  { name: 'EMBY-SKERRY', note: '○ Not connected · optional' },
]

/** One, two and three cells in a two-column grid: one fills the row, an odd last cell spans it. */
export const DividedCells: Story = {
  render: () => (
    <div className="flex max-w-[900px] flex-col gap-6">
      {[1, 2, 3].map((n) => (
        <section key={n} className="flex flex-col gap-2">
          <h2 className="t-label m-0">
            {n} {n === 1 ? 'cell' : 'cells'}
          </h2>
          <DividedGrid cols={{ phone: 2 }}>
            {servers.slice(0, n).map((s) => (
              <Cell key={s.name} {...s} />
            ))}
          </DividedGrid>
        </section>
      ))}
      <section className="flex flex-col gap-2">
        <h2 className="t-label m-0">A list (one column)</h2>
        <DividedGrid as="ul" rounded="md">
          {servers.map((s) => (
            <li key={s.name}>
              <Cell {...s} />
            </li>
          ))}
        </DividedGrid>
      </section>
    </div>
  ),
}

/** A link to a group further down this page. */
export const LinkOnThisPage: Story = {
  render: () => (
    <div className="flex flex-col gap-4">
      <HashLink to="far-group" className="tap self-start text-sm font-semibold">
        Go to the far group
      </HashLink>
      <div className="h-[120vh]" />
      <section id="far-group" className="t-section">
        The far group
      </section>
    </div>
  ),
}
