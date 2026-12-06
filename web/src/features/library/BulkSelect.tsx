import { useQuery } from '@tanstack/react-query'
import { useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import {
  useBulkPlan,
  useBulkRun,
  useBulkUndo,
  type BulkChange,
  type BulkFilter,
  type BulkKind,
  type BulkResult,
} from '@/api/bulk'
import { profilesQuery, rootFoldersQuery } from '@/api/films'
import { musicProfilesQuery } from '@/api/music'
import { subtitleProfilesQuery } from '@/api/subtitles'
import { Button, cx } from '@/components/primitives'
import { Pill, RadioList, SelectBox, Sheet, SwitchLine, TextBox } from '@/components/v2'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { ShellContext } from '@/features/shell/ShellContext'
import { formatBytes } from '@/lib/format'
import { bulkNoun, folderChoice, rootKindOf, skipLine, type BulkAction } from './bulkWords'
import { bulkActions, useLongPress, useSelectKeys, type Selection, type SelectAction } from './selection'
import { ReplaceManyDialog } from './ReplaceMany'

// F29 (v0.4.1): select many titles and change them together. Select mode,
// the bar of actions, the confirm that says what will happen (the server's
// own plan, so the words are the change's), and Undo.

/** A title's checkbox in select mode: a 44 px target with the title in its name. */
export function SelectCheck({
  checked,
  label,
  onToggle,
  className,
}: {
  checked: boolean
  label: string
  onToggle: (shift: boolean) => void
  className?: string
}) {
  return (
    <label
      className={cx(
        'inline-flex h-11 w-11 flex-none cursor-pointer items-center justify-center rounded-control',
        className,
      )}
    >
      <input
        type="checkbox"
        checked={checked}
        onChange={() => {}}
        onClick={(e) => onToggle(e.shiftKey)}
        className="h-5 w-5 cursor-pointer"
        style={{ accentColor: 'var(--brass)' }}
      />
      <span className="sr-only">Select {label}</span>
    </label>
  )
}

/**
 * A grid card's cell: in select mode, its box at the top left, and the
 * card's status badge moves down below it (`data-selecting`, read by
 * PosterCard's badge), so "Wanted" never hides under the box. Long-press
 * (a phone) starts it.
 */
export function SelectableCard({
  width,
  sel,
  id,
  index,
  title,
  children,
}: {
  /** A fixed width (Films' grid); left out, the cell fills its slot. */
  width?: number
  sel?: Selection
  id: number
  index: number
  title: string
  children: ReactNode
}) {
  const press = useLongPress(() => {
    if (!sel) return
    if (!sel.on) sel.start()
    sel.toggle(id, index, false)
  })
  return (
    <div
      role={width ? 'listitem' : undefined}
      className={cx('group/select relative', width ? 'flex-none' : 'h-full')}
      style={width ? { width } : undefined}
      data-selecting={sel?.on ? '' : undefined}
      {...(sel ? press : {})}
    >
      {children}
      {sel?.on ? (
        <SelectCheck
          checked={sel.has(id)}
          label={title}
          onToggle={(shift) => sel.toggle(id, index, shift)}
          className="absolute left-1.5 top-1.5 z-10 bg-scrim-strong"
        />
      ) : null}
    </div>
  )
}

/**
 * The bar that stays while titles are picked: how many, Select all N,
 * Clear, the actions, and Done. Above the phone's tab bar.
 */
export function SelectBar({
  sel,
  kind,
  total,
  onAction,
}: {
  sel: Selection
  kind: BulkKind
  total: number
  onAction: (a: SelectAction) => void
}) {
  if (!sel.on) return null
  const none = sel.count === 0
  return (
    <div
      role="region"
      aria-label="Selected titles"
      className="fixed inset-x-0 bottom-[calc(var(--tabbar-h)+env(safe-area-inset-bottom))] z-30 border-t border-line-strong bg-raised px-4 py-2 shadow-lift phone:bottom-0 phone:pb-[max(8px,env(safe-area-inset-bottom))] wide:px-8"
    >
      <div className="mx-auto flex max-w-[1400px] flex-wrap items-center gap-x-3 gap-y-2">
        <p role="status" className="m-0 min-w-[9ch] text-sm font-semibold">
          {none ? 'None selected' : `${bulkNoun(kind, sel.count)} selected`}
        </p>
        {!sel.all && sel.count < total ? (
          <Button variant="quiet" size="sm" onClick={sel.selectAll}>
            Select all {total}
          </Button>
        ) : null}
        {!none ? (
          <Button variant="quiet" size="sm" onClick={sel.clear}>
            Clear
          </Button>
        ) : null}
        <span className="flex-1" />
        <div role="group" aria-label="Change them" className="flex flex-wrap items-center gap-2">
          {bulkActions(kind).map((a) => (
            <Button
              key={a.action}
              variant="secondary"
              size="sm"
              disabled={none}
              onClick={() => onAction(a.action)}
            >
              {a.label}
            </Button>
          ))}
        </div>
        <Button variant="quiet" size="sm" onClick={sel.stop}>
          Done
        </Button>
      </div>
    </div>
  )
}

const choiceTitle: Record<BulkAction, string> = {
  profile: 'Change the quality profile',
  monitored: 'Change monitoring',
  subtitleProfile: 'Change the subtitle profile',
  rootFolder: 'Move them to another root folder',
  search: 'Search for them',
  refresh: 'Refresh them',
  delete: 'Remove them from StayArrwhile',
}

/**
 * The confirm (F29: every bulk action asks first). The words are the
 * server's plan for this exact change: what will happen, what follows and
 * how fast, the first titles and "and N more", what's skipped and why, any
 * cost; removing files asks for the count typed. Cancel has the focus.
 */
export function BulkDialog({
  kind,
  sel,
  filter,
  target: given,
  initialProfileId,
  action,
  onClose,
  onDone,
}: {
  kind: BulkKind
  /** What is picked in select mode (or give `target`). */
  sel?: Selection
  /** Films: the grid's filters, sent instead of ids when every match is picked. */
  filter?: BulkFilter
  /** The titles without select mode: every title on a profile ("Move titles…"), or the whole library. */
  target?: { filter?: BulkFilter; ids?: number[] }
  /** The profile to start on (a default's "apply to the library"). */
  initialProfileId?: number
  action: BulkAction
  onClose: () => void
  onDone: (r: BulkResult) => void
}) {
  const plan = useBulkPlan()
  const run = useBulkRun()
  const [profileId, setProfileId] = useState(initialProfileId ?? 0)
  const [monitored, setMonitored] = useState<'on' | 'off'>('on')
  const [subtitle, setSubtitle] = useState('inherit')
  const [files, setFiles] = useState(false)
  const [rootFolderId, setRootFolderId] = useState(0)
  const [typed, setTyped] = useState('')
  const cancel = useRef<HTMLButtonElement>(null)
  const { data: videoProfiles } = useQuery({
    ...profilesQuery,
    enabled: action === 'profile' && kind !== 'artist',
  })
  const { data: musicProfiles } = useQuery({
    ...musicProfilesQuery,
    enabled: action === 'profile' && kind === 'artist',
  })
  const { data: subProfiles } = useQuery({ ...subtitleProfilesQuery, enabled: action === 'subtitleProfile' })
  const profiles = (kind === 'artist' ? musicProfiles : videoProfiles) ?? []
  const { data: roots } = useQuery({ ...rootFoldersQuery, enabled: action === 'rootFolder' })
  const folders = (roots ?? []).filter((f) => f.kind === rootKindOf(kind))

  const change: BulkChange | null = useMemo(() => {
    switch (action) {
      case 'profile':
        return profileId ? { action, profileId } : null
      case 'monitored':
        return { action, monitored: monitored === 'on' }
      case 'subtitleProfile':
        if (subtitle === 'inherit' || subtitle === 'none') return { action, subtitleMode: subtitle }
        return { action, subtitleMode: 'profile', subtitleProfileId: Number(subtitle) }
      case 'rootFolder':
        return rootFolderId ? { action, rootFolderId } : null
      case 'delete':
        return { action, deleteFiles: files }
      default:
        return { action }
    }
  }, [action, profileId, monitored, subtitle, files, rootFolderId])

  // The target is kept by what it says, not by identity: the page draws
  // again every 15 s (the shell's clock) with a new filter object, and a new
  // object here would ask for the plan again each time (138 W2-3).
  const wanted = given ?? (sel?.all && filter && kind === 'film' ? { filter } : { ids: sel?.ids() ?? [] })
  const targetKey = JSON.stringify(wanted)
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const target = useMemo(() => wanted, [targetKey])
  // The last plan stays on screen while the next one is worked out, so the
  // "Type N" box isn't taken away under someone's fingers.
  const [kept, setKept] = useState<typeof plan.data>(undefined)
  const ask = plan.mutate
  useEffect(() => {
    if (change && (target.filter || target.ids?.length))
      ask({ kind, ...target, change }, { onSuccess: setKept })
  }, [ask, change, kind, target])

  const p = plan.isError ? undefined : (plan.data ?? kept)
  const needs = p?.typeToConfirm ?? ''
  const ready = !!p && !!change && p.changes > 0 && (!needs || typed.trim() === needs) && !plan.isPending
  const confirm = () => {
    if (!change || !ready) return
    run.mutate({ kind, ...target, change, confirm: needs ? typed.trim() : undefined }, { onSuccess: onDone })
  }

  return (
    <Sheet
      open
      onOpenChange={(o) => !o && onClose()}
      title={choiceTitle[action]}
      from="center"
      narrow
      initialFocus={cancel}
      footer={
        <div className="flex flex-wrap justify-end gap-2.5">
          <Button ref={cancel} variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button
            variant={action === 'delete' ? 'danger' : 'primary'}
            disabled={!ready}
            busy={run.isPending}
            onClick={confirm}
          >
            {p && change ? p.confirmLabel : 'Choose first'}
          </Button>
        </div>
      }
    >
      <div className="flex flex-col gap-4">
        {action === 'profile' ? (
          <SelectBox
            label="Move them to"
            value={profileId ? String(profileId) : ''}
            onChange={(e) => setProfileId(Number(e.target.value))}
            options={[
              { value: '', label: 'Pick a profile' },
              ...profiles.map((pr) => ({ value: String(pr.id), label: pr.name })),
            ]}
          />
        ) : null}
        {action === 'monitored' ? (
          <RadioList
            legend="Monitoring"
            value={monitored}
            onChange={(v) => setMonitored(v as 'on' | 'off')}
            choices={[
              { value: 'on', label: 'Monitor them' },
              { value: 'off', label: 'Stop monitoring them' },
            ]}
          />
        ) : null}
        {action === 'subtitleProfile' ? (
          <SelectBox
            label="Subtitles"
            value={subtitle}
            onChange={(e) => setSubtitle(e.target.value)}
            options={[
              { value: 'inherit', label: "Their quality profile's" },
              { value: 'none', label: 'No subtitles' },
              ...(subProfiles?.profiles ?? []).map((sp) => ({ value: String(sp.id), label: sp.name })),
            ]}
          />
        ) : null}
        {action === 'rootFolder' ? (
          <SelectBox
            label="Move them to"
            help="Their folders move with their files. Each title points at its new folder once its files are there."
            value={rootFolderId ? String(rootFolderId) : ''}
            onChange={(e) => setRootFolderId(Number(e.target.value))}
            options={[
              { value: '', label: 'Pick a root folder' },
              ...folders.map((f) => ({ value: String(f.id), label: folderChoice(f, formatBytes) })),
            ]}
          />
        ) : null}
        {action === 'delete' && kind !== 'artist' ? (
          <SwitchLine
            checked={files}
            onCheckedChange={setFiles}
            title="Move their files to the recycle bin too"
            note="Off: the files stay on disk, and Plex and Jellyfin keep playing them."
          />
        ) : null}

        <div aria-live="polite" className="flex flex-col gap-3">
          {plan.isPending ? <p className="t-small m-0">Working out what this does…</p> : null}
          {p && change ? (
            <>
              <h3 className="m-0 text-base font-semibold">{p.question}</h3>
              <p className="m-0 text-[15px] leading-normal text-text-2">{p.detail}</p>
              {p.cost ? (
                <p className="m-0">
                  <Pill tone="warn">{p.cost}</Pill>
                </p>
              ) : null}
              {p.sample.length ? (
                <ul className="m-0 flex list-disc flex-col gap-0.5 pl-5 text-sm">
                  {p.sample.map((s) => (
                    <li key={s}>{s}</li>
                  ))}
                  {p.more ? <li className="list-none text-text-2">and {p.more} more</li> : null}
                </ul>
              ) : null}
              {p.skipped.length ? (
                <ul className="m-0 flex list-none flex-col gap-0.5 p-0 text-sm text-text-2">
                  {p.skipped.map((s) => (
                    <li key={s.reason}>
                      <span aria-hidden="true">○ </span>
                      {skipLine(s)}
                    </li>
                  ))}
                </ul>
              ) : null}
              {p.changes === 0 ? <p className="t-small m-0">Nothing to change.</p> : null}
              {needs ? (
                <TextBox
                  label={
                    action === 'rootFolder'
                      ? `Type ${needs} to move them and their files`
                      : `Type ${needs} to remove them and their files`
                  }
                  value={typed}
                  onChange={(e) => setTyped(e.target.value)}
                  inputMode="numeric"
                  autoComplete="off"
                />
              ) : null}
            </>
          ) : action === 'profile' && !profileId ? (
            <p className="t-small m-0">Pick a profile to see what moving them does.</p>
          ) : action === 'rootFolder' && !rootFolderId ? (
            <p className="t-small m-0">
              {roots && folders.length < 2
                ? 'There is no other root folder for them. Add one under Files and naming.'
                : 'Pick a root folder to see what moving them takes.'}
            </p>
          ) : null}
        </div>
        <InlineProblem error={plan.error ?? run.error} />
      </div>
    </Sheet>
  )
}

/**
 * After a change: what was done, as one line, with Undo for a few minutes
 * (profile, monitoring and subtitle profile).
 */
export function UndoToast({ result, onClose }: { result: BulkResult; onClose: () => void }) {
  const undo = useBulkUndo()
  const [words, setWords] = useState(result.summary)
  const canUndo = !!result.undoToken && !undo.isSuccess
  // The undo window is in the server's time: count it from the server's
  // clock, not this browser's, or a browser clock ahead of the server's
  // closes the toast at once (found by the F29 e2e, on the fixtures' clock).
  const shell = useContext(ShellContext)
  const [start] = useState(() => shell?.now ?? Date.now())
  useEffect(() => {
    const left = canUndo ? Math.max(result.undoUntil - start, 0) : 12_000
    const t = window.setTimeout(onClose, left)
    return () => window.clearTimeout(t)
  }, [canUndo, result.undoUntil, start, onClose])
  return (
    <div className="fixed bottom-[calc(var(--tabbar-h)+env(safe-area-inset-bottom)+72px)] left-4 right-4 z-40 flex flex-wrap items-center gap-3 rounded-card border border-line-strong bg-raised px-4 py-3 shadow-lift phone:bottom-20 phone:left-auto phone:right-8 phone:max-w-[520px]">
      <p role="status" className="m-0 min-w-0 flex-1 text-sm">
        <span aria-hidden="true">✓ </span>
        {words}
      </p>
      {canUndo ? (
        <Button
          variant="secondary"
          size="sm"
          busy={undo.isPending}
          onClick={() => undo.mutate(result.undoToken, { onSuccess: (r) => setWords(r.summary) })}
        >
          Undo
        </Button>
      ) : null}
      <Button variant="quiet" size="sm" onClick={onClose}>
        Dismiss
      </Button>
      <InlineProblem error={undo.error} />
    </div>
  )
}

/** The page's part: select mode, its bar, the dialog and the toast together. */
export function BulkLayer({
  kind,
  sel,
  total,
  filter,
}: {
  kind: BulkKind
  sel: Selection
  total: number
  filter?: BulkFilter
}): ReactNode {
  const [action, setAction] = useState<SelectAction | null>(null)
  const [done, setDone] = useState<BulkResult | null>(null)
  useSelectKeys(sel, action !== null)
  return (
    <>
      <SelectBar sel={sel} kind={kind} total={total} onAction={setAction} />
      {action === 'replace' && kind !== 'artist' ? (
        <ReplaceManyDialog
          target={
            sel.all && filter && kind === 'film'
              ? {
                  kind,
                  filter: {
                    search: filter.search,
                    profileId: filter.profileId,
                    qualityId: filter.qualityId,
                    genre: filter.genre,
                  },
                }
              : { kind, ids: sel.ids() }
          }
          onClose={() => setAction(null)}
        />
      ) : action && action !== 'replace' ? (
        <BulkDialog
          kind={kind}
          sel={sel}
          filter={filter}
          action={action}
          onClose={() => setAction(null)}
          onDone={(r) => {
            setAction(null)
            setDone(r)
            if (r.action === 'delete') sel.stop()
            else sel.clear()
          }}
        />
      ) : null}
      {done ? <UndoToast key={done.jobId} result={done} onClose={() => setDone(null)} /> : null}
    </>
  )
}
