import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { useState } from 'react'
import { MotionPreference } from '@/lib/motion'
import { Button } from './Button'
import { DataTable, type Column } from './DataTable'
import { sortRows, type SortState } from './sorting'
import { Dial } from './Dial'
import { SegmentedProgress } from './SegmentedProgress'
import { StatusPill } from './StatusPill'
import { Stepper } from './Stepper'
import { Switch } from './Switch'

const dir = join(__dirname)

describe('stories', () => {
  // Phase 1: every primitive has a story.
  const components = readdirSync(dir)
    .filter((f) => f.endsWith('.tsx') && !f.includes('.stories.') && !f.includes('.test.'))
    .map((f) => f.replace('.tsx', ''))
    .filter((c) => c !== 'icons')
  const stories = readdirSync(dir)
    .filter((f) => f.endsWith('.stories.tsx'))
    .map((f) => readFileSync(join(dir, f), 'utf8'))
    .join('\n')
  it.each(components)('%s appears in a story', (c) => {
    expect(stories).toMatch(new RegExp(`from '\\./${c}'`))
  })
})

describe('Dial', () => {
  it('is a labelled meter', () => {
    render(<Dial value={52} label="Throughput" valueText="52 MB/s, 52 percent" />)
    const m = screen.getByRole('meter', { name: 'Throughput' })
    expect(m).toHaveAttribute('aria-valuenow', '52')
    expect(m).toHaveAttribute('aria-valuetext', '52 MB/s, 52 percent')
  })

  it('clamps out-of-range values', () => {
    render(<Dial value={140} label="x" />)
    expect(screen.getByRole('meter')).toHaveAttribute('aria-valuenow', '100')
  })

  it('swings from the rest position when motion is allowed', () => {
    render(
      <MotionPreference animate>
        <Dial value={50} label="x" />
      </MotionPreference>,
    )
    expect(screen.getByTestId('dial-needle').style.transform).toContain('rotate(-135deg)')
  })

  it('jumps straight to the value when motion is off (reduced motion)', () => {
    render(
      <MotionPreference animate={false}>
        <Dial value={50} label="x" />
      </MotionPreference>,
    )
    // 50% of a 270° sweep from −135° is 0°.
    expect(screen.getByTestId('dial-needle').style.transform).toMatch(/rotate\(0deg\)|none/)
  })
})

describe('SegmentedProgress', () => {
  it('fills the right number of segments and reports percent', () => {
    const { container } = render(<SegmentedProgress value={0.62} segments={12} label="Download" />)
    expect(screen.getByRole('progressbar', { name: 'Download' })).toHaveAttribute('aria-valuenow', '62')
    expect(container.querySelectorAll('[data-on]')).toHaveLength(7)
  })
})

describe('StatusPill', () => {
  it('always carries a symbol and a word', () => {
    render(<StatusPill tone="warn">Wanted</StatusPill>)
    expect(screen.getByText('▲')).toHaveAttribute('aria-hidden', 'true')
    expect(screen.getByText('Wanted')).toBeVisible()
  })
})

describe('Stepper', () => {
  function Harness() {
    const [v, setV] = useState(900)
    return (
      <Stepper
        options={[300, 900, 1800]}
        value={v}
        onChange={setV}
        format={(s) => `${s / 60} min`}
        label="RSS sync interval"
        decreaseLabel="Run RSS sync more often"
        increaseLabel="Run RSS sync less often"
      />
    )
  }
  it('steps through the allowed options and stops at the ends', async () => {
    render(<Harness />)
    const more = screen.getByRole('button', { name: 'Run RSS sync less often' })
    await userEvent.click(more)
    expect(screen.getByText('30 min')).toBeInTheDocument()
    expect(more).toHaveAttribute('aria-disabled', 'true')
    await userEvent.click(more)
    expect(screen.getByText('30 min')).toBeInTheDocument()
  })
})

describe('Switch', () => {
  it('is a real switch with a name and toggles by keyboard', async () => {
    function H() {
      const [on, setOn] = useState(false)
      return <Switch checked={on} onCheckedChange={setOn} label="Hardlinks" />
    }
    render(<H />)
    const sw = screen.getByRole('switch', { name: 'Hardlinks' })
    expect(sw).toHaveAttribute('aria-checked', 'false')
    sw.focus()
    await userEvent.keyboard(' ')
    expect(sw).toHaveAttribute('aria-checked', 'true')
  })
})

// Field notes item 6: a busy button used to look exactly like an idle one.
describe('Button busy', () => {
  it('shows a spinner and the busy label, says it, and blocks clicks', async () => {
    const clicked = vi.fn()
    const { rerender } = render(
      <Button busyLabel="Adding…" onClick={clicked}>
        Add and search
      </Button>,
    )
    expect(screen.getByRole('button', { name: 'Add and search' })).not.toHaveAttribute('aria-busy')
    rerender(
      <Button busy busyLabel="Adding…" onClick={clicked}>
        Add and search
      </Button>,
    )
    const b = screen.getByRole('button', { name: 'Adding…' })
    expect(b).toHaveAttribute('aria-busy', 'true')
    expect(b.querySelector('svg')).not.toBeNull()
    await userEvent.click(b)
    expect(clicked).not.toHaveBeenCalled()
    await waitFor(() => expect(document.querySelector('[data-announcer]')).toHaveTextContent('Adding…'))
  })

  it('keeps the spinner still when motion is reduced', () => {
    render(
      <MotionPreference animate={false}>
        <Button busy>Save</Button>
      </MotionPreference>,
    )
    const svg = screen.getByRole('button', { name: 'Save' }).querySelector('svg')!
    expect(svg.getAttribute('class')).not.toContain('animate-spin')
  })
})

