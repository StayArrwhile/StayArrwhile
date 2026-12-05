import type { Meta, StoryObj } from '@storybook/react-vite'
import { HeroBackdrop } from './HeroBackdrop'

const meta: Meta<typeof HeroBackdrop> = {
  title: 'Primitives/HeroBackdrop',
  component: HeroBackdrop,
  parameters: { layout: 'fullscreen' },
  args: { minHeight: 520, label: 'Hero' },
}
export default meta
type Story = StoryObj<typeof HeroBackdrop>

const Title = ({ eyebrow, title }: { eyebrow: string; title: string }) => (
  <div className="flex flex-1 flex-col justify-end gap-3 p-8">
    <span className="font-mono text-xs uppercase tracking-[0.16em] text-teal">{eyebrow}</span>
    <h1 className="type-display m-0 text-[72px]">{title}</h1>
  </div>
)

export const Sun: Story = {
  args: { art: 'sun' },
  render: (a) => (
    <HeroBackdrop {...a}>
      <Title eyebrow="↓ Now arriving · Series · S2E4" title="Undertow" />
    </HeroBackdrop>
  ),
}

export const IdleRings: Story = {
  args: { art: 'rings', ground: 'bands', sun: { right: '34%', top: 96, size: 260 } },
  render: (a) => (
    <HeroBackdrop {...a}>
      <Title eyebrow="○ Nothing monitored yet" title="Clear skies" />
    </HeroBackdrop>
  ),
}

export const Plain: Story = {
  args: { art: 'none', minHeight: 250 },
  render: (a) => (
    <HeroBackdrop {...a}>
      <Title eyebrow="Step 5 of 6" title="Where it lives" />
    </HeroBackdrop>
  ),
}

/** The Artist hero (phase 8): the sun disc is hidden below the phone breakpoint. */
export const SunHiddenOnPhone: Story = {
  args: { art: 'sun', sunClassName: 'hidden phone:block' },
  render: (a) => (
    <HeroBackdrop {...a}>
      <Title eyebrow="Music · Artist · Monitored" title="The Northern Arc" />
    </HeroBackdrop>
  ),
}
