import type { ReactNode } from 'react'
import { cx } from '@/components/primitives'

/**
 * The sentence that opens a page (version 2): what is here and what is
 * wrong, in words, in place of a strip of stat tiles. `quiet` is the
 * smaller, secondary-colour form under a page title.
 */
export function Lede({
  children,
  quiet,
  className,
}: {
  children: ReactNode
  quiet?: boolean
  className?: string
}) {
  return (
    <p className={cx('m-0 max-w-[64ch]', quiet ? 't-body text-text-2' : 't-lead text-text', className)}>
      {children}
    </p>
  )
}
