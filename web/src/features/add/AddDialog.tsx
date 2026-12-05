import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { urlBase, type Schemas } from '@/api/client'
import { imageUrl } from '@/api/films'
import { useCreateRequest, useDecideRequest, type MediaRequest } from '@/api/household'
import { addOptionsQuery, titleQuery, type AddOptions, type TitleDetail } from '@/api/titles'
import { buttonClass } from '@/components/primitives'
import { Pill, SelectBox, Sheet, Skeleton, SwitchLine } from '@/components/v2'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { useIsPhone } from '@/features/shell/useIsPhone'
import { useShell } from '@/features/shell/ShellContext'
import { formatBytes } from '@/lib/format'
import { addSummary, addVerb, seasonRows, type SeasonRow } from './addWords'

export interface AddTarget {
  kind: 'film' | 'series'
  tmdbId: number
  title: string
  year?: number
  posterPath?: string
}

export interface AddDialogProps {
  target: AddTarget
  open: boolean
  onOpenChange: (open: boolean) => void
  /** Add or Ask (the account's verb: accounts approved at once add). */
  verb?: 'Add' | 'Ask'
  /** The library lists the title already: adding it is following it. */
  follow?: boolean
  /** "Approve with…": the request being approved, in place of adding. */
  approve?: ApproveTarget
  /** Where the request is made from, for the record. */
  source?: Schemas['NewMediaRequest']['source']
  /** Called once it is added, asked for or approved (with the request as it then stands). */
  onDone?: (approved?: MediaRequest) => void
}

/** The request "Approve with…" approves: who asked, with which profile, and the note to send them. */
export interface ApproveTarget {
  requestId: number
  by: string
  profileId?: number
  note?: string
}

/**
 * "Add with…" (field notes item 56; F25 proposal, Add): the one dialog for
 * adding a title, wherever Add appears. One click on Add still uses the
 * defaults; this opens from the arrow beside it.
 *
 * "What to get": a series' seasons, a switch each, locked when the library
 * has them. "How to get it": the profile, the folder, who it is for, and
 * whether to follow it and start looking now. A field with one choice
 * isn't shown. The household gets the seasons, and the profile only when
 * they are allowed several; the rest is the owner's and admins'.
 *
 * It opens on what was chosen last time for the kind, and says which
 * profile is the default. A dialog on a computer, a sheet on a phone.
 */
export function AddDialog({
  target,
  open,
  onOpenChange,
  verb = 'Add',
  follow,
  approve,
  source,
  onDone,
}: AddDialogProps) {
  const phone = useIsPhone()
  const options = useQuery({ ...addOptionsQuery(target.kind), enabled: open })
  // A series' seasons come from its page's answer (already loaded when the
  // dialog opens from there).
  const title = useQuery({
    ...titleQuery(target.kind, target.tmdbId),
    enabled: open && target.kind === 'series' && !approve,
  })
  const ready = options.data && (target.kind === 'film' || approve || title.data)
  const error = options.error ?? (target.kind === 'series' && !approve ? title.error : null)
  // The dialog is named as the button that opens it reads: "Add Northlight",
  // "Ask for Northlight", "Follow Northlight", "Approve Northlight".
  const name = approve
    ? `Approve ${target.title}`
    : verb === 'Ask'
      ? `Ask for ${target.title}`
      : `${follow ? 'Follow' : 'Add'} ${target.title}`
  return (
    <Sheet
      open={open}
      onOpenChange={onOpenChange}
      title={name}
      hideTitle
      from={phone ? 'bottom' : 'center'}
      narrow
      className="!p-0"
    >
      {error ? (
        <div className="p-5">
          <ErrorPanel
            error={error}
            onRetry={() => void (options.error ? options.refetch() : title.refetch())}
          />
        </div>
      ) : !ready ? (
        <div className="flex flex-col gap-3 p-5" aria-busy="true">
          <span className="sr-only" role="status">
            Loading the choices…
          </span>
          <Skeleton shape="text" lines={4} />
        </div>
      ) : (
        <AddForm
          // A new form for each title and for each set of remembered choices.
          key={`${target.kind}-${target.tmdbId}`}
          target={target}
          options={options.data!}
          title={title.data}
          verb={verb}
          listed={!!follow && verb === 'Add'}
          approve={approve}
          source={source}
          name={name}
          onClose={() => onOpenChange(false)}
          onDone={onDone}
        />
      )}
    </Sheet>
  )
}

