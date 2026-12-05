import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useEffect, useRef, useState } from 'react'
import { ApiError } from '@/api/client'
import {
  definitionsQuery,
  flarePingQuery,
  useDeleteIndexer,
  useSaveIndexer,
  type Definition,
  type Indexer,
  type IndexerInput,
} from '@/api/indexers'
import { Button, toneSymbol, toneText } from '@/components/primitives'
import { NeedsYouCard, RadioList, SelectBox, Skeleton, TextBox } from '@/components/v2'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { DefinitionFields } from './DefinitionFields'
import {
  flareState,
  hostOf,
  languageName,
  mediaOf,
  mediaWords,
  mirrorsOf,
  needSentences,
  needsOf,
  NO_FILTERS,
  plainText,
  SITE_TYPES,
  siteType,
  stepActions,
  type Filters,
  type StepAction,
  type TestStep,
} from './picker'
import { usageOf } from './indexerInput'
import { SitePicker } from './SitePicker'

type Kind = 'newznab' | 'torznab'
type Mode = { at: 'pick' } | { at: 'site'; defId: string } | { at: 'address' }

/** The Indexers page's Search and FlareSolverr section. */
const SETTINGS_SECTION = 'search-settings'
const OTHER = 'other'

/**
 * Add indexer (field notes item 62): the body of the page's "Add indexer"
 * sheet, whose title is the heading. First the picker: a site from the
 * Cardigann definitions, or "connect by address" (Newznab / Torznab).
 * Then, before saving, what the site needs in words, FlareSolverr's state
 * when it needs it, the site's addresses as one-click choices and its own
 * settings; "Test and save" tests it first, and a failed test names the
 * step and the fix. With `replacing`, it adds a direct connection for an
 * indexer that reads through Prowlarr, filled in except for the key or
 * sign-in, and removes the Prowlarr copy once the new one is tested and
 * saved (field notes item 9).
 */
