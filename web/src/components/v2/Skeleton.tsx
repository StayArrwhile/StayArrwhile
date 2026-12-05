import { cx } from '@/components/primitives'

type CardShape = 'card' | 'square' | 'still' | 'tile'

export interface SkeletonProps {
  /**
   * The shape of what is coming: a poster `card` (or a `square` cover, a
   * wide `still`, a type `tile`), a whole `row` of cards under a heading,
   * a `hero`, or lines of `text`.
   */
  shape?: CardShape | 'row' | 'hero' | 'text'
  /** For `row`: what its cards are, and how many. */
  of?: CardShape
  count?: number
  /** For `text`: how many lines. */
  lines?: number
  className?: string
}

const card: Record<CardShape, string> = {
  card: 'w-[104px] aspect-[2/3] phone:w-[168px]',
  square: 'w-[104px] aspect-square phone:w-[168px]',
  still: 'w-[224px] aspect-video phone:w-[288px]',
  tile: 'h-[92px] w-[168px] phone:w-[216px]',
}

/**
 * Skeletons (version 2, motion 4 of 4): the shape of what is on its way,
 * with a slow shimmer that stops under reduced motion. Decorative: say
 * what is loading in a role="status" beside it.
 */
export function Skeleton({ shape = 'card', of = 'card', count = 8, lines = 2, className }: SkeletonProps) {
  if (shape === 'hero') {
    return (
      <span
        aria-hidden="true"
        data-skeleton="hero"
        className={cx('skel block h-[330px] w-full rounded-none phone:h-[400px]', className)}
      />
    )
  }
  if (shape === 'text') {
    return (
      <span aria-hidden="true" data-skeleton="text" className={cx('flex flex-col gap-2', className)}>
        {Array.from({ length: lines }, (_, i) => (
          <span key={i} className="skel block h-3.5" style={{ width: `${i === lines - 1 ? 60 : 92}%` }} />
        ))}
      </span>
    )
  }
  if (shape === 'row') {
    return (
      <span aria-hidden="true" data-skeleton="row" className={cx('flex flex-col gap-3.5', className)}>
        <span className="skel block h-5 w-48" />
        <span className="flex gap-2.5 overflow-hidden phone:gap-4">
          {Array.from({ length: count }, (_, i) => (
            <span key={i} className={cx('skel block flex-none', card[of])} />
          ))}
        </span>
      </span>
    )
  }
  return (
    <span
      aria-hidden="true"
      data-skeleton={shape}
      className={cx('skel block flex-none', card[shape], className)}
    />
  )
}
