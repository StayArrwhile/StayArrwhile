import fixtures from '@fixtures/fixtures.json'
import type { Meta, StoryObj } from '@storybook/react-vite'
import { useState } from 'react'
import { Button } from './Button'
import { ConnectionCard } from './ConnectionCard'
import { HairlineGrid } from './GlassPanel'
import { SegmentedNav } from './Tabs'
import { PatternView, TokenChip } from './TokenChip'
import { WizardRail, type StepState } from './WizardRail'

const meta: Meta = { title: 'Primitives/Wizard, connections, tokens' }
export default meta
type Story = StoryObj

const labels = [
  'Welcome & owner account',
  'Media server',
  'Download clients',
  'Bring your library',
  'Paths & naming',
  'Ready',
]

export const WizardRailStates: Story = {
  render: function R() {
    const [cur, setCur] = useState(2)
    const state = (i: number): StepState =>
      i === cur ? 'current' : i < cur ? 'done' : i === 3 ? 'later' : 'todo'
    return (
      <div className="w-[312px] bg-sidebar p-4">
        <WizardRail steps={labels.map((label, i) => ({ label, state: state(i) }))} onSelect={setCur} />
      </div>
    )
  },
}

export const ConnectionCards: Story = {
  render: function R() {
    const [tested, setTested] = useState(false)
    return (
      <HairlineGrid className="max-w-[760px] grid-cols-2">
        {fixtures.clients.map((c) => (
          <ConnectionCard
            key={c.name}
            name={c.name}
            kind={c.kind}
            status={
              tested
                ? { tone: 'progress', text: 'Test passed', symbol: '✓' }
                : { tone: 'ok', text: 'Connected' }
            }
            rows={[
              { k: 'host', v: c.host },
              { k: 'speed', v: c.speed },
            ]}
            actions={
              <Button variant="secondary" size="sm" onClick={() => setTested(true)}>
                Test connection
              </Button>
            }
          />
        ))}
        <ConnectionCard
          name="Emby"
          status={{ tone: 'idle', text: 'Not connected' }}
          note="Optional. Connect with an address and an API key."
        />
        <ConnectionCard
          name="Breakwater"
          kind="Torznab"
          status={{ tone: 'error', text: 'Rate limited · retry 14:20' }}
        />
      </HairlineGrid>
    )
  },
}

export const TokenChips: Story = {
  render: function R() {
    const [pattern, setPattern] = useState(fixtures.mediaManagement.seriesPattern)
    return (
      <div className="flex max-w-[720px] flex-col gap-4">
        <div className="flex flex-wrap gap-2">
          {[
            'Series Title',
            'Year',
            'season:00',
            'episode:00',
            'Episode Title',
            'Quality Full',
            'Release Group',
          ].map((t) => (
            <TokenChip
              key={t}
              token={t}
              used={pattern.includes(`{${t}}`)}
              onInsert={(x) => setPattern((p) => p + ' ' + x)}
            />
          ))}
        </div>
        <PatternView pattern={pattern} />
        <TokenChip token="Movie Title" />
      </div>
    )
  },
}

export const SettingsSubNav: Story = {
  render: () => (
    <SegmentedNav
      label="Settings sections"
      items={[
        'Media management',
        'Connections',
        'Notifications',
        'Profiles',
        'Indexers',
        'Users',
        'General',
      ].map((l) => ({
        label: l,
        href: `#${l}`,
        current: l === 'General',
      }))}
    />
  ),
}
