import { motion } from 'motion/react'
import type { ReactNode } from 'react'
import { useMotionAllowed } from '@/lib/useMotionAllowed'
import { cx, toneVar, type Tone } from './cx'

export interface DialProps {
  /** 0–100. */
  value: number
  /** Diameter in px: 96 for gauge strips, 180–220 for hero dials. */
  size?: number
  /** Tick marks: 11 for small gauges, 21 for large dials. */
  ticks?: number
  tone?: Tone
  /** "barometer" draws the stormy / change / fair zones instead of a fill arc. */
  variant?: 'gauge' | 'barometer'
  /** Muted needle for "no reading yet". */
  idle?: boolean
  /** Accessible name, e.g. "Throughput". Omit with `decorative` when a visible readout sits beside the dial. */
  label?: string
  /** Spoken value, e.g. "52 MB/s, 52 percent". */
  valueText?: string
  /** Hide from assistive tech (the value is already printed next to it). */
  decorative?: boolean
  /** Content inside the face, e.g. a readout or zone labels. */
  children?: ReactNode
  className?: string
}

const SWEEP = 270 // degrees, from −135° to +135°

/**
 * Dial gauge: a conic arc on a dial face, tick marks, a brass needle and a
 * hub (DESIGN-SYSTEM §4). The needle swings on a spring; with reduced motion
 * (system setting or the owner's "Animate dials" off) it jumps.
 */
export function Dial({
  value,
  size = 96,
  ticks = 11,
  tone = 'progress',
  variant = 'gauge',
  idle,
  label,
  valueText,
  decorative,
  children,
  className,
}: DialProps) {
  const animate = useMotionAllowed()
  const pct = Math.max(0, Math.min(100, Number.isFinite(value) ? value : 0))
  const large = size > 150
  const r = size / 2
  const deg = (SWEEP / 100) * pct
  const fill = toneVar[tone]
  const ring =
    variant === 'barometer'
      ? // Stormy, change and fair zones (D2Overview); grey while idle (D2Empty).
        `conic-gradient(from 225deg, ${idle ? 'var(--line-strong)' : 'var(--error)'} 0deg 106deg, var(--dial-face) 106deg 110deg, ${idle ? 'var(--line-strong)' : 'var(--warn)'} 110deg 214deg, var(--dial-face) 214deg 218deg, ${idle ? 'var(--line-strong)' : 'var(--ok)'} 218deg 270deg, transparent 270deg)`
      : `conic-gradient(from 225deg, ${fill} 0deg ${deg}deg, var(--line) ${deg}deg 270deg, transparent 270deg)`
  const needleTone = idle || pct === 0 ? 'var(--muted)' : 'var(--brass)'
  const step = SWEEP / (ticks - 1)
  const tickInset = large ? 20 : 14
  const needleLen = r - (large ? 30 : 16)

  const a11y = decorative
    ? { 'aria-hidden': true as const }
    : {
        role: 'meter',
        'aria-label': label,
        'aria-valuemin': 0,
        'aria-valuemax': 100,
        'aria-valuenow': Math.round(pct),
        'aria-valuetext': valueText ?? `${Math.round(pct)} percent`,
      }

  return (
    <div
      {...a11y}
      className={cx('relative shrink-0 rounded-full', className)}
      style={{ width: size, height: size, background: ring }}
    >
      <div
        className="absolute rounded-full border border-line bg-dial-face"
        style={{ inset: large ? 7 : 5 }}
      />
      {Array.from({ length: ticks }, (_, i) => {
        const big = i % 5 === 0
        return (
          <span
            key={i}
            className={cx('absolute left-1/2 top-1/2', big ? 'bg-text' : 'bg-muted')}
            style={{
              width: big ? 2 : 1,
              height: big ? 9 : 5,
              margin: big ? '-4.5px 0 0 -1px' : '-2.5px 0 0 -0.5px',
              transform: `rotate(${-135 + i * step}deg) translateY(-${r - tickInset}px)`,
            }}
          />
        )
      })}
      {children}
      <motion.span
        data-testid="dial-needle"
        className="absolute bottom-1/2 left-1/2 rounded-[1px]"
        style={{
          width: 2,
          height: needleLen,
          marginLeft: -1,
          background: needleTone,
          originX: 0.5,
          originY: 1,
        }}
        initial={animate ? { rotate: -135 } : false}
        animate={{ rotate: -135 + deg }}
        transition={animate ? { type: 'spring', stiffness: 120, damping: 14, mass: 0.8 } : { duration: 0 }}
      />
      <span
        className="absolute left-1/2 top-1/2 box-border rounded-full border-2 border-dial-face"
        style={{ width: 10, height: 10, margin: '-5px 0 0 -5px', background: needleTone }}
      />
    </div>
  )
}
