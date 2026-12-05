import fixtures from '@fixtures/fixtures.json'
import type { Meta, StoryObj } from '@storybook/react-vite'
import { DataTable } from './DataTable'
import type { Tone } from './cx'
import { StatusPill } from './StatusPill'

type Indexer = (typeof fixtures.indexers)[number]

const tone = (s: string): Tone =>
  s === 'healthy' ? 'ok' : s === 'slow' ? 'warn' : s === 'disabled' ? 'idle' : 'error'
const word: Record<string, string> = {
  healthy: 'Healthy',
  slow: 'Slow',
  rate_limited: 'Rate limited',
  disabled: 'Disabled',
}

const columns = [
  { key: 'name', header: 'Indexer', render: (r: Indexer) => <span className="font-semibold">{r.name}</span> },
  {
    key: 'kind',
    header: 'Type',
    render: (r: Indexer) => <span className="font-mono text-xs">{r.kind}</span>,
  },
  {
    key: 'ms',
    header: 'Latency',
    numeric: true,
    render: (r: Indexer) => ('latencyMs' in r && r.latencyMs ? `${r.latencyMs} ms` : '—'),
  },
  {
    key: 'state',
    header: 'Status',
    render: (r: Indexer) => <StatusPill tone={tone(r.state)}>{word[r.state]}</StatusPill>,
  },
]

const meta: Meta = { title: 'Primitives/DataTable' }
export default meta
type Story = StoryObj

export const Indexers: Story = {
  render: () => (
    <DataTable<Indexer>
      caption="Indexers"
      columns={columns}
      rows={fixtures.indexers}
      rowKey={(r) => r.name}
      minWidth={560}
    />
  ),
}
export const Loading: Story = {
  render: () => (
    <DataTable<Indexer>
      caption="Indexers"
      columns={columns}
      rows={[]}
      rowKey={(r) => r.name}
      loading
      minWidth={560}
    />
  ),
}
export const Empty: Story = {
  render: () => (
    <DataTable<Indexer>
      caption="Indexers"
      columns={columns}
      rows={[]}
      rowKey={(r) => r.name}
      minWidth={560}
      empty="No indexers yet. Add one so searches have somewhere to look."
    />
  ),
}

/** Field-notes item 19: click a heading to sort, again to reverse. */
export const Sortable: Story = {
  render: () => (
    <DataTable<Indexer>
      caption="Indexers"
      columns={[
        { ...columns[0]!, sort: (r: Indexer) => r.name },
        columns[1]!,
        {
          ...columns[2]!,
          sort: (r: Indexer) => ('latencyMs' in r ? (r.latencyMs ?? null) : null),
          sortFirst: 'desc',
        },
        { ...columns[3]!, sort: (r: Indexer) => r.state },
      ]}
      rows={fixtures.indexers}
      rowKey={(r) => r.name}
      minWidth={560}
    />
  ),
}
