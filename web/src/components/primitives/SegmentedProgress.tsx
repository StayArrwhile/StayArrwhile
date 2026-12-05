import { cx, type Tone } from './cx'

const fillClass: Partial<Record<Tone, string>> = {
  progress: 'bg-teal',
  brass: 'bg-brass',
  ok: 'bg-ok',
  warn: 'bg-warn',
  error: 'bg-error',
}

export interface SegmentedProgressProps {
  /** 0–1. */
  value: number
  /** 10–32 segments. */
  segments?: number
  tone?: Tone
  /** Segment height in px. */
  height?: number
  gap?: number
  /** Accessible name; omit with `decorative` when the value is printed nearby. */
  label?: string
  valueText?: string
  decorative?: boolean
  className?: string
}

/** Segmented progress: teal segments when filled, --line when empty (DESIGN-SYSTEM §4). */
export function SegmentedProgress({
  value,
  segments = 12,
  tone = 'progress',
  height = 8,
  gap = 2,
  label,
  valueText,
  decorative,
  className,
}: SegmentedProgressProps) {
  const v = Math.max(0, Math.min(1, Number.isFinite(value) ? value : 0))
  const on = Math.round(v * segments)
  const a11y = decorative
    ? { 'aria-hidden': true as const }
    : {
        role: 'progressbar',
        'aria-label': label,
        'aria-valuemin': 0,
        'aria-valuemax': 100,
        'aria-valuenow': Math.round(v * 100),
        'aria-valuetext': valueText,
      }
  return (
    <span
      {...a11y}
      className={cx('grid', className)}
      style={{ gridTemplateColumns: `repeat(${segments}, minmax(0, 1fr))`, gap }}
    >
      {Array.from({ length: segments }, (_, i) => (
        <span
          key={i}
          data-on={i < on || undefined}
          className={cx('rounded-[1px] transition-colors duration-300', i < on ? fillClass[tone] : 'bg-line')}
          style={{ height }}
        />
      ))}
    </span>
  )
}
