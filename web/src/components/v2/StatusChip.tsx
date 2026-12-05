import { Popover } from 'radix-ui'
import type { ReactNode } from 'react'
import { cx, toneSymbol, toneText, type Tone } from '@/components/primitives'

/** One thing the chip says: "◐ 4 at sea", "▲ 3 need you". */
export interface StatusPart {
  tone: Tone
  /** The number, shown at every width. */
  count: number
  /** The words after it ("at sea", "need you"). Hidden below 900 px, still spoken. */
  words: string
  symbol?: string
}

export interface StatusChipProps {
  /** What is going on. With none, the chip says all is calm. */
  parts: StatusPart[]
  /** On artwork (the bar is clear) or on the page. */
  onArt?: boolean
  /** The tray: the same things as lines you can open. */
  children: ReactNode
  className?: string
}

/**
 * Status chip (version 2): what is at sea and what needs you, in the top
 * bar on every page, in place of the clock and RSS readout. Each part is a
 * symbol and words. It opens a short tray of the same things, each a link
 * to where it is dealt with.
 */
export function StatusChip({ parts, onArt, children, className }: StatusChipProps) {
  const calm = parts.length === 0
  const said = calm ? 'All calm' : parts.map((p) => `${p.count} ${p.words}`).join(', ')
  return (
    <Popover.Root>
      <Popover.Trigger
        aria-label={`Status: ${said}. Open the tray`}
        data-status-chip=""
        className={cx(
          'flex h-10 items-center gap-2.5 whitespace-nowrap rounded-control border px-3 text-[13px] font-semibold',
          onArt ? 'border-line-on-hero bg-scrim-strong' : 'border-line-strong bg-panel',
          className,
        )}
      >
        {calm ? (
          <Part tone="ok" text="Calm" />
        ) : (
          parts.map((p) => (
            <span key={p.words} className={toneText[p.tone]}>
              <span aria-hidden="true">{p.symbol ?? toneSymbol[p.tone]} </span>
              {p.count}
              <span className="hidden wide:inline"> {p.words}</span>{' '}
            </span>
          ))
        )}
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content
          align="end"
          sideOffset={8}
          collisionPadding={12}
          aria-label="Status tray"
          className="settle z-50 flex w-[min(360px,calc(100vw-24px))] flex-col gap-1 rounded-sheet border border-line-strong bg-raised p-2 text-text shadow-lift outline-none"
        >
          {children}
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  )
}

function Part({ tone, text }: { tone: Tone; text: string }) {
  return (
    <span className={toneText[tone]}>
      <span aria-hidden="true">{toneSymbol[tone]} </span>
      {text}
    </span>
  )
}

/** A line in the tray: a symbol, what it is, and (as a link) where to deal with it. */
export function TrayLine({
  tone,
  symbol,
  children,
  detail,
  render,
}: {
  tone: Tone
  symbol?: string
  children: ReactNode
  /** A quieter second part ("52.0 MB/s"). */
  detail?: ReactNode
  /** Makes the line a link: called with its class and contents. */
  render?: (className: string, children: ReactNode) => ReactNode
}) {
  const body = (
    <>
      <span aria-hidden="true" className={cx('w-4 flex-none text-center', toneText[tone])}>
        {symbol ?? toneSymbol[tone]}
      </span>
      <span className="min-w-0 flex-1 text-sm font-semibold">{children}</span>
      {detail ? <span className="t-readout flex-none text-text-2">{detail}</span> : null}
      {render ? (
        <span aria-hidden="true" className="flex-none text-text-2">
          ›
        </span>
      ) : null}
    </>
  )
  const cls = cx(
    'flex min-h-11 items-center gap-2.5 rounded-control px-2.5 text-text no-underline',
    render && 'hover:bg-panel-active hover:text-text',
  )
  return render ? <>{render(cls, body)}</> : <div className={cls}>{body}</div>
}
