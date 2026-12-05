import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { bannerQuery, type BannerSlide } from '@/api/banner'
import { urlBase } from '@/api/client'
import { imageUrl } from '@/api/films'
import { buttonClass } from '@/components/primitives'
import { Badge, Chip, Chips, Hero, HeroTitle } from '@/components/v2'
import { PlayButton } from '@/features/shell/PlayButton'
import { useShell } from '@/features/shell/ShellContext'
import { useIsPhone } from '@/features/shell/useIsPhone'
import { qualityWords } from '@/lib/qualityWords'
import { ago } from './bannerWords'
import { useCarousel } from './carousel'
import { CarouselControls } from './CarouselControls'

/**
 * Whether a library page has a banner to show: the top bar is then clear
 * over it. Never on a phone (below 640 px), where the page opens on the
 * Films | Series | Music switch, the sentence and the first row.
 */
export function useBanner(kind: 'film' | 'series'): boolean {
  const phone = useIsPhone()
  const q = useQuery({ ...bannerQuery(kind), enabled: !phone })
  return !phone && (q.data?.length ?? 0) > 0
}

/**
 * F1, on the version 2 Hero since v0.3.0: the banner on Films and Series,
 * showing the latest arrivals (then the newest in the library) over their
 * backdrops. Shorter than it was, so the first row shows under it.
 * - It rotates; hover, focus and Pause hold it, and under reduced motion
 *   it stays still.
 * - From 640 px up only: a phone's screen goes to the rows.
 * - ‹ ›, the arrow keys and a swipe move between slides.
 */
export function CinematicBanner({ kind }: { kind: 'film' | 'series' }) {
  const phone = useIsPhone()
  const q = useQuery({ ...bannerQuery(kind), enabled: !phone })
  const slides = q.data ?? []
  if (phone || slides.length === 0) return null
  return <Banner kind={kind} slides={slides} />
}

function Banner({ kind, slides }: { kind: 'film' | 'series'; slides: BannerSlide[] }) {
  const base = urlBase()
  const { now } = useShell()
  const { track, index, go, onScroll, auto, moving, paused, setPaused, hold } = useCarousel(slides.length)
  const n = slides.length
  return (
    // The WAI-ARIA carousel pattern: hover or focus holds the rotation, and
    // the arrow keys move between slides while focus is inside.
    <section
      aria-roledescription="carousel"
      aria-label={kind === 'film' ? 'Latest films' : 'Latest series'}
      className="relative overflow-hidden"
      {...hold}
    >
      <div
        ref={track}
        onScroll={onScroll}
        aria-live={auto ? 'off' : 'polite'}
        className="rail-scroll flex snap-x snap-mandatory overflow-x-auto"
      >
        {slides.map((s, i) => {
          const when = ago(s.addedAt, now)
          return (
            <div
              key={`${s.kind}-${s.id}`}
              role="group"
              aria-roledescription="slide"
              aria-label={`${i + 1} of ${n}: ${s.title}`}
              inert={i !== index ? true : undefined}
              className="flex w-full shrink-0 snap-start [&>*]:w-full"
            >
              <Hero
                image={imageUrl(base, 'w1280', s.backdropPath)}
                eager={i === 0}
                height="banner"
                pan={moving && i === index}
              >
                <Badge
                  badge={
                    s.reason === 'imported'
                      ? { tone: 'ok', text: when ? `Docked ${when}` : 'Docked' }
                      : { tone: 'idle', text: 'New in the library' }
                  }
                  className="h-[26px] !text-[13px]"
                />
                <HeroTitle>{s.title}</HeroTitle>
                <Chips>
                  {s.subtitle ? <Chip onArt>{s.subtitle}</Chip> : null}
                  {s.quality ? <Chip onArt>{qualityWords(s.quality)}</Chip> : null}
                </Chips>
                <div className="flex flex-wrap gap-2.5 pt-0.5">
                  {s.playable ? <PlayButton kind={s.kind} id={s.id} className="rounded-control" /> : null}
                  <Link
                    to={s.href}
                    aria-label={`Details: ${s.title}`}
                    className={buttonClass('onart', 'lg', 'rounded-control')}
                  >
                    Details
                  </Link>
                </div>
              </Hero>
            </div>
          )
        })}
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
