import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { api, unwrap } from '@/api/client'
import {
  householdKeys,
  requestsQuery,
  roleLabel,
  signInLabel,
  usePatchUser,
  userOptionsQuery,
  userQuery,
  type HouseholdUser,
  type MediaRequest,
  type UserNotify,
  type UserPatch,
} from '@/api/household'
import {
  Button,
  buttonClass,
  cx,
  DataTable,
  Dial,
  SelectField,
  StatusText,
  Stepper,
  Switch,
  type Column,
} from '@/components/primitives'
import { formatWhen } from '@/lib/format'
import { Avatar, QuotaSegments, RequestPill, Thumb } from '@/features/requests/bits'
import { kindWord } from '@/features/requests/words'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { Page as PageFrame, DividedGrid } from '@/components/v2'
import { useShell } from '@/features/shell/ShellContext'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { SetPassword } from './Password'
import { allPages, pageLabels, type Page } from '@/app/pages'

const routeApi = getRouteApi('/app/settings/users/$id')

interface Draft {
  film: number
  series: number
  autoApprove: boolean
  permissions: string[]
  profiles: number[]
  notify: UserNotify
  maxCertification: string
  role: string
  /** F7: the pages a member or kids account may open, and where it lands. */
  pages: Page[]
  landing: Page | ''
}

function draftOf(u: HouseholdUser): Draft {
  const q = (k: string) => u.quotas.find((x) => x.kind === k)?.limit ?? -1
  return {
    film: q('film'),
    series: q('series'),
    autoApprove: u.autoApprove,
    permissions: [...u.permissions],
    profiles: [...u.allowedProfiles],
    notify: { ...u.notify },
    maxCertification: u.maxCertification,
    role: u.role,
    pages: [...u.pages],
    landing: u.landingPage,
  }
}

/** One household member (D2User). */
export function UserPage() {
  const { id } = routeApi.useParams()
  const uid = Number(id)
  const user = useQuery(userQuery(uid))
  usePageTitle(user.data?.displayName ?? 'User')
  if (user.error) {
    return (
      <PageFrame>
        <ErrorPanel error={user.error} onRetry={() => void user.refetch()} />
      </PageFrame>
    )
  }
  if (!user.data) {
    return (
      <PageFrame>
        <p className="m-0 font-mono text-xs text-text-2">◐ Loading…</p>
      </PageFrame>
    )
  }
  return <UserView key={user.data.id} u={user.data} />
}

