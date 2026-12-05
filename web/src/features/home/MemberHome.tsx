import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { urlBase } from '@/api/client'
import { discoverIndexQuery } from '@/api/discover'
import { imageUrl } from '@/api/films'
import { homeQuery, type HomeHero as Hero_ } from '@/api/library'
import { buttonClass } from '@/components/primitives'
import { Badge, Chip, Chips, Hero, HeroTitle, Lede, Row, Skeleton, Steps } from '@/components/v2'
import { DiscoverRow } from '@/features/discover/DiscoverRow'
import { parseTitlePath, TitleLink } from '@/features/discover/TitleLink'
import { runtimeWords } from '@/features/discover/words'
import { BrowseProvider } from '@/features/library/Browse'
import { FlightView } from '@/features/flight/Flight'
import { CardRail, HrefLink } from '@/features/library/LibraryRows'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { PlayButton } from '@/features/shell/PlayButton'
import { useHeroTop, useShell } from '@/features/shell/ShellContext'
import { PhoneSearch } from '@/features/shell/PhoneSearch'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { useMotionAllowed } from '@/lib/useMotionAllowed'

/**
 * Home for the household (F25 decision 4, v0.3.0). Everyone lands on Home,
 * and a member's is their own: the newest thing they can watch, Ready for
 * you, Your requests, New in the library (with a library page), then
 * Discover's rows (with Discover).
 *
 * It replaces the Overview's viewer mode. None of the owner's Home is
 * here (Needs you, the harbour board, the instruments, other people's
 * requests), and it can't be: the server builds this page's answer apart
 * from the owner's (GET /home). The owner's "View as the household" switch
 * shows this same page from the same answer.
 */
export function MemberHome({ asOwner, onBack }: { asOwner?: boolean; onBack?: () => void }) {
  usePageTitle('Home')
  const { me, canSee } = useShell()
  const home = useQuery(homeQuery)
  const hero = home.data?.hero
  useHeroTop(home.isPending || !!hero)
  const d = home.data
  const waiting = d?.requests.length ?? 0
  const nothing = !!d && !hero && d.ready.length === 0 && d.requests.length === 0 && d.recent.length === 0
  return (
    <BrowseProvider>
      <h1 className="sr-only">Home</h1>
      {home.isPending ? <Skeleton shape="hero" /> : hero ? <HomeHero hero={hero} /> : null}
      <div className="flex flex-col gap-[var(--row-gap)] pb-14 pt-5">
        <div className="gut phone:hidden">
          <PhoneSearch />
        </div>
        {asOwner ? (
          <div className="gut">
            <p
              role="status"
              className="m-0 flex flex-wrap items-center gap-x-4 gap-y-2 rounded-card border border-line-strong bg-panel px-4 py-3 text-[15px]"
            >
              <span className="min-w-0 flex-1">
                <span aria-hidden="true" className="text-brass">
                  ◆{' '}
                </span>
                This is Home as the household sees it, with your own requests.
              </span>
              <button
                type="button"
                onClick={onBack}
                className={buttonClass('secondary', 'sm', 'rounded-control')}
              >
                Back to your Home
              </button>
            </p>
          </div>
        ) : null}
        {home.error ? (
          <div className="gut">
            <ErrorPanel error={home.error} onRetry={() => void home.refetch()} />
          </div>
        ) : null}
        {nothing ? (
          <div className="gut flex flex-col items-start gap-3">
            <p className="t-section m-0">Hello, {me.displayName}</p>
            <Lede>
              Nothing new to watch yet.
              {canSee('discover')
                ? ' Find something on Discover and ask for it; it shows up here when it arrives.'
                : ''}
            </Lede>
            {canSee('discover') ? (
              <Link to="/discover" className={buttonClass('primary', 'md', 'rounded-control')}>
                Open Discover
              </Link>
            ) : null}
          </div>
        ) : null}
        {d && d.ready.length > 0 ? (
          <Row title="Ready for you">
            <CardRail label="Ready for you" cards={d.ready} shape="poster" />
          </Row>
        ) : null}
        {d && d.requests.length > 0 ? (
          <Row
            title="Your requests"
            note={`${waiting} on ${waiting === 1 ? 'its' : 'their'} way`}
            more={
              canSee('requests') ? (
                <Link to="/requests" className="tap text-text-2 no-underline hover:text-text">
                  All your requests <span aria-hidden="true">›</span>
                </Link>
              ) : undefined
            }
          >
            {/* v0.3.3: the same flight cards, with their steps, as Requests shows. */}
            <ul
              aria-label="Your requests"
              className="m-0 grid list-none grid-cols-1 gap-3 p-0 tablet:grid-cols-2 bar:grid-cols-3"
            >
              {d.flights.map((f) => (
                <li key={f.requestId ?? `${f.kind}-${f.id}`} className="min-w-0">
                  <FlightView flight={f} size="compact">
                    {f.step ? <Steps step={f.step} title={f.title} /> : null}
                  </FlightView>
                </li>
              ))}
            </ul>
          </Row>
        ) : null}
        {d && d.recent.length > 0 ? (
          <Row title="New in the library">
            <CardRail label="New in the library" cards={d.recent} shape="poster" />
          </Row>
        ) : null}
        {!d && !home.error ? (
          <div className="gut" aria-busy="true">
            <span className="sr-only" role="status">
              Loading Home…
            </span>
            <Skeleton shape="row" />
          </div>
        ) : null}
        {canSee('discover') ? <FromDiscover /> : null}
      </div>
    </BrowseProvider>
  )
}

