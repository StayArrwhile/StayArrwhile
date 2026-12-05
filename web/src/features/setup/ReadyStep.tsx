import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { clientsQuery } from '@/api/films'
import { mediaServersQuery } from '@/api/household'
import { latestMigrateQuery } from '@/api/migrate'
import type { Schemas } from '@/api/client'
import { pathsQuery } from '@/api/queries'
import { Button, buttonClass, cx, Dial, HairlineGrid, type Tone } from '@/components/primitives'
import type { LibraryChoice } from './LaterSteps'
import { DividedGrid } from '@/components/v2'

/** Step 6: instruments, a summary with Change buttons, and the way in. */
export function ReadyStep({
  status,
  libraryChoice,
  onChange,
  onFinish,
  finishing,
}: {
  status?: Schemas['SetupStatus']
  libraryChoice: LibraryChoice
  onChange: (step: number) => void
  onFinish: () => void
  finishing: boolean
}) {
  const { data: paths } = useQuery(pathsQuery)
  const { data: run } = useQuery(latestMigrateQuery)
  const ms = useQuery(mediaServersQuery).data
  const servers = ms?.servers ?? []
  const householdSignIn = ms?.settings.householdSignIn ?? false
  const clients = useQuery(clientsQuery).data ?? []
  const imported = run?.status === 'done'
  const counts = run?.plan?.counts
  const libCount = counts
    ? `${counts.films ?? 0} films, ${counts.series ?? 0} series and ${counts.artists ?? 0} artists`
    : ''
  const root = paths?.roots[0]
  const tb = (b: number) => (b / 1e12).toFixed(1)
  const pathsDone = status?.steps.includes(5) ?? false

  const gauges: Array<{
    label: string
    value: string
    sub: string
    pct: number
    tone: Tone
    warnSub?: boolean
  }> = [
    {
      label: 'Media servers',
      value: `${servers.length} of 3`,
      sub: servers.length ? `● ${servers.map((x) => x.name).join(' + ')}` : '▲ none connected',
      pct: servers.length ? 100 : 0,
      tone: 'ok',
      warnSub: !servers.length,
    },
    {
      label: 'Download clients',
      value: `${clients.length} of 2`,
      sub: clients.length ? `● ${clients.map((c) => c.name).join(' · ')}` : '▲ none connected',
      pct: Math.min(100, clients.length * 50),
      tone: 'progress',
      warnSub: !clients.length,
    },
    root?.totalBytes
      ? {
          label: 'Disk',
          value: `${tb(root.freeBytes)} TB`,
          sub: `free · ${tb(root.totalBytes - root.freeBytes)} of ${tb(root.totalBytes)} used`,
          pct: ((root.totalBytes - root.freeBytes) / root.totalBytes) * 100,
          tone: 'brass',
        }
      : { label: 'Disk', value: '—', sub: '▲ folders not checked', pct: 0, tone: 'brass', warnSub: true },
    imported
      ? {
          label: 'Library',
          value: `${counts?.films ?? 0} films`,
          sub: '● imported from *arr',
          pct: 100,
          tone: 'progress',
        }
      : {
          label: 'Library',
          value: '0 titles',
          sub: '◐ add or import',
          pct: 0,
          tone: 'progress',
          warnSub: true,
        },
  ]

  const rows: Array<{ k: string; v: string; step: number; done: boolean }> = [
    { k: 'Owner account', v: 'Local account · signed in', step: 0, done: true },
    {
      k: 'Media servers',
      v: servers.length
        ? `${servers.map((x) => `${x.name} · ${x.libraries.filter((l) => l.rootFolderId).length} libraries mapped`).join(' · ')} · household sign-in ${householdSignIn ? 'on' : 'off'}`
        : 'None connected · Play buttons stay hidden until one is',
      step: 1,
      done: servers.length > 0,
    },
    {
      k: 'Download clients',
      v: clients.length
        ? clients.map((c) => `${c.name} ${c.host}:${c.port}`).join(' · ')
        : 'None connected · nothing can be downloaded yet',
      step: 2,
      done: clients.length > 0,
    },
    {
      k: 'Library',
      v: imported
        ? `Imported from your *arr apps · ${libCount}`
        : libraryChoice === 'empty'
          ? 'Start with an empty library'
          : run?.plan
            ? `Not decided yet · a dry run found ${libCount}`
            : 'Not decided yet · import from *arr or start empty',
      step: 3,
      done: imported || libraryChoice === 'empty',
    },
    {
      k: 'Paths & naming',
      v:
        pathsDone && paths
          ? `${paths.roots.map((r) => r.path).join(' · ')} · ${paths.media.hardlinks ? 'hardlinks on' : 'copies'} · recycle bin ${paths.media.recycleDays} days`
          : 'Not saved yet',
      step: 4,
      done: pathsDone,
    },
  ]

  return (
    <div className="flex flex-col gap-7 p-4 wide:p-8">
      <section aria-label="Instruments">
        <HairlineGrid className="grid-cols-[repeat(auto-fit,minmax(250px,1fr))]">
          {gauges.map((g) => (
            <div key={g.label} className="flex items-center gap-[18px] bg-panel p-5">
              <Dial value={g.pct} size={96} tone={g.tone} decorative />
              <div className="flex min-w-0 flex-col gap-1">
                <span className="t-label">{g.label}</span>
                <span className="font-mono text-2xl font-semibold leading-[1.1] text-teal">{g.value}</span>
                <span className={cx('font-mono text-xs', g.warnSub ? 'text-brass' : 'text-text-2')}>
                  {g.sub}
                </span>
              </div>
            </div>
          ))}
        </HairlineGrid>
      </section>

      <section aria-labelledby="sum-h" className="flex flex-col gap-3.5">
        <h2 id="sum-h" className="t-section m-0">
          What you set up
        </h2>
        <DividedGrid as="ul" rounded="md">
          {rows.map((r) => (
            <li
              key={r.k}
              className="box-border flex min-h-[60px] flex-wrap items-center gap-x-4 gap-y-1.5 bg-panel py-2.5 pl-4 pr-3"
            >
              <span
                aria-hidden="true"
                className={cx(
                  'box-border flex h-7 w-7 flex-none items-center justify-center rounded-full border font-mono text-[13px] font-semibold',
                  r.done ? 'border-teal text-teal' : 'border-brass text-brass',
                )}
              >
                {r.done ? '✓' : '◐'}
              </span>
              <span className="flex min-w-0 flex-[1_1_320px] flex-col gap-0.5">
                <span className="text-[15px] font-bold">
                  {r.k}
                  <span className="sr-only">{r.done ? ', done' : ', not done yet'}</span>
                </span>
                <span className="break-words font-mono text-xs leading-normal text-text-2">{r.v}</span>
              </span>
              <Button
                variant="secondary"
                size="sm"
                className="bg-transparent"
                aria-label={`Change ${r.k.toLowerCase()}`}
                onClick={() => onChange(r.step)}
              >
                Change
              </Button>
            </li>
          ))}
        </DividedGrid>
      </section>

      {imported ? (
        <div className="flex flex-wrap items-center gap-x-5 gap-y-3 rounded-md border border-line-strong bg-panel-active p-5">
          <span className="flex flex-[1_1_320px] flex-col gap-1">
            <span className="font-sans text-xs font-semibold text-ok">✓ Library imported</span>
            <span className="text-[15px] leading-normal">
              {libCount} came over from your *arr apps. Open StayArrwhile to see them.
            </span>
          </span>
          <Button variant="primary" size="lg" onClick={onFinish} busy={finishing}>
            Finish &amp; open StayArrwhile
          </Button>
        </div>
      ) : (
        <div className="flex flex-wrap items-center gap-x-5 gap-y-3 rounded-md border border-line-strong bg-panel-active p-5">
          <span className="flex flex-[1_1_320px] flex-col gap-1">
            <span className="font-sans text-xs font-semibold text-brass">
              ◐ One thing left · your library
            </span>
            <span className="text-[15px] leading-normal">
              {run?.plan
                ? `Bring over ${libCount} from your *arr apps, or open an empty library and import later.`
                : 'Import from your *arr apps, or open an empty library and import later from Home.'}
            </span>
          </span>
          <span className="flex flex-wrap gap-2.5">
            <Link to="/import" className={buttonClass('primary', 'lg')}>
              Review the import
            </Link>
            <Button variant="secondary" size="lg" onClick={onFinish} busy={finishing}>
              Open an empty library
            </Button>
          </span>
        </div>
      )}
    </div>
  )
}
