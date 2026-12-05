import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useEffect, useRef, useState } from 'react'
import type { Schemas } from '@/api/client'
import { clientsQuery } from '@/api/films'
import { mediaServersQuery } from '@/api/household'
import { latestMigrateQuery } from '@/api/migrate'
import { setupStatusQuery, useCompleteSetup } from '@/api/queries'
import {
  Button,
  ChevronLeft,
  ChevronRight,
  cx,
  Dial,
  HeroBackdrop,
  Logo,
  SegmentedProgress,
  WizardRail,
  Wordmark,
  type StepState,
} from '@/components/primitives'
import { MotionPreference } from '@/lib/motion'
import { formatStamp } from '@/lib/format'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { LibraryStep, MediaServerStep, ClientsStep, type LibraryChoice } from './LaterSteps'
import { OwnerStep, ownerFormId } from './OwnerStep'
import { PathsStep, pathsFormId } from './PathsStep'
import { ReadyStep } from './ReadyStep'
import { DividedGrid } from '@/components/v2'

const STEPS = [
  'Welcome & owner account',
  'Media server',
  'Download clients',
  'Bring your library',
  'Paths & naming',
  'Ready',
]
/** Steps built in later phases (none left after phase 6). */
const LATER: Record<number, number> = {}

const HERO: Array<[string, string, string] | null> = [
  null,
  [
    'Step 2 of 6 · Media server',
    'Where it plays',
    'StayArrwhile manages the library; your media servers play it. Jellyfin, Plex and Emby are equal choices, and you can connect more than one.',
  ],
  [
    'Step 3 of 6 · Download clients',
    'How it arrives',
    'Connect qBittorrent for torrents and SABnzbd for usenet. StayArrwhile adds its own categories so it never touches your other downloads.',
  ],
  [
    'Step 4 of 6 · Bring your library',
    'What comes with you',
    'Bring Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr over, or start with a clear sky.',
  ],
  [
    'Step 5 of 6 · Paths & naming',
    'Where it lives',
    'One set of folders and one naming scheme for everything. You can change them later in Settings.',
  ],
  ['Step 6 of 6 · Ready', 'Fair weather ahead', 'Check the readings, then open StayArrwhile.'],
]

const SUN_TOP = [-60, -250, -220, -190, -160, -110]

