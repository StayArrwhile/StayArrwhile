import type { Meta, StoryObj } from '@storybook/react-vite'
import { useState } from 'react'
import { Button, LinkButton } from './Button'
import { SelectField, TextField } from './Field'
import { Stepper } from './Stepper'
import { Switch, SwitchRow } from './Switch'
import { Tabs } from './Tabs'

const meta: Meta = { title: 'Primitives/Controls' }
export default meta
type Story = StoryObj

export const Buttons: Story = {
  render: () => (
    <div className="flex flex-wrap items-center gap-3">
      <Button variant="primary" size="lg">
        Save settings
      </Button>
      <Button variant="secondary" size="lg">
        Discard changes
      </Button>
      <Button variant="quiet">Show</Button>
      <Button variant="danger">Regenerate</Button>
      <Button variant="outline-brass" size="lg">
        Finish &amp; open
      </Button>
      <LinkButton href="#play" variant="play" size="lg">
        <svg aria-hidden="true" width="14" height="14" viewBox="0 0 24 24" fill="currentColor">
          <path d="M7 4v16l13-8z" />
        </svg>
        Play on Plex
      </LinkButton>
      <Button variant="primary" busy busyLabel="Saving…">
        Save settings
      </Button>
      <Button variant="secondary" busy>
        Test
      </Button>
      <Button variant="secondary" aria-disabled>
        Back
      </Button>
      <LinkButton href="#x" variant="secondary">
        A link that looks like a button
      </LinkButton>
    </div>
  ),
}

export const Switches: Story = {
  render: function R() {
    const [a, setA] = useState(true)
    const [b, setB] = useState(false)
    return (
      <div className="flex max-w-[420px] flex-col">
        <Switch checked={a} onCheckedChange={setA} label="Hardlinks" />
        <SwitchRow
          title="24-hour clock"
          help="Applies to the forecast, history and notifications."
          checked={a}
          onCheckedChange={setA}
        />
        <SwitchRow
          title="Trust reverse-proxy headers"
          help="Reads X-Forwarded-For only from 127.0.0.1."
          checked={b}
          onCheckedChange={setB}
        />
        <SwitchRow title="Disabled" checked={false} onCheckedChange={() => {}} disabled />
      </div>
    )
  },
}

const opts = [300, 600, 900, 1800, 3600]
export const Steppers: Story = {
  render: function R() {
    const [v, setV] = useState(900)
    return (
      <Stepper
        options={opts}
        value={v}
        onChange={setV}
        format={(s) => `${s / 60} min`}
        label="RSS sync interval"
        decreaseLabel="Run RSS sync more often"
        increaseLabel="Run RSS sync less often"
      />
    )
  },
}

export const Fields: Story = {
  render: () => (
    <div className="flex max-w-[420px] flex-col gap-4">
      <TextField
        label="Instance name"
        defaultValue="StayArrwhile"
        help="Shown in the browser tab and in notifications."
      />
      <TextField
        label="Public URL"
        mono
        defaultValue="stayarr.home.lan"
        error="Use a full address starting with http:// or https://, or leave it empty."
      />
      <TextField label="Port" mono defaultValue="6262" disabled help="Set by STAYARR_PORT." />
      <SelectField
        label="Metadata language"
        options={[
          { value: 'en-GB', label: 'English (United Kingdom)' },
          { value: 'cy-GB', label: 'Welsh' },
        ]}
        defaultValue="en-GB"
      />
    </div>
  ),
}

export const UnderlineTabs: Story = {
  render: () => (
    <Tabs
      label="Release search"
      items={[
        {
          value: 'all',
          label: 'All 24',
          content: <p className="m-0 text-sm text-text-2">Every candidate.</p>,
        },
        {
          value: 'ok',
          label: 'Accepted 6',
          content: <p className="m-0 text-sm text-text-2">Ranked by quality and score.</p>,
        },
        {
          value: 'no',
          label: 'Rejected 18',
          content: <p className="m-0 text-sm text-text-2">With reasons in plain words.</p>,
        },
      ]}
    />
  ),
}
