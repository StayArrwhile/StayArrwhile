import type { Meta, StoryObj } from '@storybook/react-vite'
import { useState } from 'react'
import { Button } from './Button'
import { Dial } from './Dial'

const meta: Meta<typeof Dial> = {
  title: 'Primitives/Dial',
  component: Dial,
  args: {
    value: 52,
    size: 96,
    ticks: 11,
    tone: 'progress',
    label: 'Throughput',
    valueText: '52 MB/s, 52 percent',
  },
  argTypes: { value: { control: { type: 'range', min: 0, max: 100 } } },
}
export default meta
type Story = StoryObj<typeof Dial>

export const Gauge: Story = {}
export const Idle: Story = { args: { value: 0, idle: true, label: 'Queue', valueText: 'Idle' } }
export const Full: Story = {
  args: { value: 100, tone: 'ok', label: 'Indexers', valueText: '5 of 5 healthy' },
}
export const DiskBrass: Story = {
  args: { value: 77.5, tone: 'brass', label: 'Disk /media', valueText: '6.2 of 8.0 TB used' },
}
export const Warning: Story = {
  args: { value: 92, tone: 'warn', label: 'Disk /media', valueText: '92 percent full' },
}

export const LargeSetup: Story = {
  args: {
    value: 40,
    size: 180,
    ticks: 21,
    tone: 'brass',
    label: 'Setup progress',
    valueText: '2 of 5 steps',
  },
  render: (a) => (
    <Dial {...a}>
      <span
        aria-hidden="true"
        className="absolute inset-x-0 bottom-[18px] text-center font-mono text-[26px] font-semibold text-teal"
      >
        2<span className="text-xs text-muted"> / 5</span>
      </span>
    </Dial>
  ),
}

export const Barometer: Story = {
  args: {
    value: 0,
    size: 220,
    ticks: 21,
    variant: 'barometer',
    idle: true,
    label: 'Library pressure',
    valueText: 'No reading yet',
  },
}

/** Click to move the needle: it swings on a spring, or jumps when motion is off (toolbar) or reduced (OS). */
export const Interactive: Story = {
  render: function Render(a) {
    const [v, setV] = useState(20)
    return (
      <div className="flex items-center gap-6">
        <Dial {...a} value={v} size={180} ticks={21} />
        <Button variant="secondary" onClick={() => setV((x) => (x >= 90 ? 10 : x + 30))}>
          Move needle
        </Button>
        <span className="font-mono text-teal">{v}%</span>
      </div>
    )
  },
}
