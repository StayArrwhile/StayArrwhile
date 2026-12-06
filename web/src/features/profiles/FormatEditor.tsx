import { Dialog } from 'radix-ui'
import { useState } from 'react'
import type { Schemas } from '@/api/client'
import { useImportFormats, useSaveFormat, type CustomFormat } from '@/api/films'
import { Button, SelectField, SwitchRow, TextField } from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { useReturnFocus } from '@/lib/useReturnFocus'

type Spec = Schemas['FormatSpec']

const implementations = [
  { value: 'ReleaseTitleSpecification', label: 'Release title (regex)' },
  { value: 'ReleaseGroupSpecification', label: 'Release group (regex)' },
  { value: 'EditionSpecification', label: 'Edition (regex)' },
  { value: 'SourceSpecification', label: 'Source' },
  { value: 'ResolutionSpecification', label: 'Resolution' },
  { value: 'QualityModifierSpecification', label: 'Quality modifier' },
  { value: 'LanguageSpecification', label: 'Language (Radarr id)' },
  { value: 'IndexerFlagSpecification', label: 'Indexer flag' },
  { value: 'SizeSpecification', label: 'Size (GB)' },
  { value: 'YearSpecification', label: 'Year' },
  { value: 'BitDepthSpecification', label: 'Bit depth (music)' },
  { value: 'SampleRateSpecification', label: 'Sample rate, kHz (music)' },
  { value: 'AudioSourceSpecification', label: 'Audio source (music)' },
  { value: 'ReleaseFlagSpecification', label: 'What the name says was done' },
]

/** The release flags a condition can name (v0.4.5), as StayArrwhile reads a name. */
const releaseFlags = [
  { value: 'upscaled', label: 'Upscaled from a lower resolution' },
  { value: 'interpolated', label: 'Interpolated to a higher frame rate (films)' },
]

const sources = [
  ['0', 'Unknown'],
  ['1', 'CAM'],
  ['2', 'Telesync'],
  ['3', 'Telecine'],
  ['4', 'Workprint'],
  ['5', 'DVD'],
  ['6', 'TV'],
  ['7', 'WEB-DL'],
  ['8', 'WEBRip'],
  ['9', 'Bluray'],
].map(([value = '', label = '']) => ({ value, label }))
/**
 * The value a condition starts with when its kind is chosen: the option its
 * box shows first, so what is shown is what is saved (137 W1-9).
 */
const kindDefault: Record<string, string> = {
  ResolutionSpecification: '1080',
  SourceSpecification: '9',
  QualityModifierSpecification: '5',
  AudioSourceSpecification: 'web',
  ReleaseFlagSpecification: 'upscaled',
}

const resolutions = ['360', '480', '540', '576', '720', '1080', '2160'].map((v) => ({
  value: v,
  label: `${v}p`,
}))
const modifiers = [
  ['0', 'None'],
  ['1', 'Regional'],
  ['2', 'Screener'],
  ['3', 'Raw-HD'],
  ['4', 'BR-DISK'],
  ['5', 'Remux'],
].map(([value = '', label = '']) => ({ value, label }))

const audioSources = [
  { value: 'web', label: 'WEB' },
  { value: 'cd', label: 'CD' },
  { value: 'vinyl', label: 'Vinyl' },
  { value: 'sacd', label: 'SACD' },
  { value: 'cassette', label: 'Cassette' },
  { value: 'dvd', label: 'DVD-Audio' },
  { value: 'bluray', label: 'Blu-ray audio' },
]

const ranged = (impl: string) =>
  impl === 'SizeSpecification' ||
  impl === 'YearSpecification' ||
  impl === 'BitDepthSpecification' ||
  impl === 'SampleRateSpecification'

