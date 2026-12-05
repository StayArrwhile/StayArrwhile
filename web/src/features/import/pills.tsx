import type { Schemas } from '@/api/client'
import { StatusPill } from '@/components/primitives'
import { appStatus, toneOf } from './format'

const SYMBOLS = ['●', '◐', '○', '▲', '✕', '◆', '✓']

/** A pill from a server label such as "● SAME PATH" (symbol + word). */
export function LabelPill({
  label,
  tone,
  live,
}: {
  label: string
  tone: Schemas['MigrateTone']
  live?: boolean
}) {
  const first = [...label][0] ?? ''
  const hasSymbol = SYMBOLS.includes(first)
  return (
    <StatusPill tone={toneOf[tone]} symbol={hasSymbol ? first : undefined} live={live}>
      {hasSymbol ? label.slice(first.length).trim() : label}
    </StatusPill>
  )
}

export function AppStatusPill({ status, live }: { status: Schemas['MigrateAppStatus']; live?: boolean }) {
  const s = appStatus[status]
  return (
    <StatusPill tone={s.tone} symbol={s.symbol} live={live}>
      {s.word}
    </StatusPill>
  )
}
