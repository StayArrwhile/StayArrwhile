import type { Meta, StoryObj } from '@storybook/react-vite'
import { Button, TextField } from '@/components/primitives'
import { Page, PageHead } from './Page'
import { HealthRow, OnThisPage, OnThisPageLayout, SettingsGroup } from './Settings'
import { Pill } from './Title'

// The bridge's settings pages (F25 phase 3, v0.3.3): groups with a heading
// and a sentence of help beside their fields, "On this page" for a long
// page, and System's health checks. Names are docs/design/fixtures.md's.
const meta: Meta = { title: 'Version 2/Bridge', parameters: { layout: 'padded' } }
export default meta
type Story = StoryObj

/** A settings page: its title, how it saves, and its groups beside "On this page". */
export const SettingsPage: Story = {
  render: () => (
    <Page>
      <PageHead
        title="General"
        lede="The server's name, the interface and its clock."
        saves="Each group saves with its own Save."
      />
      <OnThisPageLayout
        items={[
          { id: 'server', label: 'Server' },
          { id: 'interface', label: 'Interface' },
        ]}
      >
        <SettingsGroup
          id="server"
          title="Server"
          help="How the household and other apps reach this install."
          actions={<Button variant="primary">Save</Button>}
        >
          <TextField label="Instance name" defaultValue="Harbourmaster" />
          <TextField label="Public URL" mono placeholder="https://media.example" />
        </SettingsGroup>
        <SettingsGroup
          id="interface"
          title="Interface"
          help="What everyone sees: the accent, the clock and whether dials move."
          status={<Pill tone="ok">Saved</Pill>}
        >
          <TextField label="Accent" defaultValue="Brass" />
        </SettingsGroup>
      </OnThisPageLayout>
    </Page>
  ),
}

/** "On this page" on its own: a list of links to the page's groups. */
export const OnThisPageList: Story = {
  render: () => (
    <OnThisPage
      items={[
        { id: 'a', label: 'Root folders' },
        { id: 'b', label: 'Naming' },
        { id: 'c', label: 'Subtitles' },
      ]}
    />
  ),
}

/**
 * System's health checks, one of every tone (item 100): the status column is
 * the same width on every row, so the names line up; colour is only on the
 * symbol and the word; a fine row has no button, its name is the link.
 */
export const HealthRows: Story = {
  render: () => (
    <ul className="m-0 flex max-w-[900px] list-none flex-col p-0">
      <HealthRow
        tone="error"
        word="✕ Not answering since 09:12"
        title="Download client SABnzbd isn't answering"
        detail="Connection refused."
        fix={
          <Button variant="secondary" size="sm">
            Open connections
          </Button>
        }
      />
      <HealthRow
        tone="warn"
        word="▲ Resting until 14:20"
        title="Indexer Breakwater is rate-limited"
        detail="It answered “too many requests”; searches skip it until 14:20."
        fix={
          <Button variant="secondary" size="sm">
            Try now
          </Button>
        }
      />
      <HealthRow
        tone="warn"
        word="◐ Through Prowlarr"
        title="3 indexers through Prowlarr"
        detail="They work, but StayArrwhile can search them itself."
      />
      <HealthRow
        tone="ok"
        word="● Reachable · 46 ms"
        title={
          <a href="#plex" className="tap text-text underline decoration-line-strong underline-offset-4">
            Plex · Harbour Plex
          </a>
        }
        detail="Plex 1.41 · 2 libraries mapped"
      />
      <HealthRow
        tone="ok"
        word="● 2 of 2 ready"
        title="Root folders"
        detail="/media/films and /media/tv are writable."
      />
      <HealthRow
        tone="ok"
        word="● Latest · checked Fri 03:00"
        title="Updates"
        detail="You're on v0.4.1, the latest release"
      />
      <HealthRow
        tone="ok"
        word="○ Not checked yet"
        title="Off-site backup copies"
        detail="The next scheduled backup is copied there."
      />
    </ul>
  ),
}
