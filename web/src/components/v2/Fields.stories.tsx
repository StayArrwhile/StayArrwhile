import type { Meta, StoryObj } from '@storybook/react-vite'
import { useState } from 'react'
import { RadioList, TextBox } from './Fields'

// The fields of a version 2 form (v0.3.3, field notes item 62's Add
// indexer): a text field with its label in sentence case, and one of a few
// choices with an "Another…" field after them.
const meta: Meta = { title: 'Version 2/Fields', parameters: { layout: 'padded' } }
export default meta
type Story = StoryObj

/** A field, one with help, one in mono for an address, and one with a problem. */
export const Text: Story = {
  render: () => (
    <div className="flex max-w-[420px] flex-col gap-4">
      <TextBox label="Name" placeholder="EXT" />
      <TextBox label="Cookie" type="password" help="From your browser, once you've signed in there." />
      <TextBox label="API URL" mono type="url" placeholder="https://indexer.example/api" />
      <TextBox label="Name" defaultValue="Harbour" error="An indexer with this name already exists." />
    </div>
  ),
}

function Addresses() {
  const [v, setV] = useState('https://1337x.to/')
  return (
    <RadioList
      legend="Site address"
      value={v}
      onChange={setV}
      choices={[
        { value: 'https://1337x.to/', label: <span className="font-mono text-[13px]">1337x.to</span> },
        { value: 'https://1337x.st/', label: <span className="font-mono text-[13px]">1337x.st</span> },
        { value: 'other', label: 'Another address' },
      ]}
    >
      {v === 'other' ? (
        <TextBox label="Site address" hideLabel mono type="url" placeholder="https://" className="pl-7" />
      ) : null}
    </RadioList>
  )
}

/** A definition's mirrors as one-click choices, the first chosen, then "Another address". */
export const Choices: Story = { render: () => <Addresses /> }
