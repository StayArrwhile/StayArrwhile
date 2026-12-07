import { useQuery } from '@tanstack/react-query'
import { urlBase } from '@/api/client'
import { imageUrl } from '@/api/films'
import {
  autopilotLogQuery,
  useResolveCard,
  type AutopilotCard as Card,
  type AutopilotEntry,
} from '@/api/autopilot'
import { Button, buttonClass, cx, toneSymbol, toneText } from '@/components/primitives'
import { NeedsYouCard } from '@/components/v2'
import { HrefLink } from '@/features/library/LibraryRows'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { formatWhen } from '@/lib/format'
import { useClock } from '@/features/indexers/indexerStatus'
import { areaWords, entryWord } from './words'

/**
 * A Needs you card the autopilot raised (v0.4.0): what is wrong, what it
 * tried, the next step, and its choices as buttons, in place. ▲: it waits
 * on the owner. The same card on Home and on Activity; `compact` (Home)
 * leaves out what was tried.
 */
export function AutopilotCard({ card, compact }: { card: Card; compact?: boolean }) {
  const resolve = useResolveCard()
  const image =
    card.itemKind === 'film' || card.itemKind === 'series'
      ? (imageUrl(urlBase(), 'w185', card.posterPath) ?? '')
      : undefined
  return (
    <NeedsYouCard
      tone="warn"
      title={card.title}
      subject={<span className="font-normal text-text-2">{areaWords[card.area] ?? 'Autopilot'}</span>}
      detail={card.detail}
      image={image}
      actions={
        <>
          {card.choices.map((c) => {
            if (c.action === 'search' || c.action === 'open') {
              // The card's address may carry a query ("/series?fit=misfit") as
              // well as a place on the page ("/settings/autopilot#vpn").
              return (
                <HrefLink
                  key={c.action}
                  href={card.href || '/activity'}
                  className={buttonClass(c.primary ? 'primary' : 'secondary', 'sm')}
                >
                  {c.label}
                </HrefLink>
              )
            }
            return (
              <Button
                key={c.action}
                variant={c.primary ? 'primary' : 'secondary'}
                size="sm"
                busy={resolve.isPending && resolve.variables?.action === c.action}
                onClick={() => resolve.mutate({ id: card.id, action: c.action })}
              >
                {c.label}
              </Button>
            )
          })}
        </>
      }
    >
      {card.nextStep ? <p className="t-small m-0">{card.nextStep}</p> : null}
      {!compact && card.tried.length ? (
        <div className="flex flex-col gap-1">
          <span className="t-label">What was tried</span>
          <ol className="m-0 flex list-decimal flex-col gap-0.5 pl-5 text-sm">
            {card.tried.map((t, i) => (
              <li key={i} className="[overflow-wrap:anywhere]">
                {t}
              </li>
            ))}
          </ol>
        </div>
      ) : null}
      <InlineProblem error={resolve.error} />
    </NeedsYouCard>
  )
}

/**
 * The autopilot's log (Activity, v0.4.0): every step it took or offered,
 * newest first, each with a symbol and a word, the title and the reason.
 */
export function AutopilotLog({ limit = 12 }: { limit?: number }) {
  const log = useQuery(autopilotLogQuery(undefined, limit))
  const c = useClock()
  const es = log.data?.entries ?? []
  if (log.isPending) return null
  if (log.error) return <InlineProblem error={log.error} />
  if (es.length === 0)
    return (
      <p className="t-body m-0 text-text-2">
        <span aria-hidden="true">○ </span>
        Nothing to do so far. Downloads that stop moving are rescued here, and held-up imports tried again,
        each with its reason.
      </p>
    )
  return (
    <ul aria-label="Autopilot" className="m-0 flex list-none flex-col p-0">
      {es.map((e) => (
        <LogRow key={e.id} e={e} now={c.now} tz={c.tz} clock24={c.clock24} />
      ))}
    </ul>
  )
}

function LogRow({ e, now, tz, clock24 }: { e: AutopilotEntry; now: number; tz: string; clock24: boolean }) {
  const w = entryWord(e)
  return (
    <li className="grid grid-cols-1 gap-x-4 gap-y-1 border-t border-line py-3 first:border-t-0 phone:grid-cols-[120px_minmax(0,1fr)]">
      <span className="t-small pt-0.5">{formatWhen(e.at, now, tz, clock24)}</span>
      <span className="flex min-w-0 flex-col gap-0.5">
        <span className="flex flex-wrap items-baseline gap-x-2.5">
          <span className={cx('text-sm font-semibold', toneText[w.tone])}>
            <span aria-hidden="true">{toneSymbol[w.tone]} </span>
            {w.word}
          </span>
          <span className="text-[15px] font-semibold [overflow-wrap:anywhere]">{e.title}</span>
          {areaWords[e.area] !== e.title ? <span className="t-small">{areaWords[e.area]}</span> : null}
        </span>
        {e.reason ? <span className="text-sm [overflow-wrap:anywhere]">{e.reason}</span> : null}
        {e.detail ? <span className="t-readout break-all text-xs text-text-2">{e.detail}</span> : null}
      </span>
    </li>
  )
}
