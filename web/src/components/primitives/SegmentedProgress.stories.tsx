import type { Meta, StoryObj } from '@storybook/react-vite'
import { SegmentedProgress } from './SegmentedProgress'

const meta: Meta<typeof SegmentedProgress> = {
  title: 'Primitives/SegmentedProgress',
  component: SegmentedProgress,
  args: { value: 0.62, segments: 12, label: 'Undertow S2E4 download', valueText: '62 percent, ETA 00:48' },
  argTypes: { value: { control: { type: 'range', min: 0, max: 1, step: 0.01 } } },
  decorators: [
    (S) => (
      <div style={{ maxWidth: 320 }}>
        <S />
      </div>
    ),
  ],
}
export default meta
type Story = StoryObj<typeof SegmentedProgress>

export const Downloading: Story = {}
export const Empty: Story = { args: { value: 0, label: 'Nothing downloading' } }
export const Complete: Story = { args: { value: 1, tone: 'ok', label: 'Imported' } }
export const DiskMeter: Story = {
  args: { value: 0.775, segments: 16, tone: 'brass', label: 'Disk /media used' },
}
export const HeroStrip: Story = {
  args: { value: 0.47, segments: 32, height: 12, gap: 3, label: 'Library on disk' },
}
export const Failed: Story = { args: { value: 0.3, tone: 'error', label: 'Import failed at 30 percent' } }
