import { useState, type FormEvent } from 'react'
import type { Schemas } from '@/api/client'
import {
  useDecide,
  useStartImport,
  type MigrateDecisions,
  type MigratePlan,
  type MigrateRun,
} from '@/api/migrate'
import {
  Button,
  cx,
  DataTable,
  Dial,
  HeroBackdrop,
  LockIcon,
  SegmentedProgress,
  StatusPill,
} from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { hostPort, shortVersion } from './format'
import { AppStatusPill, LabelPill } from './pills'
import { DividedGrid } from '@/components/v2'

type Conflict = Schemas['MigrateConflict']

/** The dry run: what was found, the questions, and the way in. */
export function Review({
  run,
  onChangeSources,
  onRescan,
  rescanning,
}: {
  run: MigrateRun & { plan: MigratePlan }
  onChangeSources: () => void
  onRescan: () => void
  rescanning: boolean
}) {
  const plan = run.plan
  const decide = useDecide(run.id)
  const start = useStartImport(run.id)
  // Picks show at once; the server's plan (summary, results) follows.
  const [picks, setPicks] = useState<Record<string, string>>(plan.decisions.conflicts)
  const [roots, setRoots] = useState<Record<string, string>>(plan.decisions.roots)

  const send = (d: MigrateDecisions) => decide.mutate(d)
  const pick = (id: string, v: string) => {
    const next = { ...picks, [id]: v }
    setPicks(next)
    send({ conflicts: next, roots })
  }
  const acceptAll = () => {
    const next: Record<string, string> = {}
    for (const c of plan.conflicts) next[c.id] = picks[c.id] ?? c.suggested
    setPicks(next)
    send({ conflicts: next, roots })
  }
  const reset = () => {
    setPicks({})
    send({ conflicts: {}, roots })
  }

  const total = plan.conflicts.length
  const decided = plan.conflicts.filter((c) => picks[c.id] !== undefined).length
  const allDecided = total === decided
  const found = plan.apps.filter((a) => a.status === 'connected').length
  const blocked = plan.blockers.length > 0

  return (
    <>
      <HeroBackdrop
        art="sun"
        sun={{ right: '6%', top: -250, size: 460 }}
        minHeight={0}
        labelledBy="imp-h"
        className="border-b border-line"
      >
        <div className="relative flex flex-col gap-7 px-4 pb-10 pt-14 wide:px-8">
          <div className="flex flex-wrap items-end justify-between gap-8">
            <div className="flex min-w-0 max-w-[760px] flex-[1_1_520px] flex-col gap-4">
              <span className="text-sm font-semibold text-teal">
                ✓ Scan complete{plan.host ? ` · ${plan.host}` : ''} · {found} {found === 1 ? 'app' : 'apps'}{' '}
                found
              </span>
              <h1
                id="imp-h"
                tabIndex={-1}
                className="type-display m-0 text-[clamp(48px,6vw,88px)] leading-[0.92] outline-none"
              >
                Bring it over
              </h1>
              <p className="m-0 text-lg leading-normal">
                This is a dry run. Check what was found
                {total > 0 ? `, settle ${total === 1 ? 'one conflict' : `${words(total)} conflicts`}` : ''},
                then start. Nothing is written until you press “Start import”.
              </p>
              <div role="note" className="flex gap-3.5 rounded-md border border-teal bg-glass p-4">
                <LockIcon className="mt-0.5 flex-none text-teal" />
                <span className="flex flex-col gap-1">
                  <span className="text-sm font-semibold text-teal">Read-only import</span>
                  <span className="text-[15px] leading-normal">
                    The importer only reads from your old apps. They keep running untouched, and nothing is
                    deleted. Your files stay exactly where they are.
                  </span>
                </span>
              </div>
            </div>
            <ConflictDial total={total} decided={decided} />
          </div>
          <ul
            aria-label="Discovered apps"
            className="m-0 grid list-none gap-4 p-0 [grid-template-columns:repeat(auto-fit,minmax(min(360px,100%),1fr))]"
          >
            {plan.apps.map((a) => (
              <AppCard key={a.kind} app={a} onFix={onChangeSources} />
            ))}
          </ul>
        </div>
      </HeroBackdrop>

      <div className="flex flex-col gap-10 px-4 pb-[72px] pt-8 wide:px-8">
        <section aria-labelledby="over-h" className="flex flex-col gap-3.5">
          <h2 id="over-h" className="t-section m-0">
            What comes over{' '}
            <span className="t-small font-sans font-normal">
              read from {found} {found === 1 ? 'app' : 'apps'} · files stay in place
            </span>
          </h2>
          <DividedGrid as="dl" rounded="md" cols={{ base: 4 }} minCell="170px">
            {plan.readout.map((r) => (
              <div key={r.key} className="flex flex-col-reverse gap-1.5 bg-panel px-[18px] py-5">
                <dt className="flex flex-col gap-0.5">
                  <span className="t-section text-[15px]">{r.label}</span>
                  <span className="font-mono text-[11px] tracking-[0.06em] text-text-2">{r.from}</span>
                </dt>
                <dd className="m-0 font-mono text-5xl font-semibold leading-none text-teal">{r.value}</dd>
              </div>
            ))}
          </DividedGrid>
        </section>

        <div className="flex flex-wrap items-start gap-8">
          <div className="flex min-w-0 flex-[3_1_640px] flex-col gap-10">
            {total > 0 ? (
              <section aria-labelledby="con-h" className="flex flex-col gap-3.5">
                <h2 id="con-h" className="t-section m-0">
                  Conflicts{' '}
                  <span className="t-small font-sans font-normal">
                    {total} found · {decided} decided · {total - decided} on suggested answers
                  </span>
                </h2>
                <DividedGrid as="ol" rounded="md">
                  {plan.conflicts.map((c, i) => (
                    <ConflictItem
                      key={c.id}
                      n={i + 1}
                      c={c}
                      picked={picks[c.id]}
                      onPick={(v) => pick(c.id, v)}
                    />
                  ))}
                </DividedGrid>
              </section>
            ) : null}

            <section aria-labelledby="qp-h" className="flex flex-col gap-3.5">
              <h2 id="qp-h" className="t-section m-0">
                Profile mapping <span className="t-small font-sans font-normal">{plan.profileMeta}</span>
              </h2>
              <DataTable
                caption="Profile mapping"
                rows={plan.profiles}
                rowKey={(r) => `${r.app}-${r.kind}-${r.source}`}
                minWidth={860}
                empty="No profiles were found."
                columns={[
                  {
                    key: 'from',
                    header: 'From',
                    render: (r) => (
                      <span className={cx('whitespace-nowrap', r.highlight && 'font-semibold')}>
                        <span className="font-semibold">{r.app}</span>{' '}
                        <span className="font-mono text-xs text-text-2">{r.kind}</span>
                      </span>
                    ),
                  },
                  {
                    key: 'src',
                    header: 'Their profile',
                    render: (r) => (
                      <span className="whitespace-nowrap font-mono text-[13px]">{r.source}</span>
                    ),
                  },
                  {
                    key: 'dst',
                    header: 'Becomes in StayArrwhile',
                    render: (r) => <Arrow>{r.becomes}</Arrow>,
                  },
                  {
                    key: 'used',
                    header: 'Used by',
                    numeric: true,
                    render: (r) => <span className="whitespace-nowrap text-text-2">{r.used}</span>,
                  },
                  {
                    key: 'st',
                    header: 'Status',
                    render: (r) => <LabelPill label={r.status} tone={r.tone} />,
                  },
                ]}
              />
            </section>

            <RootFolders
              key={JSON.stringify(roots)}
              plan={plan}
              roots={roots}
              onApply={(next) => {
                setRoots(next)
                send({ conflicts: picks, roots: next })
              }}
              busy={decide.isPending}
            />

            {plan.providers.length > 0 ? (
              <section aria-labelledby="ix-h" className="flex flex-col gap-3.5">
                <h2 id="ix-h" className="t-section m-0">
                  Indexers &amp; clients{' '}
                  <span className="t-small font-sans font-normal">
                    StayArrwhile uses its own download categories
                  </span>
                </h2>
                <DataTable
                  caption="Indexers, download clients and path mappings"
                  rows={plan.providers}
                  rowKey={(r) => `${r.app}-${r.kind}-${r.name}-${r.detail}`}
                  minWidth={860}
                  columns={[
                    {
                      key: 'from',
                      header: 'From',
                      render: (r) => <span className="whitespace-nowrap font-semibold">{r.app}</span>,
                    },
                    {
                      key: 'kind',
                      header: 'Kind',
                      render: (r) => (
                        <span className="font-mono text-xs text-text-2">{kindWord[r.kind]}</span>
                      ),
                    },
                    {
                      key: 'name',
                      header: 'Name',
                      render: (r) => <span className="whitespace-nowrap font-semibold">{r.name}</span>,
                    },
                    {
                      key: 'detail',
                      header: 'How it comes over',
                      render: (r) => <span className="font-mono text-xs text-text-2">{r.detail}</span>,
                    },
                    {
                      key: 'st',
                      header: 'Status',
                      render: (r) => <LabelPill label={r.label} tone={r.tone} />,
                    },
                  ]}
                />
              </section>
            ) : null}

            {plan.notes.length > 0 ? (
              <section aria-labelledby="notes-h" className="flex flex-col gap-3">
                <h2 id="notes-h" className="t-section m-0">
                  Notes
                </h2>
                <ul className="m-0 flex list-none flex-col gap-2 p-0 text-sm leading-normal text-text-2">
                  {plan.notes.map((n) => (
                    <li key={n}>
                      <span aria-hidden="true" className="text-warn">
                        ▲{' '}
                      </span>
                      {n}
                    </li>
                  ))}
                </ul>
              </section>
            ) : null}
          </div>

          <aside
            aria-labelledby="dry-h"
            className="flex min-w-0 flex-[1_1_360px] flex-col gap-4 rounded-md border border-line-strong bg-panel p-5"
          >
            <div className="flex flex-col gap-1.5">
              <span className="t-label">Dry run · nothing written yet</span>
              <h2 id="dry-h" className="type-display m-0 text-[32px] leading-none">
                Summary
              </h2>
            </div>
            <div role="status" aria-busy={decide.isPending || undefined}>
              <ul
                aria-label="Dry-run summary"
                className="m-0 flex list-none flex-col p-0 font-mono text-[13px]"
              >
                {plan.summary.map((s) => (
                  <li
                    key={s.key}
                    className="flex items-baseline justify-between gap-4 border-t border-line py-2.5"
                  >
                    <span className="flex flex-col gap-px">
                      <span className="font-semibold text-text">{s.label}</span>
                      <span className="text-xs text-text-2">
                        {s.note}
                        {s.phase ? ' · brought in right after the import' : ''}
                      </span>
                    </span>
                    <span
                      className={cx(
                        'whitespace-nowrap text-[15px] font-semibold',
                        s.tone === 'brass' ? 'text-brass' : s.tone === 'warn' ? 'text-warn' : 'text-teal',
                      )}
                    >
                      {s.value}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
            <DividedGrid rounded="md" className="font-mono text-xs">
              {[
                ['writes to old apps', '0'],
                ['files moved or renamed', '0'],
                ['files deleted', '0'],
              ].map(([k, v]) => (
                <span key={k} className="flex justify-between gap-2 bg-dial-face px-3 py-2.5">
                  <span className="text-text-2">{k}</span>
                  <span className="font-semibold text-ok">{v}</span>
                </span>
              ))}
            </DividedGrid>
            {total > 0 ? (
              <div className="flex flex-col gap-1.5">
                <SegmentedProgress
                  value={total ? decided / total : 1}
                  segments={Math.max(total, 1)}
                  tone={allDecided ? 'ok' : 'brass'}
                  height={6}
                  gap={3}
                  decorative
                />
                <span className="font-mono text-xs leading-relaxed text-text-2">
                  {allDecided
                    ? `✓ ${decided} of ${total} conflicts decided.`
                    : `◐ ${decided} of ${total} conflicts decided. Starting now uses the suggested answer for the other ${total - decided}.`}
                </span>
              </div>
            ) : null}
            {blocked ? (
              <div
                role="alert"
                className="flex flex-col gap-1.5 rounded-md border border-warn-edge bg-warn-wash p-3.5 text-sm leading-normal"
              >
                {plan.blockers.map((b) => (
                  <span key={b.title}>
                    <strong className="text-warn">▲ {b.title}.</strong> {b.detail} {b.fix}
                  </span>
                ))}
              </div>
            ) : null}
            <Button
              variant="primary"
              size="lg"
              className="min-h-[52px] text-base"
              aria-disabled={blocked || undefined}
              busy={start.isPending}
              onClick={() => !blocked && start.mutate({ conflicts: picks, roots })}
            >
              <DownIcon />
              Start import
            </Button>
            {start.error ? <InlineProblem error={start.error} /> : null}
            {decide.error ? <InlineProblem error={decide.error} /> : null}
            {total > 0 ? (
              <div className="flex flex-wrap gap-2">
                <Button className="flex-[1_1_150px] bg-transparent" onClick={acceptAll}>
                  Accept suggestions
                </Button>
                <Button className="flex-[1_1_110px] bg-transparent" onClick={reset}>
                  Reset
                </Button>
              </div>
            ) : null}
            <div className="flex flex-wrap gap-2">
              <Button size="sm" variant="quiet" className="flex-1" onClick={onRescan} busy={rescanning}>
                Scan again
              </Button>
              <Button size="sm" variant="quiet" className="flex-1" onClick={onChangeSources}>
                Change apps or keys
              </Button>
            </div>
            <p className="m-0 text-[13px] leading-normal text-text-2">
              Takes a few minutes. You can keep using your old apps while it runs, and switch them off
              whenever you are ready. If StayArrwhile restarts mid-import, it carries on where it stopped.
            </p>
          </aside>
        </div>
      </div>
    </>
  )
}

const kindWord: Record<Schemas['MigrateProviderRow']['kind'], string> = {
  indexer: 'indexer',
  client: 'download client',
  mapping: 'path mapping',
  proxy: 'proxy',
}

function words(n: number) {
  return (
    ['zero', 'one', 'two', 'three', 'four', 'five', 'six', 'seven', 'eight', 'nine', 'ten'][n] ?? String(n)
  )
}

function Arrow({ children }: { children: string }) {
  return (
    <span className="whitespace-nowrap font-mono text-[13px] font-semibold">
      <span aria-hidden="true" className="mr-2 font-normal text-muted">
        →
      </span>
      {children}
    </span>
  )
}

function DownIcon() {
  return (
    <svg
      aria-hidden="true"
      width="16"
      height="16"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2.5"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d="M12 4v12M6 11l6 6 6-6M5 20h14" />
    </svg>
  )
}

function ConflictDial({ total, decided }: { total: number; decided: number }) {
  const all = decided === total
  const pct = total ? (decided / total) * 100 : 100
  return (
    <div className="flex min-w-[280px] flex-[0_1_320px] flex-col items-center gap-3 rounded-md border border-line-on-hero bg-glass p-5">
      <span className="flex justify-between gap-2 self-stretch font-sans text-xs font-semibold text-muted">
        <span>Conflicts settled</span>
        <span className={all ? 'text-ok' : 'text-brass'}>{all ? '✓ Clear' : '◐ Suggested'}</span>
      </span>
      <Dial value={pct} size={180} ticks={21} tone={all ? 'ok' : 'brass'} decorative>
        <span className="absolute inset-x-0 bottom-[18px] text-center font-mono text-[26px] font-semibold text-teal">
          {decided}
          <span className="text-xs text-muted"> / {total}</span>
        </span>
      </Dial>
      <p role="status" className="m-0 self-stretch font-mono text-xs leading-relaxed text-text-2">
        {total === 0
          ? 'Nothing to settle. Clear to import.'
          : all
            ? `All ${words(total)} decided by you. Clear to import.`
            : `${decided} of ${total} decided by you. The rest use the suggested answer.`}
      </p>
    </div>
  )
}

function AppCard({ app, onFix }: { app: Schemas['MigratePlanApp']; onFix: () => void }) {
  const ok = app.status === 'connected'
  return (
    <li className="flex gap-4 rounded-md border border-line-on-hero bg-glass p-[18px]">
      <Dial value={ok ? 100 : 0} size={72} ticks={11} tone="progress" idle={!ok} decorative />
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <span className="flex flex-wrap items-center justify-between gap-x-2.5 gap-y-1.5">
          <span className="type-display text-xl leading-none">{app.name}</span>
          <AppStatusPill status={app.status} />
        </span>
        <span className="font-mono text-xs text-text-2">
          {[
            app.version ? shortVersion(app.version) : '',
            app.flavour && app.flavour !== app.name ? app.flavour : '',
            app.url ? hostPort(app.url) : '',
          ]
            .filter(Boolean)
            .join(' · ') || 'not configured'}
        </span>
        {ok ? (
          <>
            <span className="font-mono text-xl font-semibold leading-tight text-teal">{app.big}</span>
            <span className="text-[13px] leading-snug">{app.holds}</span>
          </>
        ) : (
          <span className="text-[13px] leading-snug text-text-2">
            {app.status === 'not-found'
              ? `Nothing answered${app.url ? ` at ${hostPort(app.url)}` : ''}. If you don’t use ${app.name}, there’s nothing to bring over.`
              : app.status === 'skipped'
                ? 'Left out of this import.'
                : app.problem}
            {app.status === 'needs-key' || app.status === 'wrong-app' || app.status === 'error' ? (
              <>
                {' '}
                <button
                  type="button"
                  onClick={onFix}
                  className="min-h-11 phone:min-h-10 cursor-pointer border-0 bg-transparent p-0 font-semibold text-brass-light underline"
                >
                  Fix {app.name}’s address or key
                </button>
              </>
            ) : null}
          </span>
        )}
        {app.warning ? <span className="text-xs text-warn">▲ {app.warning}</span> : null}
        <span className="font-mono text-[11px] tracking-[0.06em] text-text-2">replaces → {app.becomes}</span>
      </div>
    </li>
  )
}

function ConflictItem({
  n,
  c,
  picked,
  onPick,
}: {
  n: number
  c: Conflict
  picked?: string
  onPick: (v: string) => void
}) {
  const value = picked ?? c.suggested
  const done = picked !== undefined
  const result = c.options.find((o) => o.value === value)?.result ?? ''
  return (
    <li className={cx('flex flex-col gap-3.5 p-5', done ? 'bg-panel' : 'bg-panel-active')}>
      <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
        <div className="flex min-w-0 flex-[1_1_380px] gap-3.5">
          <span
            aria-hidden="true"
            className="flex-none pt-[3px] font-mono text-[13px] font-semibold text-muted"
          >
            {String(n).padStart(2, '0')}
          </span>
          <div className="flex min-w-0 flex-col gap-1">
            <span className="font-mono text-[11px] uppercase tracking-[0.12em] text-muted">{c.source}</span>
            <h3 className="m-0 text-[17px] font-bold leading-snug">{c.title}</h3>
            <p className="m-0 text-sm leading-normal text-text-2">{c.body}</p>
          </div>
        </div>
        <StatusPill tone={done ? 'ok' : 'brass'} symbol={done ? '✓' : '◐'} live>
          {done ? 'Decided' : 'Suggested'}
        </StatusPill>
      </div>
      <div role="group" aria-label={`Decision: ${c.title}`} className="flex flex-wrap gap-2 pl-9">
        {c.options.map((o) => {
          const on = o.value === value
          return (
            <button
              key={o.value}
              type="button"
              aria-pressed={on}
              onClick={() => onPick(o.value)}
              className={cx(
                'flex min-h-11 cursor-pointer items-center gap-2.5 rounded-md border px-3.5 font-sans text-sm',
                on
                  ? 'border-brass bg-brass font-bold text-brass-ink'
                  : 'border-line-strong bg-transparent font-semibold text-text hover:bg-panel-active',
              )}
            >
              <span
                aria-hidden="true"
                className={cx(
                  'h-2 w-2 flex-none rounded-full border',
                  on ? 'border-brass-ink bg-brass-ink' : 'border-muted',
                )}
              />
              {o.label}
              {o.value === c.suggested ? ' · suggested' : ''}
            </button>
          )
        })}
      </div>
      <p className="m-0 pl-9 font-mono text-xs leading-relaxed text-teal">→ {result}</p>
    </li>
  )
}

function RootFolders({
  plan,
  roots,
  onApply,
  busy,
}: {
  plan: MigratePlan
  roots: Record<string, string>
  onApply: (r: Record<string, string>) => void
  busy: boolean
}) {
  // Remounted (keyed) when the saved mapping changes.
  const [draft, setDraft] = useState<Record<string, string>>(() =>
    Object.fromEntries(plan.roots.map((r) => [r.source, roots[r.source] ?? r.source])),
  )
  const same = plan.roots.filter((r) => r.status === 'same-path').length
  const changed = plan.roots.some((r) => (draft[r.source] ?? r.source) !== (roots[r.source] ?? r.source))
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const next: Record<string, string> = {}
    for (const r of plan.roots) {
      const v = (draft[r.source] ?? '').trim()
      if (v && v !== r.source) next[r.source] = v
    }
    onApply(next)
  }
  if (plan.roots.length === 0) return null
  return (
    <section aria-labelledby="rf-h" className="flex flex-col gap-3.5">
      <h2 id="rf-h" className="t-section m-0">
        Root folders{' '}
        <span className="t-small font-sans font-normal">
          {same} of {plan.roots.length} same path · 0 files moved
        </span>
      </h2>
      <form onSubmit={submit} className="flex flex-col gap-3">
        <DataTable
          caption="Root folders"
          rows={plan.roots}
          rowKey={(r) => r.source}
          minWidth={900}
          columns={[
            {
              key: 'app',
              header: 'From',
              render: (r) => <span className="whitespace-nowrap font-semibold">{r.app}</span>,
            },
            {
              key: 'src',
              header: 'Their root folder',
              render: (r) => <span className="whitespace-nowrap font-mono text-[13px]">{r.source}</span>,
            },
            {
              key: 'dst',
              header: 'Where StayArrwhile sees it',
              render: (r) => (
                <input
                  aria-label={`Where StayArrwhile sees ${r.source}`}
                  value={draft[r.source] ?? r.source}
                  onChange={(e) => setDraft((d) => ({ ...d, [r.source]: e.target.value }))}
                  spellCheck={false}
                  className="h-11 phone:h-10 w-full min-w-[220px] rounded-md border border-line-strong bg-dial-face px-3 font-mono text-[13px] text-text"
                />
              ),
            },
            {
              key: 'holds',
              header: 'Holds',
              numeric: true,
              render: (r) => <span className="whitespace-nowrap text-text-2">{r.holds}</span>,
            },
            {
              key: 'st',
              header: 'Status',
              render: (r) => (
                <span className="flex flex-col gap-1">
                  <LabelPill label={r.label} tone={r.tone} />
                  {r.problem ? <span className="text-xs text-text-2">{r.problem}</span> : null}
                </span>
              ),
            },
          ]}
        />
        <div className="flex flex-wrap items-center gap-3">
          <Button type="submit" size="sm" aria-disabled={!changed || undefined} busy={busy}>
            Check these folders
          </Button>
          <p className="m-0 font-mono text-xs leading-relaxed text-text-2">
            When the paths are identical, StayArrwhile adopts the files where they sit. If it sees a folder
            under another path (another mount in Docker), type that path. Nothing is renamed during the
            import.
          </p>
        </div>
      </form>
      <span className="sr-only" aria-live="polite">
        {busy ? 'Checking folders' : ''}
      </span>
      {plan.roots.some((r) => !r.reachable) ? (
        <p className="m-0 text-sm leading-normal text-text-2">
          <span aria-hidden="true" className="text-warn">
            ▲{' '}
          </span>
          A folder StayArrwhile can’t see is checked again when you press “Check these folders”. Films need
          their folder; series and music are kept and checked again when their modules arrive.
        </p>
      ) : null}
    </section>
  )
}
