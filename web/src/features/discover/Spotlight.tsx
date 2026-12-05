import { useInfiniteQuery } from '@tanstack/react-query'
import { urlBase } from '@/api/client'
import { discoverRowQuery, type DiscoverItem } from '@/api/discover'
import { imageUrl } from '@/api/films'
import { buttonClass } from '@/components/primitives'
import { Badge, Chip, Chips, Hero, HeroTitle, Skeleton } from '@/components/v2'
import { useCarousel } from '@/features/library/carousel'
import { CarouselControls } from '@/features/library/CarouselControls'
import { TitleAction } from './TitleAction'
import { TitleLink } from './TitleLink'
import { useAsking } from './useAsking'
import { stateBadge } from './words'

/** How many trending titles the spotlight rotates through. */
const SLIDES = 6

/**
 * The spotlight at the top of Discover (F2; on the version 2 Hero since
 * v0.3.0): this week's trending titles that aren't in the library yet,
 * over their backdrops. It rotates like the library's banner (the same
 * slide logic: it holds on hover and focus, has Pause, and stays still
 * under reduced motion). Each slide has the one action and Details, which
 * opens the title over the page.
 */
export function Spotlight({ rowId }: { rowId: string }) {
  const q = useInfiniteQuery(discoverRowQuery(rowId))
  if (q.isPending) return <Skeleton shape="hero" />
  const slides = (q.data?.pages[0]?.items ?? [])
    .filter((it) => it.backdropPath && (it.state === 'missing' || it.state === 'requested'))
    .slice(0, SLIDES)
  if (slides.length === 0) return null
  return <Slides slides={slides} />
}

/** Whether the spotlight has (or is loading) something to show: the bar is clear over it. */
export function useSpotlight(rowId: string | undefined): boolean {
  const q = useInfiniteQuery({ ...discoverRowQuery(rowId ?? ''), enabled: !!rowId })
  if (!rowId) return false
  if (q.isPending) return true
  return (q.data?.pages[0]?.items ?? []).some(
    (it) => it.backdropPath && (it.state === 'missing' || it.state === 'requested'),
  )
}

function Slides({ slides }: { slides: DiscoverItem[] }) {
  const base = urlBase()
  const { autoApprove, today, noneLeft } = useAsking()
  const { track, index, go, onScroll, auto, moving, paused, setPaused, hold } = useCarousel(slides.length)
  const n = slides.length
  return (
    // The WAI-ARIA carousel pattern, as the library's banner.
    <section
      aria-roledescription="carousel"
      aria-label="Trending, not in the library yet"
      className="relative overflow-hidden"
      {...hold}
    >
      <div
        ref={track}
        onScroll={onScroll}
        aria-live={auto ? 'off' : 'polite'}
        className="rail-scroll flex snap-x snap-mandatory overflow-x-auto"
      >
        {slides.map((s, i) => (
          <div
            key={`${s.kind}-${s.tmdbId}`}
            role="group"
            aria-roledescription="slide"
            aria-label={`${i + 1} of ${n}: ${s.title}`}
            inert={i !== index ? true : undefined}
            className="flex w-full shrink-0 snap-start [&>*]:w-full"
          >
            <Hero
              image={imageUrl(base, 'w1280', s.backdropPath)}
              eager={i === 0}
              height="short"
              pan={moving && i === index}
            >
              <Chip onArt>Trending this week · {s.kind === 'series' ? 'series' : 'film'}</Chip>
              <HeroTitle>{s.title}</HeroTitle>
              <Chips>
                {s.year > 0 ? <Chip onArt>{s.year}</Chip> : null}
                {s.rating > 0 ? <Chip onArt>★ {s.rating.toFixed(1)}</Chip> : null}
                <Badge badge={stateBadge(s, today)} className="h-[26px] !text-[13px]" />
              </Chips>
              {s.overview ? (
                <p className="t-lead m-0 line-clamp-2 max-w-[56ch] text-text max-wide:hidden">{s.overview}</p>
              ) : null}
              <div className="flex flex-wrap items-start gap-2.5 pt-0.5">
                <TitleAction
                  item={s}
                  size="lg"
                  autoApprove={autoApprove}
                  noneLeft={noneLeft(s.kind)}
                  glass
                  v2
                />
                <TitleLink
                  kind={s.kind}
                  tmdbId={s.tmdbId}
                  aria-label={`Details: ${s.title}`}
                  className={buttonClass('onart', 'lg', 'rounded-control')}
                >
                  Details
                </TitleLink>
              </div>
            </Hero>
          </div>
        ))}
      </div>
      <CarouselControls
        titles={slides.map((s) => s.title)}
        index={index}
        go={go}
        moving={moving}
        paused={paused}
        setPaused={setPaused}
        v2
      />
    </section>
  )
}
