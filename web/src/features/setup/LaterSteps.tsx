import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { latestMigrateQuery } from '@/api/migrate'
import { buttonClass, cx, LockIcon } from '@/components/primitives'
import { DividedGrid } from '@/components/v2'

export type LibraryChoice = 'empty' | 'later' | 'import'

// Steps 2 and 3 live in ServerSteps.tsx.
export { ClientsStep, MediaServerStep } from './ServerSteps'

/** Step 4: bring your library. The import card shows the last scan. */
export function LibraryStep({
  choice,
  onChoose,
}: {
  choice: LibraryChoice
  onChoose: (c: LibraryChoice) => void
}) {
  const { data: run } = useQuery(latestMigrateQuery)
  const plan = run?.plan
  const found = plan?.apps.filter((a) => a.status === 'connected') ?? []
  const imported = run?.status === 'done'
  const eyebrow = imported
    ? '✓ Imported from your *arr apps'
    : plan
      ? `● Scan found ${found.length} ${found.length === 1 ? 'app' : 'apps'}${plan.host ? ` on ${plan.host}` : ''}`
      : run?.status === 'scanning'
        ? '◐ Scanning your apps'
        : '○ Not scanned yet'
  return (
    <div className="flex flex-col gap-5 p-4 wide:p-8">
      <div className="flex flex-wrap gap-4">
        <Link
          to="/import"
          onClick={() => onChoose('import')}
          className={cx(
            'flex min-w-0 flex-[3_1_440px] flex-col gap-3.5 rounded-md border p-6 text-text no-underline hover:bg-panel-active hover:text-text',
            choice === 'import' || !choice || choice === 'later'
              ? 'border-brass bg-panel-active'
              : 'border-line-strong bg-panel',
          )}
        >
          <span className="flex flex-wrap items-center justify-between gap-2">
            <span className="font-sans text-xs font-semibold text-teal">{eyebrow}</span>
            <span className="rounded-sm bg-brass px-2 py-1 font-mono text-[11px] font-semibold tracking-[0.08em] text-brass-ink">
              <span aria-hidden="true">◆ </span>RECOMMENDED
            </span>
          </span>
          <span className="type-display text-[32px] leading-none">Import from my *arr apps</span>
          <span className="text-[15px] leading-normal">
            Bring over your library, profiles, indexers, users and requests in one pass. You review everything
            before anything is written.
          </span>
          {found.length > 0 ? (
            <DividedGrid as="span" rounded="md" cols={{ base: 4 }} minCell="150px">
              {found.map((a) => (
                <span key={a.kind} className="flex flex-col gap-0.5 bg-panel px-3 py-2.5">
                  <span className="text-sm font-bold">{a.name}</span>
                  <span className="font-mono text-xs text-text-2">{a.big}</span>
                </span>
              ))}
            </DividedGrid>
          ) : null}
          <span className="flex gap-2.5 text-sm leading-normal text-text-2">
            <LockIcon className="mt-0.5 flex-none text-teal" />
            <span>Read-only. Your old apps keep running untouched, and nothing is deleted.</span>
          </span>
          <span className={buttonClass('primary', 'lg', 'self-start')}>
            {imported ? 'See the import report' : plan ? 'Review the import' : 'Find my apps'}
          </span>
        </Link>
        <button
          type="button"
          onClick={() => onChoose('empty')}
          aria-pressed={choice === 'empty'}
          className={cx(
            'flex min-w-0 flex-[2_1_320px] flex-col gap-3.5 rounded-md border p-6 text-left font-sans text-text',
            choice === 'empty'
              ? 'border-brass bg-panel-active'
              : 'border-line-strong bg-panel hover:bg-panel-active',
          )}
        >
          <span className="t-label">○ Empty library</span>
          <span className="type-display text-[32px] leading-none">Start fresh</span>
          <span className="text-[15px] leading-normal">
            Open StayArrwhile with nothing in it and add titles one at a time. You will need to add indexers
            yourself.
          </span>
          <span className="text-sm leading-normal text-text-2">
            You can still import later; the scan results are kept.
          </span>
          <span className="mt-auto inline-flex min-h-12 items-center self-start rounded-md border border-line-strong px-[22px] text-[15px] font-semibold">
            {choice === 'empty' ? '✓ Empty library chosen' : 'Start with an empty library'}
          </span>
        </button>
      </div>
      <p className="m-0 font-mono text-xs leading-relaxed text-text-2">
        Not sure yet? “Decide later” below carries on with setup. Both choices stay available on the last
        step.
      </p>
    </div>
  )
}