function UserView({ u }: { u: HouseholdUser }) {
  const { now, summary, me } = useShell()
  const tz = summary?.timeZone ?? 'UTC'
  const opts = useQuery(userOptionsQuery)
  const reqs = useQuery(requestsQuery('all', u.id))
  const patch = usePatchUser(u.id)
  const [draft, setDraft] = useState<Draft>(() => draftOf(u))
  const base = useMemo(() => draftOf(u), [u])
  const dirty = JSON.stringify(base) !== JSON.stringify(draft)
  const owner = u.role === 'owner'
  const adminish = u.role === 'owner' || u.role === 'admin'
  const list = reqs.data?.requests ?? []
  const pending = list.filter((r) => r.status === 'pending')
  const searching = list.filter((r) => r.status === 'searching' || r.status === 'approved')
  const can = (p: string) => adminish || draft.permissions.includes(p)
  // F7: switching a page off that they land on moves the landing page to
  // the first page left.
  const setPage = (page: Page, on: boolean) => {
    const pages = allPages.filter((x) => (x === page ? on : draft.pages.includes(x)))
    const landing = draft.landing && pages.includes(draft.landing) ? draft.landing : (pages[0] ?? '')
    setDraft({ ...draft, pages, landing })
  }
  const noPages = !adminish && draft.pages.length === 0

  const save = () => {
    const body: UserPatch = {}
    if (draft.film !== base.film || draft.series !== base.series)
      body.quotas = [
        { kind: 'film', limit: draft.film, periodDays: 7 },
        { kind: 'series', limit: draft.series, periodDays: 7 },
      ]
    if (draft.autoApprove !== base.autoApprove) body.autoApprove = draft.autoApprove
    if (JSON.stringify(draft.permissions) !== JSON.stringify(base.permissions))
      body.permissions = draft.permissions
    if (JSON.stringify(draft.profiles) !== JSON.stringify(base.profiles))
      body.allowedProfiles = draft.profiles
    if (JSON.stringify(draft.notify) !== JSON.stringify(base.notify)) body.notify = draft.notify
    if (draft.maxCertification !== base.maxCertification) body.maxCertification = draft.maxCertification
    if (draft.role !== base.role) body.role = draft.role as UserPatch['role']
    if (!adminish && JSON.stringify(draft.pages) !== JSON.stringify(base.pages)) body.pages = draft.pages
    if (!adminish && draft.landing && draft.landing !== base.landing) body.landingPage = draft.landing
    patch.mutate(body, { onSuccess: (nu) => setDraft(draftOf(nu)) })
  }

  const statusLine = u.suspended
    ? `▲ Suspended · ${roleLabel(u.role).toLowerCase()} · joined ${formatWhen(u.createdAt, now, tz)}`
    : `● ${roleLabel(u.role)} · signs in with ${signInLabel(u.authSource)} · joined ${new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', year: 'numeric', timeZone: tz }).format(u.createdAt)}`

  return (
    <PageFrame>
      <section
        aria-labelledby="user-h"
        className="flex flex-col gap-6 rounded-md border border-line bg-panel p-6"
      >
        <nav
          aria-label="Breadcrumb"
          className="flex flex-wrap items-center gap-2 font-mono text-xs text-text-2"
        >
          <Link to="/settings/general" className="tap">
            Settings
          </Link>
          <span aria-hidden="true">/</span>
          <Link to="/settings/users" className="tap">
            Users
          </Link>
          <span aria-hidden="true">/</span>
          <span aria-current="page" className="text-text">
            {u.displayName}
          </span>
        </nav>
        <div className="flex flex-wrap items-end justify-between gap-5">
          <div className="flex items-center gap-4">
            <Avatar name={u.displayName} role={u.role} size={72} />
            <div className="flex flex-col gap-2">
              <span className={cx('text-sm font-semibold', u.suspended ? 'text-warn' : 'text-teal')}>
                {statusLine}
              </span>
              <h1 id="user-h" className="t-page m-0">
                {u.displayName}
              </h1>
            </div>
          </div>
          <div className="flex flex-wrap gap-2.5">
            <Button variant="primary" onClick={save} disabled={!dirty || noPages} busy={patch.isPending}>
              {dirty ? 'Save changes' : 'Saved'}
            </Button>
            {pending[0] ? (
              <Link to="/requests" className={buttonClass('secondary', 'md')}>
                Review {pending[0].title}
              </Link>
            ) : null}
          </div>
        </div>
        <InlineProblem error={patch.error} />
        <dl className="m-0 grid grid-cols-2 gap-x-8 gap-y-3 sm:grid-cols-4">
          {[
            [
              'requests',
              String(u.stats.total),
              `since ${formatWhen(u.createdAt, now, tz).replace(/ \d\d:\d\d$/, '')}`,
              'text-text',
            ],
            ['available', String(u.stats.available), 'on disk now', 'text-ok'],
            ['in progress', String(searching.length), searching[0]?.title ?? 'nothing', 'text-teal'],
            ['pending', String(pending.length), pending[0]?.title ?? 'nothing waiting', 'text-warn'],
          ].map(([k, v, sub, c]) => (
            <div key={k} className="flex flex-col gap-0.5">
              <dt className="t-label first-letter:uppercase">{k}</dt>
              <dd className={cx('m-0 font-mono text-[26px] font-semibold leading-tight', c)}>{v}</dd>
              <dd className="m-0 font-mono text-xs text-text-2">{sub}</dd>
            </div>
          ))}
        </dl>
      </section>

      <div className="grid gap-8 lg:grid-cols-2">
        <section aria-labelledby="quota-h" className="flex flex-col gap-4">
          <h2 id="quota-h" className="t-section m-0">
            Quotas <span className="t-small font-sans font-normal">this week · resets Monday</span>
          </h2>
          {adminish ? (
            <p className="m-0 text-sm text-text-2">
              {owner ? 'The owner' : 'Admins'} add titles directly, so there is no quota.
            </p>
          ) : (
            <DividedGrid rounded="md" cols={{ sm: 2 }}>
              {(['film', 'series'] as const).map((k) => (
                <QuotaDial
                  key={k}
                  kind={k}
                  used={u.quotas.find((q) => q.kind === k)?.used ?? 0}
                  limit={k === 'film' ? draft.film : draft.series}
                  allowed={can(k === 'film' ? 'request_film' : 'request_series')}
                  note={list.filter((r) => r.kind === k && r.status === 'pending').map((r) => r.title)[0]}
                  onLimit={(v) => setDraft({ ...draft, [k]: v })}
                />
              ))}
            </DividedGrid>
          )}
          {adminish ? null : (
            <div className="flex items-start justify-between gap-4 rounded-md border border-line bg-panel p-4">
              <span className="flex flex-col gap-1">
                <span className="font-semibold">Auto-approve</span>
                <span role="status" className="text-[13px] leading-snug text-text-2">
                  {draft.autoApprove
                    ? `On. New requests inside the quota and an allowed profile are approved and searched at once.${pending.length ? ` ${pending[0]!.title} was asked earlier and still waits for you.` : ''}`
                    : `Off. Every request from ${u.displayName} waits for your decision.${pending.length ? ` ${pending[0]!.title} is waiting now.` : ''}`}
                </span>
              </span>
              <Switch
                checked={draft.autoApprove}
                onCheckedChange={(v) => setDraft({ ...draft, autoApprove: v })}
                label={`Auto-approve requests from ${u.displayName}`}
              />
            </div>
          )}
        </section>

        <section aria-labelledby="pages-h" className="flex flex-col gap-4">
          <h2 id="pages-h" className="t-section m-0">
            Pages{' '}
            <span className="t-small font-sans font-normal">
              {adminish
                ? 'every page'
                : `${draft.pages.length} of ${allPages.length} on${draft.landing ? ` · lands on ${pageLabels[draft.landing]}` : ''}`}
            </span>
          </h2>
          {adminish ? (
            <p className="m-0 text-sm text-text-2">Owners and admins see every page and land on Home.</p>
          ) : (
            <>
              <DividedGrid as="ul" aria-labelledby="pages-h" rounded="md">
                {(opts.data?.pages ?? []).map((p) => (
                  <li key={p.key} className="flex items-center justify-between gap-3 bg-panel px-4 py-1.5">
                    <span className="flex items-center gap-2">
                      <span className="text-[15px]">{p.label}</span>
                      {draft.landing === p.key ? (
                        <span className="font-mono text-[11px] font-semibold tracking-[0.06em] text-brass">
                          ◆ LANDS HERE
                        </span>
                      ) : null}
                    </span>
                    <Switch
                      checked={draft.pages.includes(p.key)}
                      onCheckedChange={(v) => setPage(p.key, v)}
                      label={`Show ${p.label} to ${u.displayName}`}
                    />
                  </li>
                ))}
              </DividedGrid>
              {noPages ? (
                <p role="alert" className="m-0 text-sm text-warn">
                  <strong>▲ No page allowed.</strong> {u.displayName} could only open their account. Allow at
                  least one page.
                </p>
              ) : (
                <SelectField
                  label="Lands on"
                  help="Where they arrive after signing in: one of the pages they can open."
                  value={draft.landing}
                  onChange={(e) => setDraft({ ...draft, landing: e.target.value as Page })}
                  options={draft.pages.map((pg) => ({ value: pg, label: pageLabels[pg] }))}
                  className="max-w-[260px]"
                />
              )}
            </>
          )}
        </section>

        <section aria-labelledby="perm-h" className="flex flex-col gap-4">
          <h2 id="perm-h" className="t-section m-0">
            Permissions{' '}
            <span className="t-small font-sans font-normal">
              {adminish
                ? 'everything · '
                : `${draft.permissions.length} of ${opts.data?.permissions.length ?? 6} on · `}
              role {roleLabel(draft.role)}
            </span>
          </h2>
          {!owner && me.role === 'owner' ? (
            <SelectField
              label="Role"
              value={draft.role}
              onChange={(e) => setDraft({ ...draft, role: e.target.value })}
              options={[
                { value: 'member', label: 'Member' },
                { value: 'kids', label: 'Kids' },
                { value: 'admin', label: 'Admin' },
              ]}
              className="max-w-[260px]"
            />
          ) : null}
          <DividedGrid as="ul" rounded="md">
            {(opts.data?.permissions ?? []).map((p) => (
              <li key={p.key} className="flex items-center justify-between gap-3 bg-panel px-4 py-1.5">
                <span className="text-[15px]">{p.label}</span>
                <Switch
                  checked={can(p.key)}
                  disabled={adminish}
                  onCheckedChange={(v) =>
                    setDraft({
                      ...draft,
                      permissions: v
                        ? [...draft.permissions, p.key]
                        : draft.permissions.filter((x) => x !== p.key),
                    })
                  }
                  label={p.label}
                />
              </li>
            ))}
          </DividedGrid>
          {draft.role === 'kids' ? (
            <SelectField
              label="Show titles up to"
              help={`Certification in ${opts.data?.country ?? 'GB'}. Titles without a known rating stay hidden.`}
              value={draft.maxCertification}
              onChange={(e) => setDraft({ ...draft, maxCertification: e.target.value })}
              options={(opts.data?.certifications ?? []).map((c) => ({ value: c, label: c }))}
              className="max-w-[260px]"
            />
          ) : null}
          {adminish ? null : (
            <>
              <h3 id="prof-h" className="m-0 mt-2 text-[15px] font-semibold">
                Allowed profiles ·{' '}
                <Link to="/profiles" className="underline underline-offset-2">
                  edit profiles
                </Link>
              </h3>
              <DividedGrid as="ul" aria-labelledby="prof-h" rounded="md">
                {(opts.data?.profiles ?? []).map((p) => {
                  const on = draft.profiles.includes(p.id)
                  return (
                    <li key={p.id} className="flex items-center justify-between gap-3 bg-panel px-4 py-1.5">
                      <span className="flex items-center gap-2">
                        <span className="text-[15px]">{p.name}</span>
                        {draft.profiles[0] === p.id ? (
                          <span className="font-mono text-[11px] font-semibold tracking-[0.06em] text-brass">
                            ◆ DEFAULT
                          </span>
                        ) : null}
                      </span>
                      <Switch
                        checked={on}
                        onCheckedChange={(v) =>
                          setDraft({
                            ...draft,
                            profiles: v
                              ? [...draft.profiles, p.id]
                              : draft.profiles.filter((x) => x !== p.id),
                          })
                        }
                        label={`Allow ${p.name} for ${u.displayName}`}
                      />
                    </li>
                  )
                })}
              </DividedGrid>
              {draft.profiles.length === 0 ? (
                <p role="alert" className="m-0 text-sm text-warn">
                  <strong>▲ No profile allowed.</strong> {u.displayName} can browse but every request will be
                  refused. Allow at least one.
                </p>
              ) : null}
            </>
          )}
        </section>
      </div>

      <History u={u} list={list} loading={reqs.isLoading} />

      <div className="grid gap-8 lg:grid-cols-2">
        <div className="flex flex-col gap-8">
          <Links u={u} canChange={me.role === 'owner' || !adminish || u.id === me.id} />
          {u.hasPassword && u.id !== me.id && !owner && (u.role !== 'admin' || me.role === 'owner') ? (
            <section aria-labelledby="pw-h" className="flex flex-col gap-3">
              <h2 id="pw-h" className="t-section m-0">
                Password
              </h2>
              <p className="m-0 text-[13px] leading-snug text-text-2">
                {u.displayName} signs in with a password here. If they’ve forgotten it, set a new one.
              </p>
              <SetPassword id={u.id} name={u.displayName} />
            </section>
          ) : null}
        </div>
        <section aria-labelledby="ntf-h" className="flex flex-col gap-4">
          <h2 id="ntf-h" className="t-section m-0">
            Notifications to {u.displayName}
          </h2>
          <NotifyChoices
            notify={draft.notify}
            via={u.via}
            name={u.displayName}
            onChange={(n) => setDraft({ ...draft, notify: n })}
          />
        </section>
      </div>

      {owner ? null : <Danger u={u} />}
    </PageFrame>
  )
}

