import { buttonClass, ChevronLeft, ChevronRight, cx, PauseIcon, PlayIcon } from '@/components/primitives'

/**
 * A carousel's controls: which slide it is on, Pause and the ‹ › buttons.
 *
 * D2 (the Overview's Docked hero): dots, one per slide, along the bottom;
 * below 640 px the dots give way to a "3 of 10" counter (v0.2.4: ten 44 px
 * dots don't fit beside the buttons on a phone).
 *
 * Version 2 (`v2`, v0.3.0: Discover's spotlight and the library banner):
 * always the counter, never dots, in the hero's bottom right corner from
 * 900 px and in a bar under the slides below that, so it never covers the
 * slide's own buttons. Swipes, ‹ › and the arrow keys move between slides,
 * and each slide names its place ("3 of 10: …").
 */
export function CarouselControls({
  titles,
  index,
  go,
  moving,
  paused,
  setPaused,
  className,
  v2,
}: {
  titles: string[]
  index: number
  go: (i: number) => void
  moving: boolean
  paused: boolean
  setPaused: (p: boolean) => void
  /** Where the bar sits (default: over the bottom of the slides). */
  className?: string
  v2?: boolean
}) {
  if (titles.length < 2) return null
  if (v2) {
    const btn = buttonClass('onart', 'sm', 'rounded-control w-11 px-0 phone:w-10')
    return (
      <div
        className={cx(
          'gut flex items-center justify-between gap-2 py-2 wide:absolute wide:bottom-10 wide:right-0 wide:justify-end wide:py-0',
          className,
        )}
      >
        <p className="t-readout m-0 text-text wide:rounded-chip wide:bg-scrim-strong wide:px-2 wide:py-1">
          {index + 1} of {titles.length}
        </p>
        <div className="flex items-center gap-2">
          {moving ? (
            <button
              type="button"
              aria-pressed={paused}
              aria-label={paused ? 'Play' : 'Pause'}
              title={paused ? 'Start the slides again' : 'Hold on this slide'}
              onClick={() => setPaused(!paused)}
              className={btn}
            >
              {paused ? <PlayIcon /> : <PauseIcon />}
            </button>
          ) : null}
          <button type="button" aria-label="Previous slide" onClick={() => go(index - 1)} className={btn}>
            <ChevronLeft />
          </button>
          <button type="button" aria-label="Next slide" onClick={() => go(index + 1)} className={btn}>
            <ChevronRight />
          </button>
        </div>
      </div>
    )
  }
  return (
    <div
      className={cx(
        'flex items-center justify-between gap-3 px-4 wide:px-8',
        className ?? 'absolute inset-x-0 bottom-3',
      )}
    >
      <p className="m-0 font-mono text-sm text-text phone:hidden">
        {index + 1} of {titles.length}
      </p>
      <div
        className="hidden flex-wrap items-center gap-1 phone:flex"
        role="group"
        aria-label="Choose a slide"
      >
        {titles.map((title, i) => (
          <button
            key={`${i}-${title}`}
            type="button"
            aria-label={`Show ${title}`}
            aria-current={i === index ? 'true' : undefined}
            onClick={() => go(i)}
            className="flex h-10 w-10 items-center justify-center border-0 bg-transparent p-0"
          >
            <span
              aria-hidden="true"
              className={cx(
                'block h-1.5 rounded-[1px] transition-[width]',
                i === index ? 'w-6 bg-brass' : 'w-3 bg-text-2',
              )}
            />
          </button>
        ))}
      </div>
      <div className="flex items-center gap-2">
        {moving ? (
          <button
            type="button"
            aria-pressed={paused}
            onClick={() => setPaused(!paused)}
            className={buttonClass('secondary', 'sm', 'min-h-11 min-w-[72px] bg-glass phone:min-h-10')}
          >
            {paused ? 'Play' : 'Pause'}
          </button>
        ) : null}
        <button
          type="button"
          aria-label="Previous slide"
          onClick={() => go(index - 1)}
          className={buttonClass('secondary', 'sm', 'min-h-11 w-11 bg-glass px-0 phone:min-h-10 phone:w-10')}
        >
          <span aria-hidden="true">‹</span>
        </button>
        <button
          type="button"
          aria-label="Next slide"
          onClick={() => go(index + 1)}
          className={buttonClass('secondary', 'sm', 'min-h-11 w-11 bg-glass px-0 phone:min-h-10 phone:w-10')}
        >
          <span aria-hidden="true">›</span>
        </button>
      </div>
    </div>
  )
}
