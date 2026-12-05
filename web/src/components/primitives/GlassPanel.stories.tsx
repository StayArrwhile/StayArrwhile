import type { Meta, StoryObj } from '@storybook/react-vite'
import { GlassPanel, HairlineGrid, Panel } from './GlassPanel'
import { HeroBackdrop } from './HeroBackdrop'

const meta: Meta<typeof GlassPanel> = { title: 'Primitives/GlassPanel', component: GlassPanel }
export default meta
type Story = StoryObj<typeof GlassPanel>

export const OverArtwork: Story = {
  render: () => (
    <HeroBackdrop minHeight={320} sun={{ right: '10%', top: -60, size: 260 }} label="Example hero">
      <div className="flex flex-1 items-end p-8">
        <GlassPanel className="w-[320px]">
          <span className="type-label">Library pressure</span>
          <p className="m-0 mt-2 font-mono text-sm text-text-2">
            Glass over the backdrop: --glass with a hairline.
          </p>
        </GlassPanel>
      </div>
    </HeroBackdrop>
  ),
}

export const AdminPanel: Story = {
  render: () => (
    <Panel aria-label="Server" className="max-w-[420px]">
      <h2 className="type-section m-0">Server</h2>
      <p className="m-0 mt-2 text-sm text-text-2">Solid panel used on admin pages.</p>
    </Panel>
  ),
}

export const Hairlines: Story = {
  render: () => (
    <HairlineGrid className="max-w-[640px] grid-cols-3">
      {['Throughput', 'Queue', 'Disk'].map((t) => (
        <div key={t} className="bg-panel p-5">
          <span className="type-label">{t}</span>
        </div>
      ))}
    </HairlineGrid>
  ),
}
