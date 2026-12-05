import type { ReactNode } from 'react'
import { Sheet } from './Sheet'

export interface PeekSheetProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  /** The poster. */
  image?: string
  /** Square cover (music). */
  square?: boolean
  /** Beside the poster, under the title: chips and the status. */
  facts?: ReactNode
  /** Under them: a sentence about it. */
  children?: ReactNode
  /** The buttons: one action and Details. */
  actions: ReactNode
}

/**
 * Peek sheet (version 2): the preview card for a touch screen. A tap on a
 * poster brings it up from the bottom with the same facts and the same one
 * action; Details goes on to the title. Escape, the close button, a tap
 * outside and Back all close it, and focus returns to the poster.
 */
export function PeekSheet({
  open,
  onOpenChange,
  title,
  image,
  square,
  facts,
  children,
  actions,
}: PeekSheetProps) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange} title={title} hideTitle from="bottom">
      <div className="grid grid-cols-[84px_minmax(0,1fr)] items-start gap-3.5">
        <span
          className={
            'relative block overflow-hidden rounded-card bg-hero ' +
            (square ? 'aspect-square' : 'aspect-[2/3]')
          }
        >
          {image ? <img src={image} alt="" className="absolute inset-0 h-full w-full object-cover" /> : null}
        </span>
        <div className="flex min-w-0 flex-col items-start gap-2">
          <p aria-hidden="true" className="m-0 text-xl font-bold leading-tight">
            {title}
          </p>
          {facts}
        </div>
      </div>
      {children ? <div className="mt-3.5 text-[13px] leading-normal text-text">{children}</div> : null}
      <div className="mt-3.5 flex flex-wrap items-start gap-2.5">{actions}</div>
    </Sheet>
  )
}
