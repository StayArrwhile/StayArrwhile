import type { Meta, StoryObj } from '@storybook/react-vite'
import { StatusPill, StatusText } from './StatusPill'

const meta: Meta<typeof StatusPill> = {
  title: 'Primitives/StatusPill',
  component: StatusPill,
  args: { tone: 'ok', children: 'Connected' },
}
export default meta
type Story = StoryObj<typeof StatusPill>

/** Every status has a symbol and a word, never colour alone. */
export const AllStates: Story = {
  render: () => (
    <div className="flex flex-wrap gap-3">
      <StatusPill tone="ok">On disk</StatusPill>
      <StatusPill tone="progress">Downloading 62%</StatusPill>
      <StatusPill tone="idle">Monitored</StatusPill>
      <StatusPill tone="warn">Wanted</StatusPill>
      <StatusPill tone="error">Failed</StatusPill>
      <StatusPill tone="brass" symbol="◆">
        Recommended
      </StatusPill>
      <StatusPill tone="progress" symbol="✓">
        Test passed
      </StatusPill>
    </div>
  ),
}
export const Ok: Story = {}
export const Warn: Story = { args: { tone: 'warn', children: '0 connected' } }
export const Error: Story = { args: { tone: 'error', children: 'Rate limited · retry 14:20' } }
export const Text: Story = {
  render: () => (
    <div className="flex flex-col gap-2">
      <StatusText tone="ok">Saved · 10:41</StatusText>
      <StatusText tone="brass" symbol="◐">
        Unsaved changes
      </StatusText>
      <StatusText tone="idle">Arrives in phase 2</StatusText>
    </div>
  ),
}
