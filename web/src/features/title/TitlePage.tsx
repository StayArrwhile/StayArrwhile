import { useQuery } from '@tanstack/react-query'
import { Link, Navigate, useParams } from '@tanstack/react-router'
import { filmQuery } from '@/api/films'
import { seriesQuery } from '@/api/series'
import { titleQuery } from '@/api/titles'
import { buttonClass } from '@/components/primitives'
import { Sheet, Skeleton } from '@/components/v2'
import { parseTitleKey } from '@/features/discover/words'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { useHeroTop, useShell } from '@/features/shell/ShellContext'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { TitleView } from './TitleView'
import type { TitleKind } from './titlePaths'

/**
 * A title, loaded: its hero and page, or what to say while it loads, when
 * it can't be loaded, or when the address names nothing.
 */
function TitleBody({
  kind,
  tmdbId,
  tab,
  sheet,
}: {
  kind: TitleKind | undefined
  tmdbId: number
  tab?: string
  sheet: boolean
}) {
  const { home } = useShell()
  const q = useQuery({ ...titleQuery(kind ?? 'film', tmdbId), enabled: !!kind && tmdbId > 0 })
  const Heading = sheet ? 'h2' : 'h1'
  // Without a hero the words start under the top bar (a page) or the close button (a sheet).
  const plain = 'gut flex flex-col gap-4 pb-10 pt-[calc(var(--topbar-h)+var(--safe-top)+28px)]'
  if (!kind || tmdbId <= 0) {
    return (
      <div className={plain}>
        <Heading className="t-page m-0">Not here</Heading>
        <p className="t-body m-0 text-text-2">That address doesn't name a film or a series.</p>
        {sheet ? null : (
          <p className="m-0">
            <Link to={home} className={buttonClass('secondary', 'md', 'rounded-control')}>
              Go home
            </Link>
          </p>
        )}
      </div>
    )
  }
  if (q.isPending) {
    return (
      <div aria-busy="true">
        <Heading className="sr-only" role="status">
          Loading the title…
        </Heading>
        <Skeleton shape="hero" />
        <div className="gut pt-8">
          <Skeleton shape="text" lines={4} />
        </div>
      </div>
    )
  }
  if (q.error) {
    return (
      <div className={plain}>
        <Heading className="t-page m-0">Couldn't open this title</Heading>
        <ErrorPanel error={q.error} onRetry={() => void q.refetch()} />
      </div>
    )
  }
  return <TitleView t={q.data} tab={tab} sheet={sheet} />
}

/** The title opened over a page: a sheet (full screen on a phone). */
export function TitleSheet({
  titleKey,
  tab,
  onClose,
}: {
  titleKey: string
  tab?: string
  onClose: () => void
}) {
  const parsed = parseTitleKey(titleKey)
  const q = useQuery({
    ...titleQuery(parsed?.kind ?? 'film', parsed?.tmdbId ?? 0),
    enabled: !!parsed,
  })
  const name = !parsed ? 'Not here' : (q.data?.title ?? (q.error ? "Couldn't open this title" : 'Loading…'))
  return (
    <Sheet
      open
      onOpenChange={(o) => !o && onClose()}
      title={name}
      from="center"
      bare
      // No top bar inside a sheet: the hero starts at its top edge.
      className="bg-bg [--topbar-h:0px]"
    >
      <TitleBody kind={parsed?.kind} tmdbId={parsed?.tmdbId ?? 0} tab={tab} sheet />
    </Sheet>
  )
}

/** The same title at its own address: a page. */
export function TitlePage() {
  const p = useParams({ strict: false }) as { kind?: string; tmdbId?: string; tab?: string }
  const kind = p.kind === 'film' || p.kind === 'series' ? p.kind : undefined
  const tmdbId = /^\d{1,9}$/.test(p.tmdbId ?? '') ? Number(p.tmdbId) : 0
  const q = useQuery({ ...titleQuery(kind ?? 'film', tmdbId), enabled: !!kind && tmdbId > 0 })
  usePageTitle(q.data?.title ?? (kind === 'series' ? 'Series' : 'Film'))
  useHeroTop()
  return (
    // On a phone the action bar stands on the tab bar, not under it.
    <div className="relative max-phone:[--title-foot:calc(var(--tabbar-h)+env(safe-area-inset-bottom))]">
      <TitleBody kind={kind} tmdbId={tmdbId} tab={p.tab} sheet={false} />
    </div>
  )
}

/**
 * /films/12 and /series/7, the library's ids: the addresses a title had
 * before v0.3.2. They go on to the title's own address.
 */
export function LibraryRedirect({ kind }: { kind: TitleKind }) {
  const p = useParams({ strict: false }) as { id?: string }
  const id = /^\d{1,12}$/.test(p.id ?? '') ? Number(p.id) : 0
  const film = useQuery({ ...filmQuery(id), enabled: kind === 'film' && id > 0 })
  const series = useQuery({ ...seriesQuery(id), enabled: kind === 'series' && id > 0 })
  const q = kind === 'film' ? film : series
  if (q.data && q.data.tmdbId > 0) {
    return <Navigate to="/title/$kind/$tmdbId" params={{ kind, tmdbId: String(q.data.tmdbId) }} replace />
  }
  const plain = 'gut flex flex-col gap-4 py-10'
  if (id <= 0 || q.error || q.data) {
    return (
      <div className={plain}>
        <h1 className="t-page m-0">Couldn't open this {kind === 'film' ? 'film' : 'series'}</h1>
        {q.error ? (
          <ErrorPanel error={q.error} onRetry={() => void q.refetch()} />
        ) : (
          <p className="t-body m-0 text-text-2">That address doesn't name one in the library.</p>
        )}
      </div>
    )
  }
  return (
    <div className={plain} aria-busy="true">
      <p role="status" className="t-small m-0">
        Opening…
      </p>
    </div>
  )
}
