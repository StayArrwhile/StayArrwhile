import { useCreateRequest, useWithdrawRequest, type AskResult } from '@/api/household'
import {
  buttonClass,
  cx,
  toneSymbol,
  toneText,
  type ButtonSize,
  type ButtonVariant,
} from '@/components/primitives'
import { AddButton } from '@/features/add/AddButton'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { PlayButton } from '@/features/shell/PlayButton'
import { askVerb } from './words'

type Item = Pick<AskResult, 'kind' | 'tmdbId' | 'title' | 'itemId' | 'state' | 'action' | 'request'> &
  Partial<Pick<AskResult, 'year' | 'posterPath'>>

/**
 * What the viewer can do about a title, as one button (Discover, F2):
 * Ask (or Add, for accounts approved at once), Me too, ✓ Asked (cancel
 * while pending), or Play when the library has it and a media server can
 * play it. Asking is the ordinary request: quotas, approval and the kids'
 * limit are the server's.
 *
 * There is no "Open" since v0.3.2: a title has one page, the library's
 * included, and Details beside this button is the way to it.
 */
export function TitleAction({
  item,
  size = 'md',
  autoApprove,
  noneLeft,
  seasons,
  glass,
  fill,
  v2,
  className,
}: {
  item: Item
  size?: ButtonSize
  autoApprove: boolean
  /** Set when the viewer's quota for this kind is used up: says until when. */
  noneLeft?: string
  /** Seasons to ask for (series; empty = all). */
  seasons?: number[]
  /** On artwork: a surface the words read on for the secondary buttons. */
  glass?: boolean
  /**
   * Fill the width it is given (a poster card's): the button is as wide as
   * the poster and its words may wrap, so it never spills into the next
   * card (v0.2.4: "Play on Plex" was wider than its poster on a phone).
   */
  fill?: boolean
  /**
   * Version 2 (v0.3.0: the spotlight, the preview card and the peek
   * sheet): softer corners, the strong scrim on artwork, and "Asked" as a
   * status (◐ and the word, as on the poster's badge) once it can no
   * longer be cancelled, in place of a dimmed button.
   */
  v2?: boolean
  className?: string
}) {
  const create = useCreateRequest()
  const withdraw = useWithdrawRequest()
  const verb = askVerb(autoApprove)
  const round = v2 ? 'rounded-control' : undefined
  const fit = cx(fill && 'w-full !whitespace-normal px-2 text-center leading-tight', round) || undefined
  // The second-rank button: outlined, on a scrim when it sits on artwork.
  const second: ButtonVariant = v2 && glass ? 'onart' : 'secondary'
  const secondCls = cx(glass && !v2 && 'bg-glass', fit)
  let control: React.ReactNode = null
  switch (item.action) {
    case 'open':
      // StayArrwhile never plays media itself: Play hands off to the server
      // that has it, and shows nothing until one does.
      if (item.state !== 'available' || item.itemId <= 0) return null
      return <PlayButton kind={item.kind} id={item.itemId} size={size} className={cx(fit, className)} />
    case 'asked': {
      const mine = !!item.request?.mine
      const settled = mine && item.request?.status !== 'pending'
      control =
        v2 && settled ? (
          // The same symbol and tone as the poster's badge for this state
          // (◐: approved and on its way). A green tick would read as done.
          <span
            className={cx(
              'inline-flex min-h-10 items-center gap-1.5 rounded-chip px-2.5 text-sm font-semibold',
              toneText.progress,
              glass ? 'bg-scrim-strong' : 'bg-panel-active',
            )}
          >
            <span aria-hidden="true">{toneSymbol.progress}</span> Asked
          </span>
        ) : (
          <button
            type="button"
            aria-pressed="true"
            aria-label={
              mine
                ? `Asked: cancel the request for ${item.title}`
                : `Me too: take back your vote for ${item.title}`
            }
            disabled={settled || withdraw.isPending}
            onClick={() => item.request && withdraw.mutate(item.request.id)}
            className={buttonClass(second, size, cx('!border-ok !text-ok', secondCls))}
          >
            <span aria-hidden="true">✓ </span>
            {mine ? 'Asked' : 'Me too'}
          </button>
        )
      break
    }
    case 'metoo':
      control = (
        <button
          type="button"
          aria-pressed="false"
          aria-label={`Me too: ask for ${item.title} as well`}
          disabled={create.isPending}
          onClick={() => create.mutate({ kind: item.kind, tmdbId: item.tmdbId, seasons, source: 'discover' })}
          className={buttonClass(second, size, secondCls)}
        >
          Me too
        </button>
      )
      break
    case 'ask':
      // Add or Ask is one flow everywhere (item 56, v0.3.2): one click with
      // the defaults, and the arrow for "Add with…".
      return (
        <AddButton
          target={{
            kind: item.kind,
            tmdbId: item.tmdbId,
            title: item.title,
            year: item.year,
            posterPath: item.posterPath,
          }}
          verb={verb}
          // Listed in the library, not followed: Follow, not Add.
          follow={item.itemId > 0}
          size={size}
          onArt={glass}
          noneLeft={noneLeft}
          fill={fill}
          className={className}
        />
      )
  }
  if (!control) return null
  return (
    <span
      className={cx('flex flex-col gap-2', fill ? 'items-stretch' : 'items-start', className)}
      aria-busy={create.isPending || withdraw.isPending || undefined}
    >
      {control}
      <InlineProblem error={create.error} />
      <InlineProblem error={withdraw.error} />
    </span>
  )
}