function QuotaDial({
  kind,
  used,
  limit,
  allowed,
  note,
  onLimit,
}: {
  kind: 'film' | 'series'
  used: number
  limit: number
  allowed: boolean
  note?: string
  onLimit: (v: number) => void
}) {
  const label = kind === 'film' ? 'Films' : 'Series'
  const unlimited = limit < 0
  const full = !unlimited && (limit === 0 || used >= limit)
  const pct = unlimited ? 0 : limit === 0 ? 0 : Math.min(100, (used / limit) * 100)
  const state = !allowed
    ? '○ switched off'
    : unlimited
      ? '○ no limit'
      : limit === 0
        ? '▲ none allowed'
        : full
          ? '▲ used up'
          : `✓ ${limit - used} left`
  return (
    <div className="flex flex-col items-center gap-2.5 bg-panel p-5">
      <span className="flex w-full items-baseline justify-between">
        <span className="t-label inline-block first-letter:uppercase">{label}</span>
        <span className={cx('font-mono text-xs', !allowed ? 'text-text-2' : full ? 'text-warn' : 'text-ok')}>
          {state}
        </span>
      </span>
      <Dial
        value={pct}
        size={148}
        ticks={Math.max(2, (unlimited ? 3 : limit) + 1)}
        tone={!allowed ? 'idle' : full ? 'warn' : 'progress'}
        decorative
      >
        <span className="font-mono text-[10px] tracking-[0.14em] text-text-2">USED</span>
      </Dial>
      <span
        className={cx('font-mono text-[40px] font-semibold leading-none', full ? 'text-warn' : 'text-teal')}
      >
        {used} / {unlimited ? '∞' : limit}
      </span>
      <span className="w-full">
        <QuotaSegments used={used} limit={limit} label={`${label} this week`} />
      </span>
      <Stepper
        label={`${label} per week`}
        options={[-1, ...Array.from({ length: 11 }, (_, i) => i)]}
        value={limit}
        onChange={onLimit}
        format={(v) => (v < 0 ? 'no limit' : `${v} per week`)}
        decreaseLabel={`Allow one fewer ${kind} per week`}
        increaseLabel={`Allow one more ${kind} per week`}
      />
      <span
        role="status"
        className={cx(
          'min-h-11 phone:min-h-9 text-center font-mono text-xs leading-normal',
          !allowed || limit === 0 ? 'text-warn' : 'text-text-2',
        )}
      >
        {!allowed
          ? `“Request ${label.toLowerCase()}” is off under permissions, so this quota is not used.`
          : limit === 0
            ? 'A limit of 0 blocks new requests until Monday.'
            : note
              ? `${note}, waiting for you`
              : 'Nothing waiting this week'}
      </span>
    </div>
  )
}

