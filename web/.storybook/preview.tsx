import type { Preview } from '@storybook/react-vite'
import { MotionPreference } from '../src/lib/motion'
import '../src/styles/index.css'

const preview: Preview = {
  parameters: {
    layout: 'padded',
    backgrounds: { disable: true },
    // Every story is checked with axe; violations fail the a11y panel.
    a11y: { test: 'error' },
  },
  globalTypes: {
    motion: {
      description: 'Animate dials (the owner setting)',
      toolbar: { title: 'Motion', items: ['on', 'off'], dynamicTitle: true },
    },
  },
  initialGlobals: { motion: 'on' },
  decorators: [
    (Story, ctx) => (
      <MotionPreference animate={ctx.globals.motion !== 'off'}>
        <div style={{ background: 'var(--bg)', color: 'var(--text)', padding: 24, minHeight: '100vh' }}>
          <Story />
        </div>
      </MotionPreference>
    ),
  ],
}

export default preview