/** The first rows of Discover, under the viewer's own rows. */
function FromDiscover() {
  const idx = useQuery(discoverIndexQuery('all'))
  // No TMDB key, or TMDB is down: Discover says why on its own page.
  if (!idx.data) return null
  return (
    <>
      {idx.data.rows.slice(0, 3).map((r, i) => (
        <DiscoverRow
          key={r.id}
          id={r.id}
          title={r.title}
          eager={i === 0}
          more={
            i === 0 ? (
              <Link to="/discover" className="tap text-text-2 no-underline hover:text-text">
                More on Discover <span aria-hidden="true">›</span>
              </Link>
            ) : undefined
          }
        />
      ))}
    </>
  )
}

function HomeHero({ hero }: { hero: Hero_ }) {
  const base = urlBase()
  const moving = useMotionAllowed()
  const title = parseTitlePath(hero.href)
  const details = buttonClass('onart', 'lg', 'rounded-control')
  return (
    <section aria-label={hero.reason === 'yours' ? 'Ready for you' : 'New to watch'}>
      <Hero image={imageUrl(base, 'w1280', hero.backdropPath)} eager height="short" pan={moving}>
        <Badge
          badge={
            hero.reason === 'yours'
              ? { tone: 'ok', text: 'Ready · you asked for this' }
              : { tone: 'ok', text: 'New in the library' }
          }
          className="h-[26px] !text-[13px]"
        />
        <HeroTitle>{hero.title}</HeroTitle>
        <Chips>
          {hero.year > 0 ? <Chip onArt>{hero.year}</Chip> : null}
          {hero.certification ? <Chip onArt>{hero.certification}</Chip> : null}
          {hero.runtime > 0 ? <Chip onArt>{runtimeWords(hero.runtime)}</Chip> : null}
          {hero.rating > 0 ? <Chip onArt>★ {hero.rating.toFixed(1)}</Chip> : null}
        </Chips>
        {hero.overview ? (
          <p className="t-lead m-0 line-clamp-2 max-w-[56ch] text-text max-wide:hidden">{hero.overview}</p>
        ) : null}
        <div className="flex flex-wrap items-start gap-2.5 pt-0.5">
          <PlayButton kind={hero.kind} id={hero.id} className="rounded-control" />
          {title ? (
            <TitleLink
              kind={title.kind}
              tmdbId={title.tmdbId}
              aria-label={`Details: ${hero.title}`}
              className={details}
            >
              Details
            </TitleLink>
          ) : hero.href ? (
            <HrefLink href={hero.href} aria-label={`Details: ${hero.title}`} className={details}>
              Details
            </HrefLink>
          ) : null}
        </div>
      </Hero>
    </section>
  )
}