export function AddIndexer({ onDone, replacing }: { onDone: () => void; replacing?: Indexer }) {
  const defs = useQuery(definitionsQuery)
  const r = replacing?.throughProwlarr?.replace
  const [mode, setMode] = useState<Mode>(() => {
    if (r?.kind === 'cardigann' && r.definitionId) return { at: 'site', defId: r.definitionId }
    if (r?.kind === 'newznab' || r?.kind === 'torznab') return { at: 'address' }
    if (replacing && replacing.kind !== 'cardigann') return { at: 'address' }
    return { at: 'pick' }
  })
  const [query, setQuery] = useState('')
  const [filters, setFilters] = useState<Filters>(NO_FILTERS)
  const [kind, setKind] = useState<Kind>(
    r?.kind === 'torznab' || (!r && replacing?.kind === 'torznab') ? 'torznab' : 'newznab',
  )
  const [name, setName] = useState(
    replacing
      ? r?.name && r.name !== replacing.name
        ? r.name
        : `${r?.name || replacing.name} (direct)`
      : '',
  )
  const [apiUrl, setApiUrl] = useState(r?.kind !== 'cardigann' ? (r?.url ?? '') : '')
  const [key, setKey] = useState('')
  const [settings, setSettings] = useState<Record<string, string>>({})
  const [cookie, setCookie] = useState('')
  const [fs, setFs] = useState(replacing?.flaresolverr ?? false)
  // The site's address: one of its mirrors, or OTHER with `other` typed in.
  const [addr, setAddr] = useState('')
  const [other, setOther] = useState(r?.kind === 'cardigann' ? (r.url ?? '') : '')
  const save = useSaveIndexer()
  const removeOld = useDeleteIndexer()
  const root = useRef<HTMLDivElement>(null)
  const siteHeading = useRef<HTMLHeadingElement>(null)
  const focusNext = useRef<'site' | 'address' | null>(null)

  const list = defs.data?.definitions ?? []
  const def = mode.at === 'site' ? list.find((d) => d.id === mode.defId) : undefined
  const mirrors = def ? mirrorsOf(def) : []
  // The first mirror is chosen until the owner picks another (or a
  // replacement's address isn't one of them).
  const chosen = addr || firstChoice(mirrors, other)
  const siteUrl = chosen === OTHER ? other.trim() : chosen
  const needs = def ? needsOf(def) : undefined
  const needsFs = !!needs?.flaresolverr || fs
  const ping = useQuery({ ...flarePingQuery, enabled: needsFs })
  const err = save.error instanceof ApiError ? save.error : null
  const step = err?.problem.step as TestStep | undefined

  // Opened from a row's "Replace" button: focus what is left to fill in.
  useEffect(() => {
    if (!replacing || mode.at === 'pick') return
    const box = root.current
    const field =
      box?.querySelector<HTMLInputElement>('input[type="password"]') ??
      box?.querySelector<HTMLInputElement>('input:not([type="radio"]):not([type="checkbox"])')
    field?.focus({ preventScroll: true })
    // Once, when it opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // After a pick, focus moves to what was picked.
  useEffect(() => {
    if (focusNext.current === 'site') siteHeading.current?.focus()
    if (focusNext.current === 'address') root.current?.querySelector('select')?.focus()
    focusNext.current = null
  }, [mode, def])

  const pick = (d: Definition) => {
    save.reset()
    setSettings({})
    setCookie('')
    setAddr('')
    setOther('')
    if (!replacing) setName('')
    // Item 63: a site behind a browser challenge goes through FlareSolverr.
    setFs(!!d.flaresolverr)
    focusNext.current = 'site'
    setMode({ at: 'site', defId: d.id })
  }

  const submit = (opts: { url?: string; fs?: boolean; off?: boolean } = {}) => {
    const useFs = opts.fs ?? fs
    const cats = (from: number) => (def ? def.categories.filter((c) => c >= from && c < from + 1000) : [])
    const body: IndexerInput =
      mode.at === 'site' && def
        ? {
            name: name.trim() || def.name,
            kind: 'cardigann',
            definitionId: def.id,
            url: opts.url ?? siteUrl,
            settings,
            ...(cookie.trim() ? { cookie: cookie.trim() } : {}),
            apiKey: '',
            priority: 25,
            enabled: true,
            enableRss: true,
            enableSearch: true,
            categories: cats(2000).length ? cats(2000) : [2000],
            tvCategories: cats(5000).length ? cats(5000) : [5000],
            flaresolverr: useFs,
          }
        : {
            name: name.trim(),
            kind,
            url: apiUrl.trim(),
            apiKey: key,
            priority: 25,
            enabled: true,
            enableRss: true,
            enableSearch: true,
            categories: [2000],
            tvCategories: [5000],
            flaresolverr: useFs,
            ...(r?.apiPath ? { apiPath: r.apiPath } : {}),
          }
    // A replacement keeps how the old one was used: its tags, order,
    // minimum seeders, limits and categories (137 W1-4).
    if (replacing) Object.assign(body, usageOf(replacing))
    if (opts.off) {
      // Saved untested, so only switched off (the server holds to it).
      body.enabled = false
      body.skipTest = true
    }
    save.mutate(body, {
      onSuccess: () => {
        // A direct connection that was tested replaces the copy through
        // Prowlarr; one saved switched off isn't proven yet, so both stay.
        if (!replacing || opts.off) return onDone()
        removeOld.mutate(replacing.id, { onSuccess: onDone })
      },
    })
  }

  const act = (a: StepAction) => {
    switch (a.kind) {
      case 'mirror':
        setAddr(a.url)
        submit({ url: a.url })
        break
      case 'route-fs':
        setFs(true)
        submit({ fs: true })
        break
      case 'save-off':
        submit({ off: true })
        break
    }
  }

  const back = () => {
    save.reset()
    setMode({ at: 'pick' })
  }

  const intro = replacing ? (
    <p className="m-0 max-w-[720px] text-sm leading-normal text-text-2">
      This one reads through Prowlarr, so it stops when Prowlarr stops. Prowlarr never shows the site's own
      key or password, so fill those in from the site's account page.{' '}
      {r ? '' : 'Pick the matching type or site. '}
      Saving tests the connection, adds it, then removes the copy that goes through Prowlarr.
    </p>
  ) : null

  if (mode.at === 'pick') {
    return (
      <div ref={root} className="flex min-w-0 flex-col gap-4">
        {intro}
        {defs.isPending ? (
          <div className="flex flex-col gap-3">
            <p role="status" className="t-small m-0">
              <span aria-hidden="true">◐ </span>Loading the sites…
            </p>
            <Skeleton shape="text" lines={6} />
          </div>
        ) : defs.error ? (
          <div className="flex flex-col items-start gap-2">
            <InlineProblem error={defs.error} />
            <Button size="sm" onClick={() => void defs.refetch()}>
              Try again
            </Button>
          </div>
        ) : list.length === 0 ? (
          <p className="m-0 text-sm text-text-2">
            No site definitions are loaded. Put Cardigann <code>.yml</code> files in{' '}
            <code className="font-mono">{defs.data?.folder || '/config/definitions'}</code>, then{' '}
            <Link to="/settings/indexers" className="underline underline-offset-2">
              reload definitions
            </Link>
            .
          </p>
        ) : (
          <SitePicker
            defs={list}
            query={query}
            onQuery={setQuery}
            filters={filters}
            onFilters={setFilters}
            onPick={pick}
            onAddress={() => {
              save.reset()
              focusNext.current = 'address'
              setMode({ at: 'address' })
            }}
          />
        )}
        {list.length === 0 && !defs.isPending ? (
          <Button
            variant="secondary"
            className="self-start rounded-control"
            onClick={() => {
              focusNext.current = 'address'
              setMode({ at: 'address' })
            }}
          >
            Or connect by address (Newznab / Torznab)
          </Button>
        ) : null}
        <div className="flex justify-end">
          <Button variant="secondary" className="rounded-control" onClick={onDone}>
            Cancel
          </Button>
        </div>
      </div>
    )
  }

  const flare = needsFs ? flareState(ping.data) : undefined
  const actions = stepActions(step, {
    mirrors,
    current: mode.at === 'site' ? siteUrl : apiUrl,
    fsOn: fs,
    fs: ping.data?.state,
  })
  const settingsLink = (label: string) => (
    <Link
      to="/indexers"
      hash={SETTINGS_SECTION}
      className="tap font-semibold underline underline-offset-2"
      onClick={() => {
        onDone()
        openSection(SETTINGS_SECTION)
      }}
    >
      {label}
    </Link>
  )

  return (
    <div ref={root} className="flex min-w-0 flex-col gap-5">
      {intro}
      {mode.at === 'site' && !def ? (
        defs.isPending ? (
          <Skeleton shape="text" lines={4} />
        ) : (
          <p className="m-0 text-sm text-warn">
            <span aria-hidden="true">▲ </span>The site “{mode.defId}” isn't loaded any more. Pick another.
          </p>
        )
      ) : null}

      {def && needs ? (
        <section aria-labelledby="add-site-h" className="flex min-w-0 flex-col gap-3">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div className="flex min-w-0 flex-col gap-0.5">
              <h3
                id="add-site-h"
                ref={siteHeading}
                tabIndex={-1}
                className="m-0 text-[20px] font-semibold leading-tight"
              >
                {def.name}
              </h3>
              <span className="t-small">
                {[
                  SITE_TYPES.find((t) => t.value === siteType(def))!.label,
                  languageName(def.language),
                  mediaWords(mediaOf(def.categories)),
                ]
                  .filter(Boolean)
                  .join(' · ')}
              </span>
            </div>
            <Button size="sm" variant="ghost" className="rounded-control" onClick={back}>
              Change site
            </Button>
          </div>
          {def.description ? (
            <p className="t-body m-0 max-w-[72ch] text-text-2">{plainText(def.description)}</p>
          ) : null}
          <ul aria-label={`What ${def.name} needs`} className="m-0 flex list-none flex-col gap-1.5 p-0">
            {needSentences(needs).map((s) => (
              <li key={s.text} className="text-[15px] leading-snug">
                <span aria-hidden="true" className={toneText[s.tone]}>
                  {toneSymbol[s.tone]}{' '}
                </span>
                {s.text}
              </li>
            ))}
          </ul>
        </section>
      ) : null}

      {mode.at === 'address' ? (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className="m-0 max-w-[60ch] text-sm leading-normal text-text-2">
            A Newznab (usenet) or Torznab (torrents) indexer, by its API address and key.
          </p>
          <Button size="sm" variant="ghost" className="rounded-control" onClick={back}>
            Pick a site instead
          </Button>
        </div>
      ) : null}

      {flare ? (
        <div
          role="status"
          className="flex flex-col gap-1 rounded-card border border-line bg-panel px-3 py-2.5"
        >
          <span className={`text-[15px] font-semibold leading-snug ${toneText[flare.tone]}`}>
            <span aria-hidden="true">{toneSymbol[flare.tone]} </span>
            {flare.text}
          </span>
          {flare.fix ? (
            <span className="t-small">
              {flare.fix} {flare.settings ? settingsLink('Open Search and FlareSolverr') : null}
            </span>
          ) : null}
        </div>
      ) : null}

      {mode.at === 'address' || def ? (
        <div className="grid min-w-0 gap-4 tablet:grid-cols-2">
          {mode.at === 'address' ? (
            <>
              <SelectBox
                label="Type"
                value={kind}
                onChange={(e) => setKind(e.target.value as Kind)}
                options={[
                  { value: 'newznab', label: 'Newznab (usenet)' },
                  { value: 'torznab', label: 'Torznab (torrents)' },
                ]}
              />
              <TextBox
                label="Name"
                placeholder="e.g. Jetty"
                value={name}
                onChange={(e) => setName(e.target.value)}
                error={err?.field('name')}
              />
              <TextBox
                label="API URL"
                type="url"
                mono
                placeholder="https://indexer.example/api"
                value={apiUrl}
                onChange={(e) => setApiUrl(e.target.value)}
                error={err?.field('url')}
              />
              <TextBox
                label="API key"
                type="password"
                autoComplete="off"
                mono
                placeholder="Paste key"
                value={key}
                onChange={(e) => setKey(e.target.value)}
              />
            </>
          ) : def ? (
            <>
              {mirrors.length ? (
                <RadioList
                  legend="Site address"
                  className="tablet:col-span-2"
                  value={chosen}
                  onChange={(v) => {
                    setAddr(v)
                    if (v === OTHER) focusSoon(root.current, 'input[data-other-address]')
                  }}
                  choices={[
                    ...mirrors.map((m) => ({
                      value: m,
                      label: <span className="font-mono text-[13px]">{hostOf(m)}</span>,
                    })),
                    { value: OTHER, label: 'Another address' },
                  ]}
                >
                  {chosen === OTHER ? (
                    <TextBox
                      label="Site address"
                      hideLabel
                      data-other-address=""
                      type="url"
                      mono
                      placeholder="https://"
                      value={other}
                      onChange={(e) => setOther(e.target.value)}
                      error={err?.field('url')}
                      className="pl-[30px]"
                    />
                  ) : null}
                </RadioList>
              ) : (
                <TextBox
                  label="Site address"
                  type="url"
                  mono
                  placeholder="https://"
                  value={other}
                  onChange={(e) => {
                    setAddr(OTHER)
                    setOther(e.target.value)
                  }}
                  error={err?.field('url')}
                />
              )}
              <TextBox
                label="Name"
                placeholder={def.name}
                value={name}
                onChange={(e) => setName(e.target.value)}
                error={err?.field('name')}
              />
              <DefinitionFields
                def={def}
                values={settings}
                onChange={setSettings}
                cookie={{ value: cookie, onChange: setCookie }}
              />
            </>
          ) : null}
        </div>
      ) : null}

      {mode.at === 'address' || def ? (
        <label className="flex min-h-11 cursor-pointer items-center gap-2.5 text-[15px] phone:min-h-10">
          <input
            type="checkbox"
            checked={fs}
            onChange={(e) => setFs(e.target.checked)}
            className="h-5 w-5 flex-none accent-brass"
          />
          Route through FlareSolverr (sites behind a browser challenge)
        </label>
      ) : null}

      {step && err ? (
        <div role="alert">
          <NeedsYouCard
            tone="error"
            title={err.problem.title}
            detail={err.problem.detail}
            actions={actions.map((a) =>
              a.kind === 'fs-settings' ? (
                <span key={a.kind} className="inline-flex min-h-11 items-center text-sm phone:min-h-10">
                  {settingsLink(a.label)}
                </span>
              ) : (
                <Button
                  key={a.kind + ('url' in a ? a.url : '')}
                  size="sm"
                  variant={a.kind === 'save-off' ? 'ghost' : 'secondary'}
                  className="rounded-control"
                  disabled={save.isPending}
                  onClick={() => act(a)}
                >
                  {a.label}
                </Button>
              ),
            )}
          >
            {err.problem.fix ? <p className="m-0 text-sm text-text">{err.problem.fix}</p> : null}
          </NeedsYouCard>
        </div>
      ) : null}
      {err && !step && err.problem.fields?.length ? (
        <p role="alert" className="m-0 text-sm text-error-text">
          <span aria-hidden="true">✕ </span>
          {err.problem.fields.map((f) => f.message).join(' ')}
        </p>
      ) : null}
      <InlineProblem error={save.error && !err?.problem.fields?.length && !step ? save.error : null} />
      <InlineProblem error={removeOld.error} />
      {save.isPending ? (
        <p role="status" className="t-small m-0">
          <span aria-hidden="true">◐ </span>Testing {def?.name ?? (name.trim() || 'the indexer')}: this can
          take up to half a minute.
        </p>
      ) : null}

      <div className="flex flex-wrap items-center justify-end gap-3">
        <Button variant="secondary" className="rounded-control" onClick={onDone}>
          Cancel
        </Button>
        <Button
          variant="primary"
          className="rounded-control"
          busy={save.isPending}
          busyLabel="Testing…"
          onClick={() => submit()}
          disabled={mode.at === 'site' && !def}
        >
          Test and save
        </Button>
      </div>
    </div>
  )
}

/** After the sheet closes, the Indexers page's section comes into view with focus. */
function openSection(id: string) {
  window.setTimeout(() => {
    const el = document.getElementById(id)
    if (!el) return
    if (!el.hasAttribute('tabindex')) el.setAttribute('tabindex', '-1')
    el.focus({ preventScroll: true })
    el.scrollIntoView({ block: 'start' })
  }, 80)
}

/** The address chosen until the owner picks one: a replacement's own, else the first mirror. */
function firstChoice(mirrors: string[], given: string): string {
  if (given) return mirrors.find((m) => hostOf(m) === hostOf(given)) ?? OTHER
  return mirrors[0] ?? OTHER
}

/** Focuses a field once it has been drawn. */
function focusSoon(root: HTMLElement | null, selector: string) {
  window.requestAnimationFrame(() => root?.querySelector<HTMLElement>(selector)?.focus())
}
