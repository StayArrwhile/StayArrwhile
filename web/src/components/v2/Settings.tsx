import { useId, type ReactNode } from 'react'
import { cx, toneSymbol, toneText, type Tone } from '@/components/primitives'
import { HashLink } from './HashLink'

/**
 * A group of settings (version 2, v0.3.3): a sentence-case heading and a
 * sentence of help in the reading font, with the fields beside them from
 * 900 px (under them on a narrower screen). Groups are set apart by a
 * hairline, not boxed. `actions` hold the group's own Save or Test when
 * the page saves group by group.
 */
export function SettingsGroup({
  id,
  title,
  help,
  actions,
  status,
  stacked,
  children,
  className,
}: {
  /** Heading and help above, content full width: for a group of cards or a table. */
  stacked?: boolean
  /** The anchor OnThisPage links to (and old addresses' #hash). */
  id?: string
  title: string
  help?: ReactNode
  /** The group's Save, Test or Reload, under its fields. */
  actions?: ReactNode
  /** A status beside the heading (a Pill). */
  status?: ReactNode
  children: ReactNode
  className?: string
}) {
  const auto = useId()
  const hid = `${id ?? auto}-h`
  return (
    <section
      id={id}
      aria-labelledby={hid}
      data-settings-group
      className={cx(
        'grid scroll-mt-[calc(var(--topbar-h)+var(--safe-top)+32px)] grid-cols-1 gap-x-10 gap-y-4 border-t border-line pt-7 first:border-t-0 first:pt-0',
        !stacked && 'wide:grid-cols-[minmax(220px,300px)_minmax(0,1fr)]',
        className,
      )}
    >
      <div className="flex min-w-0 flex-col gap-2">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <h2 id={hid} className="t-section m-0">
            {title}
          </h2>
          {status}
        </div>
        {help ? <div className="t-body m-0 max-w-[60ch] text-text-2">{help}</div> : null}
      </div>
      <div className="flex min-w-0 flex-col gap-4">
        {children}
        {actions ? <div className="flex flex-wrap items-center gap-2.5 pt-1">{actions}</div> : null}
      </div>
    </section>
  )
}

/**
 * "On this page": the groups of a long settings page as links. A list
 * under the title on a narrow screen; beside the page, and staying in
 * view, from 1120 px (OnThisPageLayout).
 */
export function OnThisPage({ items }: { items: Array<{ id: string; label: string }> }) {
  return (
    <nav aria-label="On this page" className="flex min-w-0 flex-col gap-1.5">
      <span className="t-label">On this page</span>
      <ul className="m-0 flex list-none flex-wrap gap-x-4 p-0 bar:flex-col">
        {items.map((it) => (
          <li key={it.id}>
            <HashLink
              to={it.id}
              className="tap inline-flex min-h-11 items-center text-sm font-semibold text-text-2 phone:min-h-10 no-underline hover:text-text"
            >
              {it.label}
            </HashLink>
          </li>
        ))}
      </ul>
    </nav>
  )
}

/** A long settings page: its groups, and OnThisPage beside them from 1120 px. */
export function OnThisPageLayout({
  items,
  children,
}: {
  items: Array<{ id: string; label: string }>
  children: ReactNode
}) {
  return (
    <div className="grid grid-cols-1 gap-8 bar:grid-cols-[minmax(0,1fr)_200px]">
      <div className="order-2 flex min-w-0 flex-col gap-8 bar:order-1">{children}</div>
      <div className="order-1 bar:order-2">
        <div className="bar:sticky bar:top-[calc(var(--topbar-h)+var(--safe-top)+32px)]">
          <OnThisPage items={items} />
        </div>
      </div>
    </div>
  )
}

/** A health check's readout split for its row (item 100): "● Reachable · 46 ms" → symbol, word, measurement. */
export function healthReadout(
  state: string,
  tone: Tone,
): { tone: Tone; symbol: string; word: string; measure: string } {
  const m = /^([●◐○▲✕])\s*/.exec(state)
  const symbol = m?.[1] ?? toneSymbol[tone]
  const rest = m ? state.slice(m[0].length) : state
  const at = rest.indexOf(' · ')
  const word = at >= 0 ? rest.slice(0, at) : rest
  const measure = at >= 0 ? rest.slice(at + 3) : ''
  // The symbol says the tone: ○ is idle (grey) even on a row that is OK, and
  // ◐ is the amber of a row that needs a look.
  const shown: Tone = symbol === '○' ? 'idle' : symbol === '◐' ? (tone === 'ok' ? 'progress' : tone) : tone
  return { tone: shown, symbol, word, measure }
}

/**
 * A health check (version 2, v0.3.3; laid out again for item 100): a fixed
 * status column, then the check's name and what it found, then its fix.
 * The status is two lines: the symbol and word on top in the tone's colour
 * ("● Reachable"), the measurement under it, small and grey ("46 ms"). The
 * column is the same width on every row, so the names line up; on a phone
 * the status sits above the name. A row that is fine carries no button: its
 * name is the link to the place (give `title` as a link).
 */
export function HealthRow({
  tone,
  word,
  title,
  detail,
  fix,
}: {
  tone: Tone
  /** The readout, as the server says it: "● Reachable · 46 ms", "▲ until 14:20", "OK". */
  word: string
  /** The check's name, or a link to its place. */
  title: ReactNode
  detail?: ReactNode
  fix?: ReactNode
}) {
  const r = healthReadout(word, tone)
  return (
    <li
      data-health-row=""
      className="grid min-w-0 grid-cols-1 items-start gap-x-5 gap-y-1.5 border-t border-line py-3.5 first:border-t-0 phone:grid-cols-[170px_minmax(0,1fr)_auto]"
    >
      <span data-health-status="" className="flex min-w-0 flex-col gap-0.5">
        <span className={cx('text-sm font-medium', toneText[r.tone])}>
          <span className="sr-only">
            {{ ok: 'OK', warn: 'Needs a look', error: 'Problem', idle: 'Idle', progress: 'In progress' }[
              r.tone as string
            ] ?? ''}
            :{' '}
          </span>
          <span aria-hidden="true">{r.symbol} </span>
          {r.word}
        </span>
        {r.measure ? <span className="t-small">{r.measure}</span> : null}
      </span>
      <span data-health-title="" className="flex min-w-0 flex-col gap-0.5">
        <span className="text-[15px] font-semibold [overflow-wrap:anywhere]">{title}</span>
        {detail ? <span className="t-small [overflow-wrap:anywhere]">{detail}</span> : null}
      </span>
      {fix ? <span className="flex flex-wrap items-center gap-2 phone:justify-end">{fix}</span> : null}
    </li>
  )
}
