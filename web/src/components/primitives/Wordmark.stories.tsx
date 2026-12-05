import type { Meta, StoryObj } from '@storybook/react-vite'
import { BrandLockup, Logo, Wordmark } from './Wordmark'

const meta: Meta<typeof Wordmark> = { title: 'Primitives/Wordmark', component: Wordmark }
export default meta
type Story = StoryObj<typeof Wordmark>

/** The header: the sofa on its wave beside the name (F28). "arr" and the anchor-i stay house brass whatever the accent. */
export const Header: Story = {
  render: () => (
    <span className="flex items-center gap-2.5 text-text">
      <Logo height={20} />
      <Wordmark size={20} />
    </span>
  ),
}
export const Large: Story = { args: { size: 64 } }

/** The sofa on its wave; its lines thicken as it shrinks. */
export const SmallMark: Story = {
  render: () => (
    <span className="flex items-end gap-4">
      <Logo height={14} />
      <Logo height={20} />
      <Logo height={32} />
      <Logo height={64} />
    </span>
  ),
}

/** The stacked lockup with the tagline: sign-in, and the setup wizard's rail. */
export const Stacked: Story = {
  render: () => <BrandLockup tagline />,
}