function History({ u, list, loading }: { u: HouseholdUser; list: MediaRequest[]; loading: boolean }) {
  const { now, summary } = useShell()
  const tz = summary?.timeZone ?? 'UTC'
  const [filter, setFilter] = useState<'all' | 'open' | 'available'>('all')
  const open = list.filter((r) => r.status !== 'available' && r.status !== 'declined')
  const avail = list.filter((r) => r.status === 'available')
  const shown = filter === 'all' ? list : filter === 'open' ? open : avail
  const cols: Column<MediaRequest>[] = [
    {
      key: 'title',
      header: 'Title',
      render: (r) => (
        <span className="flex min-w-[200px] items-center gap-3 py-1.5">
          <Thumb path={r.posterPath} />
          <span className="flex flex-col gap-0.5">
            <span className="font-semibold">{r.title}</span>
            <span className="font-mono text-xs text-text-2">{kindWord(r.kind)}</span>
          </span>
        </span>
      ),
    },
    {
      key: 'when',
      header: 'Asked',
      render: (r) => <span className="font-mono text-xs">{formatWhen(r.createdAt, now, tz)}</span>,
    },
    { key: 'profile', header: 'Profile', render: (r) => r.profileName || '—' },
    { key: 'status', header: 'Status', render: (r) => <RequestPill r={r} /> },
    {
      key: 'next',
      header: 'Outcome',
      render: (r) => <span className="block min-w-[220px] text-sm text-text-2">{r.next}</span>,
    },
  ]
  return (
    <section aria-labelledby="hist-h" className="flex flex-col gap-3.5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <h2 id="hist-h" className="t-section m-0">
          Request history{' '}
          <span className="t-small font-sans font-normal">
            {shown.length} of {list.length} · {avail.length} available · {open.length} in progress
          </span>
        </h2>
        <div
          role="group"
          aria-label="Filter requests"
          className="flex overflow-hidden rounded-md border border-line-strong"
        >
          {(
            [
              ['all', `All ${list.length}`],
              ['open', `In progress ${open.length}`],
              ['available', `Available ${avail.length}`],
            ] as const
          ).map(([id, label]) => (
            <button
              key={id}
              type="button"
              aria-pressed={filter === id}
              onClick={() => setFilter(id)}
              className={cx(
                'h-11 phone:h-10 border-0 px-3.5 font-sans text-sm',
                filter === id ? 'bg-brass font-bold text-brass-ink' : 'bg-panel font-semibold text-text',
              )}
            >
              {label}
            </button>
          ))}
        </div>
      </div>
      <DataTable
        caption={`${u.displayName}'s requests`}
        columns={cols}
        rows={shown}
        rowKey={(r) => r.id}
        minWidth={760}
        loading={loading}
        empty={`${u.displayName} hasn't asked for anything yet.`}
      />
    </section>
  )
}