function AddForm({
  target,
  options,
  title,
  verb,
  listed,
  approve,
  source,
  name,
  onClose,
  onDone,
}: {
  target: AddTarget
  options: AddOptions
  title?: TitleDetail
  verb: 'Add' | 'Ask'
  /** The library lists the title already: this follows it. */
  listed?: boolean
  approve?: ApproveTarget
  source?: Schemas['NewMediaRequest']['source']
  name: string
  onClose: () => void
  onDone?: (approved?: MediaRequest) => void
}) {
  const base = urlBase()
  const { me } = useShell()
  const create = useCreateRequest()
  const decide = useDecideRequest()
  const admin = options.admin
  const series = target.kind === 'series'
  const last = options.last

  const profiles = options.profiles
  const defaultProfile = profiles.some((p) => p.id === options.defaultProfileId)
    ? options.defaultProfileId
    : (profiles[0]?.id ?? 0)
  const has = (id: number | undefined) => !!id && profiles.some((p) => p.id === id)
  // Approving: the profile the request asked with. Adding: last time's choice.
  const startProfile = has(approve?.profileId)
    ? approve!.profileId!
    : has(last?.profileId)
      ? last!.profileId!
      : defaultProfile
  const [profileId, setProfileId] = useState(startProfile)
  const folders = options.folders
  const [folderId, setFolderId] = useState(
    last?.rootFolderId && folders.some((f) => f.id === last.rootFolderId)
      ? last.rootFolderId
      : (folders[0]?.id ?? 0),
  )
  const [forId, setForId] = useState(me.id)
  const [follow, setFollow] = useState(last?.monitored ?? true)
  const [future, setFuture] = useState(last?.futureSeasons ?? true)
  const [searchNow, setSearchNow] = useState(last?.searchNow ?? true)
  // v0.3.3: an approval's note to the asker lives here, not on the card.
  const [note, setNote] = useState(approve?.note ?? '')

  // Seasons: every one that can be asked for starts switched on for a
  // series that isn't here; for one that is, none (you pick what to add).
  const rows = useMemo(() => (series && title ? seasonRows(title) : []), [series, title])
  const free = rows.filter((r) => !r.locked).map((r) => r.number)
  const inLibrary = !!title?.inLibrary
  const [picked, setPicked] = useState<number[]>(() => (inLibrary ? [] : free))
  const whole = !inLibrary && picked.length === free.length
  // No season switched on, Future seasons on: follow it from here on.
  const futureOnly = series && !approve && admin && !inLibrary && picked.length === 0 && future
  const needPick = series && !approve && free.length > 0 && picked.length === 0 && !futureOnly
  const nothingToAsk = series && !approve && rows.length > 0 && free.length === 0

  const people = options.people
  const forSomeone = admin && forId !== me.id
  const who = people.find((p) => p.id === forId)?.name
  const followed = series ? true : follow
  const looking = followed && searchNow

  const showProfile = profiles.length > 1
  const showFolder = admin && folders.length > 1
  const showFor = admin && !approve && people.length > 1
  const how = showProfile || admin
  const defaultName = profiles.find((p) => p.id === defaultProfile)?.name ?? ''

  const doIt = () => {
    if (approve) {
      decide.mutate(
        {
          id: approve.requestId,
          action: 'approve',
          profileId: profileId || undefined,
          note: note.trim() || undefined,
          with: {
            rootFolderId: showFolder ? folderId : undefined,
            monitored: series ? undefined : follow,
            searchNow: looking,
          },
        },
        { onSuccess: (v) => (onClose(), onDone?.(v)) },
      )
      return
    }
    create.mutate(
      {
        kind: target.kind,
        tmdbId: target.tmdbId,
        source,
        seasons: series && !whole && !futureOnly ? picked : undefined,
        profileId: profileId || undefined,
        remember: true,
        ...(admin
          ? {
              rootFolderId: showFolder ? folderId : undefined,
              monitored: series ? undefined : follow,
              futureSeasons: series && !inLibrary ? future : undefined,
              futureOnly: futureOnly || undefined,
              searchNow: looking,
              onBehalfOf: forSomeone ? forId : undefined,
            }
          : {}),
      },
      { onSuccess: () => (onClose(), onDone?.()) },
    )
  }
  const pending = create.isPending || decide.isPending
  const blocked = needPick || nothingToAsk
  const action = approve
    ? 'Approve'
    : addVerb(listed ? 'Follow' : verb, { series, rows, picked, whole, who: forSomeone ? who : undefined })
  const summary = approve
    ? `Asked for by ${approve.by}.`
    : addSummary({
        series,
        rows,
        picked,
        // Future seasons is the owner's and admins' switch.
        future: admin && series && !inLibrary && future,
        futureOnly,
        followed,
        looking,
        // Asking adds nothing until someone says yes.
        asking: verb === 'Ask',
        follow: listed,
      })
  const facts = [
    series ? 'Series' : 'Film',
    target.year ? String(target.year) : '',
    series && title ? `${title.seasons.length} season${title.seasons.length === 1 ? '' : 's'}` : '',
    series && title?.network ? title.network : '',
  ].filter(Boolean)

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        if (!blocked) doIt()
      }}
      className="flex flex-col"
    >
      <header className="grid grid-cols-[56px_minmax(0,1fr)] items-center gap-4 border-b border-line-strong px-4 pb-4 pr-14 pt-1 phone:grid-cols-[64px_minmax(0,1fr)] phone:px-6 phone:py-5">
        <span className="relative block aspect-[2/3] overflow-hidden rounded-chip bg-hero">
          {target.posterPath ? (
            <img
              src={imageUrl(base, 'w185', target.posterPath)}
              alt=""
              className="absolute inset-0 h-full w-full object-cover"
            />
          ) : null}
        </span>
        <div className="flex min-w-0 flex-col gap-1">
          {/* The sheet carries this as its (spoken) title: this is the one you see. */}
          <p aria-hidden="true" className="m-0 text-xl font-bold leading-tight phone:text-[22px]">
            {name}
          </p>
          <p className="t-small m-0">{facts.join(' · ')}</p>
        </div>
      </header>

      {series && !approve ? (
        <section
          aria-labelledby="add-what"
          className="border-b border-line-strong px-4 py-4 phone:px-6 phone:py-5"
        >
          <h3 id="add-what" className="m-0 text-[15px] font-semibold">
            What to get
          </h3>
          <p className="t-small m-0 mt-1">
            {nothingToAsk
              ? 'Every season is already here or asked for.'
              : rows.some((r) => r.locked)
                ? 'Seasons you already have, follow or have asked for are locked.'
                : 'Every season, unless you switch some off.'}
            {title?.specials ? ' Specials are followed from the series’ page once it is here.' : ''}
          </p>
          <div className="mt-2 flex flex-col divide-y divide-line-strong/60">
            {[...rows].reverse().map((r) => (
              <SeasonSwitch
                key={r.number}
                row={r}
                on={r.locked ? r.lockedOn : picked.includes(r.number)}
                onChange={(on) =>
                  setPicked(
                    on ? [...picked, r.number].sort((a, b) => a - b) : picked.filter((n) => n !== r.number),
                  )
                }
              />
            ))}
            {admin && !inLibrary ? (
              <SwitchLine
                checked={future}
                onCheckedChange={setFuture}
                title="Future seasons"
                note="Follow the series as it continues"
              />
            ) : null}
          </div>
        </section>
      ) : null}

      {approve ? (
        <section className="border-b border-line-strong px-4 py-4 phone:px-6 phone:py-5">
          <label htmlFor="approve-note" className="m-0 block text-[15px] font-semibold">
            Note (optional)
          </label>
          <p id="approve-note-help" className="t-small m-0 mt-1">
            {approve.by} sees it with the approval.
          </p>
          <input
            id="approve-note"
            aria-describedby="approve-note-help"
            value={note}
            maxLength={500}
            onChange={(e) => setNote(e.target.value)}
            className="mt-2 h-11 w-full rounded-control border border-line-strong bg-panel px-3 text-[15px] text-text placeholder:text-text-2"
          />
        </section>
      ) : null}

      {how ? (
        <section
          aria-labelledby="add-how"
          className="border-b border-line-strong px-4 py-4 phone:px-6 phone:py-5"
        >
          <h3 id="add-how" className="m-0 text-[15px] font-semibold">
            How to get it
          </h3>
          <p className="t-small m-0 mt-1">
            {last ? 'Filled in from last time.' : 'Filled in with the defaults.'}
            {admin ? ' Only you and other admins see this half.' : ''}
          </p>
          <div className="mt-3.5 grid grid-cols-1 gap-x-5 gap-y-4 phone:grid-cols-2">
            {showProfile ? (
              <SelectBox
                label="Quality profile"
                value={String(profileId)}
                onChange={(e) => setProfileId(Number(e.target.value))}
                options={profiles.map((p) => ({
                  value: String(p.id),
                  label: p.id === defaultProfile ? `${p.name} (the default)` : p.name,
                }))}
                help={
                  admin ? (
                    <>
                      {profileId === defaultProfile
                        ? `The default for ${series ? 'series' : 'films'}: what one click on Add uses.`
                        : `Not the default (${defaultName}), which one click on Add uses.`}{' '}
                      <Link to="/profiles" onClick={onClose} className="underline underline-offset-2">
                        Change the default
                      </Link>
                    </>
                  ) : undefined
                }
              />
            ) : null}
            {showFolder ? (
              <SelectBox
                label="Folder"
                value={String(folderId)}
                onChange={(e) => setFolderId(Number(e.target.value))}
                options={folders.map((f) => ({
                  value: String(f.id),
                  label: f.freeBytes >= 0 ? `${f.path} · ${formatBytes(f.freeBytes)} free` : f.path,
                }))}
              />
            ) : null}
            {showFor ? (
              <SelectBox
                label="Add it for"
                value={String(forId)}
                onChange={(e) => setForId(Number(e.target.value))}
                options={people.map((p) => ({
                  value: String(p.id),
                  label: p.id === me.id ? `Me (${p.name})` : p.name,
                }))}
                help="Pick someone and it counts as theirs, and they're told when it's ready."
              />
            ) : null}
            {admin ? (
              <div className="flex flex-col phone:col-span-2">
                {!series ? (
                  <SwitchLine
                    checked={follow}
                    onCheckedChange={setFollow}
                    title="Follow it"
                    note="Look for it, and upgrade it until the profile is met"
                  />
                ) : null}
                <SwitchLine
                  checked={looking}
                  onCheckedChange={setSearchNow}
                  disabled={!followed}
                  title="Start looking as soon as it's added"
                  note={
                    !followed
                      ? 'It will be listed but not looked for.'
                      : searchNow
                        ? undefined
                        : 'The next RSS sync or missing search finds it.'
                  }
                />
              </div>
            ) : null}
          </div>
        </section>
      ) : null}

      <footer className="sticky bottom-0 flex flex-wrap items-center gap-2.5 bg-raised px-4 py-3.5 phone:px-6 phone:py-4">
        <p className="t-small m-0 min-w-0 basis-full phone:basis-0 phone:flex-1" role="status">
          {needPick ? <Pill tone="idle">Pick at least one season</Pill> : summary}
        </p>
        <InlineProblem error={create.error ?? decide.error} />
        <button
          type="button"
          onClick={onClose}
          className={buttonClass('secondary', 'md', 'rounded-control max-phone:flex-1')}
        >
          Cancel
        </button>
        <button
          type="submit"
          aria-disabled={blocked || undefined}
          disabled={pending}
          className={buttonClass(
            blocked ? 'secondary' : 'primary',
            'md',
            'rounded-control max-phone:flex-[2]',
          )}
        >
          {action}
        </button>
      </footer>
    </form>
  )
}

function SeasonSwitch({
  row,
  on,
  onChange,
}: {
  row: SeasonRow
  on: boolean
  onChange: (on: boolean) => void
}) {
  return (
    <SwitchLine
      checked={on}
      onCheckedChange={onChange}
      disabled={row.locked}
      title={row.name}
      note={row.line}
      status={<Pill tone={row.tone}>{row.state}</Pill>}
    />
  )
}