describe('DataTable sorting (field-notes item 19)', () => {
  type Row = { name: string; size: number | null }
  const rows: Row[] = [
    { name: 'Wren 10', size: 3 },
    { name: 'Copper 2', size: null },
    { name: 'Copper 10', size: 9 },
  ]
  const cols: Column<Row>[] = [
    { key: 'name', header: 'Title', render: (r) => r.name, sort: (r) => r.name },
    {
      key: 'size',
      header: 'Size',
      numeric: true,
      render: (r) => r.size ?? '—',
      sort: (r) => r.size,
      sortFirst: 'desc',
    },
    { key: 'x', header: 'Actions', srHeader: true, render: () => null },
  ]
  const names = () =>
    screen
      .getAllByRole('row')
      .slice(1)
      .map((r) => r.querySelector('td')?.textContent)

  it('headings are buttons; a click sorts, another reverses, with aria-sort and ▲/▼', async () => {
    render(<DataTable caption="Films" columns={cols} rows={rows} rowKey={(r) => r.name} />)
    const title = screen.getByRole('button', { name: /Title/ })
    expect(screen.getByRole('columnheader', { name: /Title/ })).not.toHaveAttribute('aria-sort')
    await userEvent.click(title)
    expect(names()).toEqual(['Copper 2', 'Copper 10', 'Wren 10'])
    const th = screen.getByRole('columnheader', { name: /Title/ })
    expect(th).toHaveAttribute('aria-sort', 'ascending')
    expect(th).toHaveTextContent('▲')
    expect(th).toHaveTextContent('sorted ascending')
    await userEvent.click(title)
    expect(names()).toEqual(['Wren 10', 'Copper 10', 'Copper 2'])
    expect(screen.getByRole('columnheader', { name: /Title/ })).toHaveAttribute('aria-sort', 'descending')
    // A numeric column starts biggest first; empty values stay last.
    await userEvent.click(screen.getByRole('button', { name: /Size/ }))
    expect(names()).toEqual(['Copper 10', 'Wren 10', 'Copper 2'])
    expect(screen.getByRole('columnheader', { name: /Title/ })).not.toHaveAttribute('aria-sort')
    // Columns without sort keep a plain heading.
    expect(screen.queryByRole('button', { name: /Actions/ })).toBeNull()
  })

  it('follows a sort the page keeps (the address) and reports clicks', async () => {
    function Kept() {
      const [s, setS] = useState<SortState | null>({ key: 'size', dir: 'asc' })
      return (
        <DataTable
          caption="Films"
          columns={cols}
          rows={rows}
          rowKey={(r) => r.name}
          sort={s}
          onSortChange={setS}
        />
      )
    }
    render(<Kept />)
    expect(names()).toEqual(['Wren 10', 'Copper 10', 'Copper 2'])
    await userEvent.click(screen.getByRole('button', { name: /Size/ }))
    expect(names()).toEqual(['Copper 10', 'Wren 10', 'Copper 2'])
  })

  it('leaves rows alone when the server sorted them', () => {
    render(
      <DataTable
        caption="F"
        columns={cols}
        rows={rows}
        rowKey={(r) => r.name}
        sort={{ key: 'name', dir: 'asc' }}
        sortedRows
      />,
    )
    expect(names()).toEqual(['Wren 10', 'Copper 2', 'Copper 10'])
  })

  it('sorts numbers inside words naturally', () => {
    expect(sortRows(['b10', 'b2', 'a'], (x) => x, 'asc')).toEqual(['a', 'b2', 'b10'])
  })
})

// 137 W1-11: a switch disabled while its own save ran lost keyboard focus to the page.
describe('Switch while its save runs', () => {
  it('keeps keyboard focus, says it is busy, and waits', async () => {
    const changes: boolean[] = []
    function Harness() {
      const [on, setOn] = useState(false)
      const [pending, setPending] = useState(false)
      return (
        <Switch
          checked={on}
          pending={pending}
          label="Grabbed to Discord"
          onCheckedChange={(v) => {
            changes.push(v)
            setOn(v)
            setPending(true)
          }}
        />
      )
    }
    render(<Harness />)
    const sw = screen.getByRole('switch', { name: 'Grabbed to Discord' })
    sw.focus()
    await userEvent.keyboard(' ')
    expect(changes).toEqual([true])
    expect(sw).toHaveAttribute('aria-disabled', 'true')
    expect(document.activeElement).toBe(sw)
    await userEvent.keyboard(' ')
    expect(changes).toEqual([true])
  })
})
