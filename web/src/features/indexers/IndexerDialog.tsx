import { useQuery } from '@tanstack/react-query'
import { Dialog } from 'radix-ui'
import { useState } from 'react'
import { ApiError } from '@/api/client'
import { tagsQuery } from '@/api/films'
import {
  definitionsQuery,
  useDeleteIndexer,
  useSaveIndexer,
  type Definition,
  type Indexer,
  type IndexerInput,
} from '@/api/indexers'
import { Button, SelectField, SwitchRow, TextField } from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { DefinitionFields } from './DefinitionFields'
import { inputFrom } from './indexerInput'
import { useReturnFocus } from '@/lib/useReturnFocus'

const nums = (s: string) =>
  s
    .split(',')
    .map((x) => Number(x.trim()))
    .filter((n) => Number.isFinite(n) && n > 0)

/** Every setting of one indexer: connection, sign-in, limits and use. */
export function IndexerDialog({ ix, onClose }: { ix: Indexer; onClose: () => void }) {
  const returnFocus = useReturnFocus()
  const defs = useQuery(definitionsQuery)
  const tags = useQuery(tagsQuery)
  const def: Definition | undefined = defs.data?.definitions.find((d) => d.id === ix.definitionId)
  const [f, setF] = useState<IndexerInput>(() => inputFrom(ix))
  const save = useSaveIndexer(ix)
  const remove = useDeleteIndexer()
  const err = save.error instanceof ApiError ? save.error : null
  const num = (k: keyof IndexerInput) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setF({ ...f, [k]: Number(e.target.value) })
  return (
    <Dialog.Root open onOpenChange={(o) => !o && onClose()}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <Dialog.Content
          onCloseAutoFocus={returnFocus}
          className="fixed left-1/2 top-[max(5vh,calc(var(--safe-top)+12px))] z-50 flex max-h-[90vh] w-[min(640px,94vw)] -translate-x-1/2 flex-col gap-4 overflow-y-auto rounded-md border border-line-strong bg-panel p-6 outline-none"
        >
          <Dialog.Title className="t-section m-0">Edit {ix.name}</Dialog.Title>
          <Dialog.Description className="m-0 text-sm text-text-2">
            {ix.kind === 'cardigann'
              ? `Cardigann definition ${ix.definition || ix.definitionId}. Passwords and cookies are stored encrypted.`
              : 'Keys and cookies are stored encrypted and never shown again.'}
          </Dialog.Description>
          <TextField
            label="Name"
            value={f.name}
            onChange={(e) => setF({ ...f, name: e.target.value })}
            error={err?.field('name')}
          />
          <TextField
            label={ix.kind === 'cardigann' ? 'Site address' : 'Address'}
            mono
            value={f.url}
            onChange={(e) => setF({ ...f, url: e.target.value })}
            error={err?.field('url')}
          />
          {ix.kind !== 'cardigann' ? (
            <>
              <TextField
                label="API path"
                mono
                value={f.apiPath ?? '/api'}
                onChange={(e) => setF({ ...f, apiPath: e.target.value })}
              />
              <SelectField
                label="Sign in with"
                value={f.auth ?? 'apikey'}
                onChange={(e) => setF({ ...f, auth: e.target.value as IndexerInput['auth'] })}
                options={[
                  { value: 'apikey', label: 'API key' },
                  { value: 'cookie', label: 'A cookie from your browser' },
                ]}
              />
              {f.auth === 'cookie' ? (
                <TextField
                  label="Cookie"
                  type="password"
                  autoComplete="off"
                  placeholder={ix.cookieSet ? 'unchanged (set)' : 'uid=…; pass=…'}
                  value={f.cookie ?? ''}
                  onChange={(e) => setF({ ...f, cookie: e.target.value })}
                />
              ) : null}
              <TextField
                label="API key"
                type="password"
                autoComplete="off"
                placeholder={ix.apiKeyLast4 ? `unchanged (••••${ix.apiKeyLast4})` : ''}
                value={f.apiKey ?? ''}
                onChange={(e) => setF({ ...f, apiKey: e.target.value })}
              />
            </>
          ) : def ? (
            <DefinitionFields
              def={def}
              values={f.settings ?? {}}
              secretsSet={ix.secretsSet}
              onChange={(s) => setF({ ...f, settings: s })}
            />
          ) : (
            <p className="m-0 text-sm text-warn">
              <span aria-hidden="true">▲ </span>Its definition “{ix.definitionId}” isn't loaded. Put the file
              back in the definitions folder and reload definitions under Settings · Indexers.
            </p>
          )}
          <div className="grid grid-cols-2 gap-3">
            <TextField
              label="Film categories"
              mono
              value={(f.categories ?? []).join(',')}
              onChange={(e) => setF({ ...f, categories: nums(e.target.value) })}
            />
            <TextField
              label="Series categories"
              mono
              value={(f.tvCategories ?? []).join(',')}
              onChange={(e) => setF({ ...f, tvCategories: nums(e.target.value) })}
            />
            <TextField
              label="Priority (1 = first)"
              type="number"
              value={String(f.priority)}
              onChange={num('priority')}
              error={err?.field('priority')}
            />
            {ix.protocol === 'torrent' ? (
              <TextField
                label="Minimum seeders"
                type="number"
                value={String(f.minSeeders ?? 1)}
                onChange={num('minSeeders')}
              />
            ) : (
              <span />
            )}
            <TextField
              label="Queries an hour"
              type="number"
              help="0 = no limit"
              value={String(f.queryLimit ?? 0)}
              onChange={num('queryLimit')}
              error={err?.field('queryLimit')}
            />
            <TextField
              label="Grabs an hour"
              type="number"
              help="0 = no limit"
              value={String(f.grabLimit ?? 0)}
              onChange={num('grabLimit')}
            />
            <TextField
              label="Results kept a search"
              type="number"
              value={String(f.resultLimit ?? 100)}
              onChange={num('resultLimit')}
              error={err?.field('resultLimit')}
            />
            <TextField
              label="RSS at most every (min)"
              type="number"
              help="0 = every RSS sync"
              value={String(f.rssIntervalMin ?? 0)}
              onChange={num('rssIntervalMin')}
              error={err?.field('rssIntervalMin')}
            />
            <TextField
              label="Search timeout (s)"
              type="number"
              help={
                f.flaresolverr
                  ? "0 = FlareSolverr's timeout plus a margin; time waiting for FlareSolverr isn't counted"
                  : '0 = the search timeout under Indexers · Search'
              }
              value={String(f.searchTimeoutS ?? 0)}
              onChange={num('searchTimeoutS')}
              error={err?.field('searchTimeoutS')}
            />
          </div>
          {tags.data && tags.data.length > 0 ? (
            <fieldset className="m-0 flex flex-wrap gap-x-5 gap-y-1 border-0 p-0">
              <legend className="t-label mb-1.5">
                Tags · only titles with one of these use it (none = all)
              </legend>
              {tags.data.map((t) => (
                <label key={t.id} className="flex min-h-11 phone:min-h-10 items-center gap-2 text-sm">
                  <input
                    type="checkbox"
                    className="h-5 w-5 accent-brass"
                    checked={(f.tags ?? []).includes(t.id)}
                    onChange={(e) =>
                      setF({
                        ...f,
                        tags: e.target.checked
                          ? [...(f.tags ?? []), t.id]
                          : (f.tags ?? []).filter((x) => x !== t.id),
                      })
                    }
                  />
                  {t.label}
                </label>
              ))}
            </fieldset>
          ) : null}
          <SwitchRow
            title="Route through FlareSolverr"
            help="For sites behind a browser challenge"
            checked={!!f.flaresolverr}
            onCheckedChange={(v) => setF({ ...f, flaresolverr: v })}
          />
          <SwitchRow
            title="Enabled"
            checked={f.enabled}
            onCheckedChange={(v) => setF({ ...f, enabled: v })}
          />
          <SwitchRow
            title="Use for RSS sync"
            checked={f.enableRss}
            onCheckedChange={(v) => setF({ ...f, enableRss: v })}
          />
          <SwitchRow
            title="Use for searches"
            checked={f.enableSearch}
            onCheckedChange={(v) => setF({ ...f, enableSearch: v })}
          />
          <InlineProblem error={save.error ?? remove.error} />
          <div className="flex flex-wrap justify-between gap-2">
            <Button
              variant="danger"
              busy={remove.isPending}
              onClick={() => remove.mutate(ix.id, { onSuccess: onClose })}
            >
              Remove indexer
            </Button>
            <span className="flex gap-2">
              <Button variant="secondary" onClick={onClose}>
                Cancel
              </Button>
              <Button
                variant="primary"
                busy={save.isPending}
                onClick={() => save.mutate(f, { onSuccess: onClose })}
              >
                Save
              </Button>
            </span>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