/** Edit one custom format: a name and its conditions. */
export function FormatEditor({ format, onClose }: { format: CustomFormat; onClose: () => void }) {
  const returnFocus = useReturnFocus()
  const [f, setF] = useState<CustomFormat>(structuredClone(format))
  const save = useSaveFormat()
  const setSpec = (i: number, patch: Partial<Spec>) =>
    setF((x) => ({
      ...x,
      specifications: x.specifications.map((s, j) => (j === i ? { ...s, ...patch } : s)),
    }))
  return (
    <Dialog.Root open onOpenChange={(o) => !o && onClose()}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <Dialog.Content
          onCloseAutoFocus={returnFocus}
          className="fixed left-1/2 top-[max(6vh,calc(var(--safe-top)+12px))] z-50 flex max-h-[88vh] w-[min(720px,94vw)] -translate-x-1/2 flex-col gap-4 overflow-y-auto rounded-md border border-line-strong bg-panel p-6 outline-none"
        >
          <Dialog.Title className="t-section m-0">
            {format.id ? `Edit ${format.name}` : 'New custom format'}
          </Dialog.Title>
          <Dialog.Description className="m-0 text-sm text-text-2">
            Within each kind of condition, every required one must match and at least one must match. A
            negated condition matches when its test fails.
          </Dialog.Description>
          <TextField label="Name" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />
          <SwitchRow
            title="Include in file names"
            help="Adds the format's name to {Custom Formats} when renaming."
            checked={f.includeCustomFormatWhenRenaming}
            onCheckedChange={(v) => setF({ ...f, includeCustomFormatWhenRenaming: v })}
          />
          <ol className="m-0 flex list-none flex-col gap-3 p-0">
            {f.specifications.map((s, i) => (
              <li key={i} className="flex flex-col gap-3 rounded-md border border-line p-3">
                <div className="grid gap-3 sm:grid-cols-2">
                  <TextField
                    label="Condition name"
                    value={s.name}
                    onChange={(e) => setSpec(i, { name: e.target.value })}
                  />
                  <SelectField
                    label="Kind"
                    value={s.implementation}
                    options={implementations}
                    onChange={(e) =>
                      setSpec(i, { implementation: e.target.value, value: kindDefault[e.target.value] ?? '' })
                    }
                  />
                </div>
                {ranged(s.implementation) ? (
                  <div className="grid gap-3 sm:grid-cols-2">
                    <TextField
                      label="Minimum"
                      type="number"
                      value={String(s.min ?? 0)}
                      onChange={(e) => setSpec(i, { min: Number(e.target.value) })}
                    />
                    <TextField
                      label="Maximum (0 = none)"
                      type="number"
                      value={String(s.max ?? 0)}
                      onChange={(e) => setSpec(i, { max: Number(e.target.value) })}
                    />
                  </div>
                ) : s.implementation === 'AudioSourceSpecification' ? (
                  <SelectField
                    label="Audio source"
                    value={s.value || 'web'}
                    options={audioSources}
                    onChange={(e) => setSpec(i, { value: e.target.value })}
                  />
                ) : s.implementation === 'ReleaseFlagSpecification' ? (
                  <SelectField
                    label="The name says"
                    value={s.value || 'upscaled'}
                    options={releaseFlags}
                    onChange={(e) => setSpec(i, { value: e.target.value })}
                  />
                ) : s.implementation === 'SourceSpecification' ? (
                  <SelectField
                    label="Source"
                    value={s.value ?? '9'}
                    options={sources}
                    onChange={(e) => setSpec(i, { value: e.target.value })}
                  />
                ) : s.implementation === 'ResolutionSpecification' ? (
                  <SelectField
                    label="Resolution"
                    value={s.value ?? '1080'}
                    options={resolutions}
                    onChange={(e) => setSpec(i, { value: e.target.value })}
                  />
                ) : s.implementation === 'QualityModifierSpecification' ? (
                  <SelectField
                    label="Modifier"
                    value={s.value ?? '5'}
                    options={modifiers}
                    onChange={(e) => setSpec(i, { value: e.target.value })}
                  />
                ) : (
                  <TextField
                    label="Value"
                    mono
                    value={s.value ?? ''}
                    onChange={(e) => setSpec(i, { value: e.target.value })}
                  />
                )}
                <div className="flex flex-wrap items-center gap-6">
                  <SwitchRow
                    title="Negate"
                    checked={s.negate}
                    onCheckedChange={(v) => setSpec(i, { negate: v })}
                  />
                  <SwitchRow
                    title="Required"
                    checked={s.required}
                    onCheckedChange={(v) => setSpec(i, { required: v })}
                  />
                  <Button
                    variant="quiet"
                    size="sm"
                    onClick={() => setF({ ...f, specifications: f.specifications.filter((_, j) => j !== i) })}
                  >
                    Remove condition
                  </Button>
                </div>
              </li>
            ))}
          </ol>
          <Button
            variant="secondary"
            className="self-start"
            onClick={() =>
              setF({
                ...f,
                specifications: [
                  ...f.specifications,
                  {
                    name: 'Condition',
                    implementation: 'ReleaseTitleSpecification',
                    negate: false,
                    required: false,
                    value: '',
                  },
                ],
              })
            }
          >
            Add condition
          </Button>
          <InlineProblem error={save.error} />
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={onClose}>
              Cancel
            </Button>
            <Button
              variant="primary"
              busy={save.isPending}
              onClick={() => save.mutate(f, { onSuccess: onClose })}
            >
              Save format
            </Button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

/** Paste TRaSH-guide (or Radarr export) JSON; same-named formats are replaced. */
export function ImportFormats({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const returnFocus = useReturnFocus(open)
  const [text, setText] = useState('')
  const [parseError, setParseError] = useState('')
  const imp = useImportFormats()
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <Dialog.Content
          onCloseAutoFocus={returnFocus}
          className="fixed left-1/2 top-[max(8vh,calc(var(--safe-top)+12px))] z-50 flex max-h-[84vh] w-[min(720px,94vw)] -translate-x-1/2 flex-col gap-4 overflow-y-auto rounded-md border border-line-strong bg-panel p-6 outline-none"
        >
          <Dialog.Title className="t-section m-0">Import custom formats</Dialog.Title>
          <Dialog.Description className="m-0 text-sm text-text-2">
            Paste one format or an array, in the TRaSH-guide or Radarr shape. Formats with the same name are
            replaced.
          </Dialog.Description>
          <label htmlFor="cf-json" className="t-label">
            JSON
          </label>
          <textarea
            id="cf-json"
            rows={14}
            value={text}
            onChange={(e) => {
              setText(e.target.value)
              setParseError('')
            }}
            className="rounded-md border border-line-strong bg-bg p-3 font-mono text-xs text-text"
          />
          {parseError ? (
            <p role="alert" className="m-0 text-sm text-error-text">
              <span aria-hidden="true">✕ </span>
              {parseError}
            </p>
          ) : null}
          <InlineProblem error={imp.error} />
          {imp.isSuccess ? (
            <p role="status" className="m-0 text-sm text-ok">
              <span aria-hidden="true">● </span>Imported {imp.data.length} format
              {imp.data.length === 1 ? '' : 's'}.
            </p>
          ) : null}
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={() => onOpenChange(false)}>
              Close
            </Button>
            <Button
              variant="primary"
              busy={imp.isPending}
              onClick={() => {
                try {
                  imp.mutate(JSON.parse(text))
                } catch {
                  setParseError(
                    "That isn't valid JSON. Copy the whole block from the guide, including the braces.",
                  )
                }
              }}
            >
              Import
            </Button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
