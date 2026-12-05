import { Link } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { Button, buttonClass } from '@/components/primitives'
import { Lede, Pill } from '@/components/v2'
import { useShell } from '@/features/shell/ShellContext'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { paletteKey } from '@/lib/keys'

/**
 * The owner's Home with nothing in the library yet (D2Empty, version 2 in
 * v0.3.3): a heading, a sentence, and three ways to begin. No idle dials:
 * there is nothing to measure until a title arrives.
 */
export function EmptyHome() {
  usePageTitle('Home')
  const { summary, openPalette, admin } = useShell()
  const c = summary?.counts
  // Switched on (item 165: switched-off ones are counted apart).
  const indexers = c?.indexersTotal ?? 0
  const off = c?.indexersOff ?? 0
  return (
    <div className="gut flex flex-col gap-8 pb-16 pt-8">
      <div className="flex max-w-[720px] flex-col items-start gap-3">
        <Pill tone="idle">
          {summary?.setupCompleted === false ? 'Setup in progress' : 'Setup complete'} · nothing followed yet
        </Pill>
        <h1 className="t-page m-0">Clear skies</h1>
        <Lede>
          Your library is empty. Add a first title, give searches somewhere to look, or bring over your *arr
          setup whenever you like.
        </Lede>
      </div>
      <section aria-labelledby="first-h" className="flex flex-col gap-3.5">
        <h2 id="first-h" className="t-section m-0">
          First steps <span className="t-small font-sans">three ways to begin, in any order</span>
        </h2>
        <ol className="m-0 grid list-none grid-cols-1 gap-3 p-0 tablet:grid-cols-3">
          <Step
            n={1}
            title="Add a film or series"
            body={`Press ${paletteKey} and type a title. Pick a quality profile and a folder, and StayArrwhile starts looking.`}
            state={<Pill tone="idle">No titles yet</Pill>}
          >
            <Button variant="primary" onClick={openPalette} className="self-start rounded-control">
              Open search
            </Button>
          </Step>
          <Step
            n={2}
            title="Connect indexers"
            body="Indexers are where searches look. Until one is connected, nothing you add can be found."
            state={
              indexers ? (
                <Pill tone="ok">{indexers} connected</Pill>
              ) : off ? (
                <Pill tone="warn">All {off} switched off</Pill>
              ) : (
                <Pill tone="warn">None connected</Pill>
              )
            }
          >
            <Link to="/indexers" className={buttonClass('secondary', 'md', 'self-start rounded-control')}>
              Add an indexer
            </Link>
          </Step>
          <Step
            n={3}
            title="Import later"
            body="Bring over Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr when it suits you. The importer only reads from the old apps: nothing is moved, renamed or deleted, and a dry run comes first."
            state={<Pill tone="idle">Not looked at yet</Pill>}
          >
            {admin ? (
              <Link to="/import" className={buttonClass('secondary', 'md', 'self-start rounded-control')}>
                Review the import
              </Link>
            ) : null}
          </Step>
        </ol>
      </section>
    </div>
  )
}

function Step({
  n,
  title,
  body,
  state,
  children,
}: {
  n: number
  title: string
  body: string
  state: ReactNode
  children?: ReactNode
}) {
  return (
    <li className="flex min-w-0 flex-col gap-2.5 rounded-card border border-line bg-panel p-5">
      <span className="flex items-center justify-between gap-2">
        <span className="t-label">Step {n}</span>
        {state}
      </span>
      <h3 className="m-0 text-[17px] font-semibold">{title}</h3>
      <p className="t-body m-0 text-text-2">{body}</p>
      <div className="flex-1" />
      {children}
    </li>
  )
}