/** canChange: only the owner links or unlinks accounts on the owner and on
 *  other admins, since a linked account signs in as that person (item 130). */
function Links({ u, canChange }: { u: HouseholdUser; canChange: boolean }) {
  const { now, summary } = useShell()
  const tz = summary?.timeZone ?? 'UTC'
  const qc = useQueryClient()
  const opts = useQuery(userOptionsQuery)
  const patch = usePatchUser(u.id)
  const [pick, setPick] = useState('')
  const free = (opts.data?.serverUsers ?? []).filter((x) => !x.linkedTo)
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: householdKeys.user(u.id) })
    void qc.invalidateQueries({ queryKey: householdKeys.options })
  }
  const link = useMutation({
    mutationFn: () => {
      const [serverId, externalId] = pick.split(':')
      return unwrap(
        api.POST('/users/{id}/links', {
          params: { path: { id: u.id } },
          body: { serverId: Number(serverId), externalId: externalId ?? '' },
        }),
      )
    },
    onSuccess: refresh,
  })
  const unlink = useMutation({
    mutationFn: (serverId: number) =>
      unwrap(api.DELETE('/users/{id}/links/{serverId}', { params: { path: { id: u.id, serverId } } })),
    onSuccess: refresh,
  })
  const hasJF = u.links.some((l) => l.serverKind === 'jellyfin')
  return (
    <section aria-labelledby="link-h" className="flex flex-col gap-4">
      <h2 id="link-h" className="t-section m-0">
        Linked accounts{' '}
        <span className="t-small font-sans font-normal">
          {u.links.length} ·{' '}
          <Link to="/settings/connections" className="underline underline-offset-2">
            connections
          </Link>
        </span>
      </h2>
      <DividedGrid as="ul" rounded="md">
        {u.links.map((l) => (
          <li key={l.serverId} className="flex flex-col gap-3 bg-panel p-4">
            <div className="flex flex-wrap items-center gap-3">
              <span
                aria-hidden="true"
                className={cx(
                  'flex h-11 w-11 items-center justify-center rounded-full border',
                  l.serverKind === 'plex' ? 'border-brass' : 'border-teal',
                )}
              >
                <span
                  className={cx('h-3.5 w-3.5 rounded-full', l.serverKind === 'plex' ? 'bg-brass' : 'bg-teal')}
                />
              </span>
              <span className="flex flex-1 flex-col gap-0.5">
                <span className="font-semibold">{signInLabel(l.serverKind)}</span>
                <span className="font-mono text-xs text-text-2">
                  {l.displayName || l.externalId} · {l.serverName}
                  {l.serverKind === 'plex' ? ' · via plex.tv' : ''}
                </span>
              </span>
              <StatusText tone="ok">{u.authSource === l.serverKind ? 'Sign-in' : 'Linked'}</StatusText>
            </div>
            <p className="m-0 text-[13px] leading-snug text-text-2">
              {l.serverKind === 'jellyfin'
                ? `${u.displayName} can sign in here with this Jellyfin account, so there is no separate password.${l.lastSignInAt ? ` Last signed in ${formatWhen(l.lastSignInAt, now, tz)}.` : ' Not signed in with it yet.'}`
                : l.hasToken
                  ? `Plex watchlist: ${l.lastSyncNote || 'not synced yet'}.`
                  : `${u.displayName} signs in with this Plex account.`}
            </p>
            {l.serverKind === 'plex' && l.hasToken ? (
              <div className="flex items-center justify-between gap-3">
                <span className="flex flex-col gap-0.5">
                  <span className="text-[15px]">Plex watchlist sync</span>
                  <span role="status" className="text-[13px] text-text-2">
                    {l.watchlistSync
                      ? `On. Titles ${u.displayName} adds to the Plex watchlist arrive here as requests and count against the quota.`
                      : `Off. ${u.displayName}'s Plex watchlist is ignored.`}
                  </span>
                </span>
                <Switch
                  checked={l.watchlistSync}
                  onCheckedChange={(v) => patch.mutate({ watchlist: { serverId: l.serverId, on: v } })}
                  label={`Plex watchlist sync for ${u.displayName}`}
                />
              </div>
            ) : null}
            {canChange ? (
              <div>
                <Button
                  variant="secondary"
                  size="sm"
                  busy={unlink.isPending}
                  onClick={() => unlink.mutate(l.serverId)}
                >
                  Unlink {signInLabel(l.serverKind)}
                </Button>
              </div>
            ) : null}
          </li>
        ))}
        {u.links.length === 0 ? (
          <li className="bg-panel p-4 text-sm text-text-2">
            No media server account yet. {u.displayName} can link Plex from their own account page
            {canChange ? ', or you can pick their Jellyfin account below.' : '.'}
          </li>
        ) : null}
      </DividedGrid>
      {!canChange ? (
        <p className="m-0 text-[13px] leading-snug text-text-2">
          Only the owner links or unlinks accounts here, because a linked account signs in as {u.displayName}.
        </p>
      ) : null}
      {canChange && !hasJF && free.length > 0 ? (
        <div className="flex flex-wrap items-end gap-3">
          <SelectField
            label="Link a Jellyfin account"
            value={pick}
            onChange={(e) => setPick(e.target.value)}
            options={[
              { value: '', label: 'Pick an account…' },
              ...free.map((x) => ({
                value: `${x.serverId}:${x.externalId}`,
                label: `${x.name} · ${x.server}`,
              })),
            ]}
          />
          <Button variant="secondary" disabled={!pick} busy={link.isPending} onClick={() => link.mutate()}>
            Link
          </Button>
        </div>
      ) : null}
      <InlineProblem error={link.error ?? unlink.error ?? patch.error} />
    </section>
  )
}