/** First-run setup: full screen, six steps, Back/Next, a dial that fills as steps complete. */
export function SetupPage() {
  const navigate = useNavigate()
  const { data: st } = useQuery(setupStatusQuery)
  const complete = useCompleteSetup()
  const { data: importRun } = useQuery(latestMigrateQuery)
  const imported = importRun?.status === 'done'
  const [step, setStep] = useState(() => initialStep(st))
  const [now, setNow] = useState(() => Date.now())
  const [libraryChoice, setLibraryChoice] = useState<LibraryChoice>(() =>
    st?.libraryChoice === 'empty' || st?.libraryChoice === 'import' ? st.libraryChoice : 'later',
  )
  const heading = useRef<HTMLHeadingElement>(null)
  const first = useRef(true)

  useEffect(() => {
    document.title = 'First-run setup · StayArrwhile'
    const id = window.setInterval(() => setNow(Date.now()), 15_000)
    return () => window.clearInterval(id)
  }, [])

  // Move focus to the new step's heading so screen readers announce it.
  useEffect(() => {
    if (first.current) {
      first.current = false
      return
    }
    heading.current?.focus()
  }, [step])

  const done = new Set(st?.steps ?? [])
  const ownerDone = !st?.needsOwner
  const doneN = [1, 2, 3, 4, 5].filter((n) => done.has(n)).length
  const states: StepState[] = STEPS.map((_, i) =>
    i === step ? 'current' : done.has(i + 1) ? 'done' : LATER[i] ? 'later' : 'todo',
  )
  const go = (i: number) => {
    if (!ownerDone && i > 0) return
    setStep(Math.max(0, Math.min(5, i)))
  }

  const finish = () =>
    complete.mutate(imported ? 'import' : libraryChoice, {
      onSuccess: () => void navigate({ to: '/', replace: true }),
    })

  const nextLabel = [
    'Create account & continue',
    'Continue',
    'Continue',
    'Decide later',
    'Save & continue',
    '',
  ][step]
  const hero = HERO[step]
  const sunTop = SUN_TOP[step] ?? -60

  return (
    <MotionPreference animate>
      <div className="flex min-h-screen flex-col bg-bg text-text">
        <header className="flex flex-wrap items-center gap-x-5 gap-y-3 border-b border-line bg-sidebar px-4 py-3.5 wide:px-8">
          {/* F28: the side-by-side lockup, as in the app's header; the stacked
              one, with the tagline, heads the welcome step. */}
          <span className="flex min-h-11 phone:min-h-10 items-center gap-2.5">
            <Logo height={20} />
            <Wordmark size={20} />
          </span>
          <span className="t-label">First-run setup</span>
          <div className="flex-1" />
          <span role="status" className="font-mono text-xs text-text-2">
            {formatStamp(now, Intl.DateTimeFormat().resolvedOptions().timeZone)} ·{' '}
            <span className="text-teal">STEP {step + 1} OF 6</span>
          </span>
        </header>

        <div className="flex flex-1 flex-wrap">
          <aside className="box-border flex max-w-full flex-[1_0_312px] flex-col gap-6 border-r border-line bg-sidebar px-4 pb-7 pt-6">
            <WizardRail
              steps={STEPS.map((label, i) => ({ label, state: states[i] ?? 'todo' }))}
              onSelect={go}
            />
            <SetupDial doneN={doneN} />
            <InstrumentsOnline step={step} done={done} ownerDone={ownerDone} />
          </aside>

          <main className="flex min-w-0 flex-[999_1_640px] flex-col">
            {step === 0 ? (
              // Item 98: setup's welcome is the calm centre, as sign-in.
              <section
                aria-labelledby="step-h"
                data-setup-welcome=""
                className="flex flex-col items-center border-b border-line bg-bg px-4 pb-12 pt-10"
              >
                <OwnerStep headingRef={heading} ownerDone={ownerDone} onDone={() => setStep(1)} />
              </section>
            ) : (
              <HeroBackdrop
                art="sun"
                sun={{ right: '-2%', top: sunTop, size: 380 }}
                minHeight={250}
                labelledBy="step-h"
                className="border-b border-line"
              >
                <div className="flex max-w-[760px] flex-col gap-3 px-4 pb-9 pt-11 wide:px-8">
                  <span className="text-sm font-semibold text-teal">{hero?.[0]}</span>
                  <h1
                    id="step-h"
                    ref={heading}
                    tabIndex={-1}
                    data-programmatic-focus=""
                    className="type-display m-0 text-[clamp(40px,4.6vw,64px)] leading-[0.94]"
                  >
                    {hero?.[1]}
                  </h1>
                  <p className="m-0 text-[17px] leading-normal">{hero?.[2]}</p>
                </div>
              </HeroBackdrop>
            )}

            {step === 1 && <MediaServerStep />}
            {step === 2 && <ClientsStep />}
            {step === 3 && (
              <LibraryStep
                choice={libraryChoice}
                onChoose={(c) => {
                  setLibraryChoice(c)
                  go(4)
                }}
              />
            )}
            {step === 4 && <PathsStep onSaved={() => go(5)} />}
            {step === 5 && (
              <ReadyStep
                status={st}
                libraryChoice={libraryChoice}
                onChange={go}
                onFinish={finish}
                finishing={complete.isPending}
              />
            )}
            {complete.error ? (
              <div className="px-4 pb-4 wide:px-8">
                <InlineProblem error={complete.error} />
              </div>
            ) : null}

            <div className="flex-1" />
            <footer className="flex flex-wrap items-center gap-x-5 gap-y-3 border-t border-line bg-sidebar px-4 pb-5 pt-4 wide:px-8">
              <Button
                variant="secondary"
                size="lg"
                aria-disabled={step === 0}
                onClick={() => step > 0 && go(step - 1)}
              >
                <ChevronLeft />
                Back
              </Button>
              <span className="flex flex-[1_1_240px] flex-col gap-1.5">
                <SegmentedProgress
                  value={(step + 1) / 6}
                  segments={6}
                  tone="brass"
                  height={6}
                  gap={3}
                  decorative
                />
                <span className="font-mono text-xs text-text-2">
                  {step < 5
                    ? `Step ${step + 1} of 6 · next: ${STEPS[step + 1]}`
                    : 'Step 6 of 6 · everything can be changed later in Settings'}
                </span>
              </span>
              {step === 0 ? (
                ownerDone ? (
                  <Button key="continue-1" variant="primary" size="lg" onClick={() => go(1)}>
                    Continue
                    <ChevronRight />
                  </Button>
                ) : (
                  <Button key="owner" type="submit" form={ownerFormId} variant="primary" size="lg">
                    {nextLabel}
                    <ChevronRight />
                  </Button>
                )
              ) : step === 4 ? (
                <Button key="paths" type="submit" form={pathsFormId} variant="primary" size="lg">
                  {nextLabel}
                  <ChevronRight />
                </Button>
              ) : step < 5 ? (
                <Button key={`next-${step}`} variant="primary" size="lg" onClick={() => go(step + 1)}>
                  {nextLabel}
                  <ChevronRight />
                </Button>
              ) : (
                <Button
                  key="finish"
                  variant="outline-brass"
                  size="lg"
                  onClick={finish}
                  busy={complete.isPending}
                >
                  Finish &amp; open StayArrwhile
                </Button>
              )}
            </footer>
          </main>
        </div>
      </div>
    </MotionPreference>
  )
}