/** Events × ways for one person (shared with the member's own account page). */
export function NotifyChoices({
  notify,
  via,
  name,
  onChange,
}: {
  notify: UserNotify
  via: Record<string, string>
  name: string
  onChange: (n: UserNotify) => void
}) {
  const events: Array<[keyof UserNotify, string]> = [
    ['approved', 'A request is approved'],
    ['available', 'It is available to watch'],
    ['declined', 'A request is declined'],
    ['upgraded', 'A title is upgraded'],
  ]
  const ways: Array<[keyof UserNotify, string]> = [
    ['jellyfin', 'Jellyfin'],
    ['plex', 'Plex'],
    ['email', 'Email'],
    ['ntfy', 'ntfy'],
  ]
  const on = ways.filter(([k]) => notify[k]).map(([, l]) => l)
  return (
    <div className="flex flex-col gap-4">
      <span className="font-mono text-xs text-text-2">
        {on.length
          ? `${events.filter(([k]) => notify[k]).length} events · via ${on.join(' and ')}`
          : '▲ no way switched on'}
      </span>
      <DividedGrid rounded="md" cols={{ sm: 2 }}>
        <div className="flex flex-col bg-panel p-4">
          <span className="t-label mb-1">Tell {name} when</span>
          {events.map(([k, label]) => (
            <span key={k} className="flex items-center justify-between gap-3">
              <span className="text-[15px]">{label}</span>
              <Switch
                checked={!!notify[k]}
                onCheckedChange={(v) => onChange({ ...notify, [k]: v })}
                label={label}
                showText={false}
              />
            </span>
          ))}
        </div>
        <div className="flex flex-col bg-panel p-4">
          <span className="t-label mb-1">Send it via</span>
          {ways.map(([k, label]) => {
            const note = via[k] ?? ''
            const warn = note.startsWith('▲') && !!notify[k]
            return (
              <span key={k} className="flex items-center justify-between gap-3">
                <span className="flex flex-col">
                  <span className="text-[15px]">{label}</span>
                  <span className={cx('font-mono text-xs', warn ? 'text-warn' : 'text-text-2')}>{note}</span>
                </span>
                <Switch
                  checked={!!notify[k]}
                  onCheckedChange={(v) => onChange({ ...notify, [k]: v })}
                  label={label}
                  showText={false}
                />
              </span>
            )
          })}
          {notify.ntfy ? (
            <label className="mt-2 flex flex-col gap-1 text-sm">
              <span className="t-label">ntfy topic</span>
              <input
                value={notify.ntfyTopic}
                onChange={(e) => onChange({ ...notify, ntfyTopic: e.target.value })}
                className="min-h-11 rounded-md border border-line-strong bg-dial-face px-3 font-mono text-sm text-text"
              />
            </label>
          ) : null}
        </div>
      </DividedGrid>
      {via.email?.includes('no SMTP') && notify.email ? (
        <p className="m-0 text-sm text-text-2">
          Email to {name} is held until a mail server is set.{' '}
          <Link to="/settings/notifications" className="underline underline-offset-2">
            Add SMTP in Notifications
          </Link>
        </p>
      ) : null}
    </div>
  )
}