function initialStep(st?: Schemas['SetupStatus']): number {
  if (!st || st.needsOwner) return 0
  if (!st.steps.includes(5)) return 4
  return 5
}

function SetupDial({ doneN }: { doneN: number }) {
  const word = doneN === 5 ? '✓ Fair' : doneN >= 2 ? '◐ Rising' : '○ Low'
  const note =
    doneN === 0
      ? 'The needle climbs as each step is completed.'
      : doneN === 5
        ? 'All five stations report in. Ready to open.'
        : `${doneN} of 5 steps complete. ${5 - doneN} to go.`
  return (
    <div className="flex flex-col items-center gap-3 rounded-md border border-line bg-panel p-4">
      <span className="t-label flex justify-between gap-2 self-stretch">
        <span>Setup pressure</span>
        <span className={doneN === 5 ? 'text-ok' : doneN >= 2 ? 'text-brass' : 'text-text-2'}>{word}</span>
      </span>
      <Dial
        value={doneN * 20}
        size={180}
        ticks={21}
        tone={doneN === 5 ? 'ok' : 'brass'}
        label="Setup progress"
        valueText={`${doneN} of 5 steps complete`}
      >
        <span
          aria-hidden="true"
          className="absolute inset-x-0 bottom-[18px] text-center font-mono text-[26px] font-semibold text-teal"
        >
          {doneN}
          <span className="text-xs text-muted"> / 5</span>
        </span>
      </Dial>
      <span className="self-stretch font-mono text-xs leading-relaxed text-text-2">{note}</span>
    </div>
  )
}

function InstrumentsOnline({
  step,
  done,
  ownerDone,
}: {
  step: number
  done: Set<number>
  ownerDone: boolean
}) {
  const servers = useQuery({ ...mediaServersQuery, enabled: ownerDone }).data?.servers ?? []
  const clients = useQuery({ ...clientsQuery, enabled: ownerDone }).data ?? []
  const rows: Array<{ label: string; on: boolean; val: string; tone: 'ok' | 'brass' | 'muted' }> = [
    { label: 'Owner', on: ownerDone, val: '● Owner · local account', tone: 'ok' },
    {
      label: 'Media server',
      on: step > 1 || done.has(2),
      val: servers.length
        ? `● ${servers.map((x) => x.name).join(' + ')} · ${servers.reduce((n, x) => n + x.libraries.filter((l) => l.rootFolderId).length, 0)} libraries`
        : '▲ No server connected',
      tone: servers.length ? 'ok' : 'muted',
    },
    {
      label: 'Download clients',
      on: step > 2 || done.has(3),
      val: clients.length ? `● ${clients.map((c) => c.name).join(' · ')}` : '▲ No client connected',
      tone: clients.length ? 'ok' : 'muted',
    },
    { label: 'Library', on: step > 3, val: '◐ Empty until you add or import', tone: 'brass' },
    { label: 'Paths & naming', on: done.has(5), val: '● 3 roots · naming saved', tone: 'ok' },
  ]
  return (
    <DividedGrid rounded="md">
      <span className="t-label bg-sidebar px-3 py-2.5">Instruments online</span>
      {rows.map((m, i) => (
        <div
          key={m.label}
          className={cx('flex flex-col gap-1.5 px-3 py-2.5', m.on ? 'bg-panel' : 'bg-dial-face')}
        >
          <span className="font-mono text-[11px] uppercase tracking-[0.12em] text-muted">{m.label}</span>
          <SegmentedProgress
            value={m.on ? (m.tone === 'ok' ? 1 : m.tone === 'brass' ? 0.5 : 0) : 0}
            segments={12}
            height={6}
            tone={m.tone === 'brass' ? 'brass' : 'progress'}
            decorative
          />
          <span
            className={cx(
              'font-mono text-xs',
              !m.on
                ? 'text-muted'
                : m.tone === 'ok'
                  ? 'font-semibold text-ok'
                  : m.tone === 'brass'
                    ? 'font-semibold text-brass'
                    : 'text-text-2',
            )}
          >
            {m.on ? m.val : `○ Waiting for step ${i + 1}`}
          </span>
        </div>
      ))}
    </DividedGrid>
  )
}