function Danger({ u }: { u: HouseholdUser }) {
  const patch = usePatchUser(u.id)
  const nav = useNavigate()
  const qc = useQueryClient()
  const [asking, setAsking] = useState(false)
  const remove = useMutation({
    mutationFn: () => unwrap(api.DELETE('/users/{id}', { params: { path: { id: u.id } } })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['household'] })
      void nav({ to: '/settings/users' })
    },
  })
  return (
    <section aria-labelledby="dz-h" className="flex flex-col gap-4">
      <h2 id="dz-h" className="t-section m-0">
        Danger zone
      </h2>
      <DividedGrid as="ul" rounded="md" edge="error">
        <li className="flex flex-wrap items-center justify-between gap-3 bg-panel p-4">
          <span className="flex flex-col gap-1">
            <span className="font-semibold">
              {u.suspended ? `${u.displayName} is suspended` : `Suspend ${u.displayName}`}
            </span>
            <span role="status" className="text-[13px] text-text-2">
              {u.suspended
                ? `${u.displayName} cannot sign in or ask for anything. Their requests stay as they are.`
                : 'Blocks sign-in and new requests. Existing requests and everything on disk stay as they are.'}
            </span>
          </span>
          <Button
            variant="danger"
            aria-pressed={u.suspended}
            busy={patch.isPending}
            onClick={() => patch.mutate({ suspended: !u.suspended })}
          >
            {u.suspended ? `Reinstate ${u.displayName}` : 'Suspend'}
          </Button>
        </li>
        <li className="flex flex-wrap items-center justify-between gap-3 bg-panel p-4">
          <span className="flex flex-col gap-1">
            <span className="font-semibold">Remove {u.displayName}</span>
            <span className="text-[13px] text-text-2">
              {asking
                ? `This cannot be undone. The ${u.stats.available} available titles stay in the library; open requests are cancelled, except ones others said Me too to: those pass to the first of them. The Jellyfin and Plex accounts are not touched.`
                : `Deletes the StayArrwhile user and the links to Jellyfin and Plex. The titles ${u.displayName} asked for stay in the library.`}
            </span>
          </span>
          {asking ? (
            <span role="alert" className="flex gap-2">
              <Button variant="secondary" onClick={() => setAsking(false)}>
                Keep {u.displayName}
              </Button>
              <Button variant="danger" busy={remove.isPending} onClick={() => remove.mutate()}>
                Yes, remove {u.displayName}
              </Button>
            </span>
          ) : (
            <Button variant="danger" onClick={() => setAsking(true)}>
              Remove user
            </Button>
          )}
        </li>
      </DividedGrid>
      <InlineProblem error={patch.error ?? remove.error} />
    </section>
  )
}
