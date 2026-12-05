import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  inboxQuery,
  useFileFromInbox,
  useFileSureFromInbox,
  useIgnoreInInbox,
  useInboxLook,
  useUndoInboxFiling,
  type InboxItem,
} from '@/api/inbox'
import { jobQuery } from '@/api/queries'
import { Button, InboxIcon } from '@/components/primitives'
import { Page, PageHead, Pill, Section } from '@/components/v2'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { formatBytes } from '@/lib/format'
import { inboxFacts, inboxGroup, inboxLede, inboxTone, shortPath, type InboxGroup } from './inboxWords'

const GROUPS: Array<{ group: InboxGroup; title: string }> = [
  { group: 'needs', title: 'Needs you' },
  { group: 'waiting', title: 'Waiting' },
  { group: 'filed', title: 'Filed' },
]

/**
 * The music inbox (#93): unsorted music dropped into a music root's _inbox
 * is identified on MusicBrainz and filed into Artist/Album folders. Each
 * album says what it was taken for and why; filing never overwrites, keeps
 * the originals until it's recorded, and Undo puts it back.
 */
export function MusicInboxPage() {
  usePageTitle('Music inbox')
  const data = useQuery(inboxQuery)
  const look = useInboxLook()
  const fileSure = useFileSureFromInbox()
  const [jobId, setJobId] = useState(0)
  const job = useQuery(jobQuery(jobId)).data
  if (data.error)
    return (
      <Page>
        <PageHead title="Music inbox" icon={<InboxIcon size={26} />} />
        <ErrorPanel error={data.error} onRetry={() => void data.refetch()} />
      </Page>
    )
  const list = data.data
  const items = list?.items ?? []
  const mode = list?.mode ?? 'off'
  const sure = items.filter((i) => i.state === 'sure').length
  const busy = job?.status === 'queued' || job?.status === 'running'
  return (
    <Page>
      <PageHead
        title="Music inbox"
        icon={<InboxIcon size={26} />}
        lede={list ? inboxLede(list) : 'Reading the inbox…'}
        saves="Nothing is ever filed over another file, and Undo puts an album back for 30 days."
        actions={
          <span className="flex flex-wrap items-center gap-2.5">
            {mode === 'ask' && sure > 0 ? (
              <Button
                variant="primary"
                busy={fileSure.isPending}
                disabled={busy}
                onClick={() => fileSure.mutate(undefined, { onSuccess: (j) => setJobId(j.id) })}
              >
                File all sure ({sure})
              </Button>
            ) : null}
            <Button
              variant="secondary"
              busy={look.isPending}
              disabled={mode === 'off' || busy}
              onClick={() => look.mutate(undefined, { onSuccess: (j) => setJobId(j.id) })}
            >
              Look now
            </Button>
          </span>
        }
      >
        <p className="t-small m-0">
          Drop unsorted albums into the <span className="font-mono">_inbox</span> folder in your music folder.{' '}
          <Link to="/settings/media" className="text-brass underline underline-offset-2">
            Off, Ask me or Automatic: Files and naming
          </Link>
        </p>
      </PageHead>
      <InlineProblem error={look.error ?? fileSure.error} />
      <p role="status" className="t-small m-0 min-h-5">
        {busy ? <span className="text-teal">◐ {job?.message || 'Waiting to start…'}</span> : null}
        {job?.status === 'done' ? <span className="text-ok">● {job.message}</span> : null}
        {job?.status === 'failed' ? <span className="text-error-text">✕ {job.message}</span> : null}
      </p>
      {GROUPS.map(({ group, title }) => {
        const rows = items.filter((i) => inboxGroup(i, mode) === group)
        if (rows.length === 0) return null
        return (
          <Section key={group} title={title} note={rows.length === 1 ? '1 album' : `${rows.length} albums`}>
            <ul className="m-0 flex list-none flex-col gap-3 p-0">
              {rows.map((it) => (
                <li key={it.id}>
                  <InboxRow item={it} onJob={setJobId} />
                </li>
              ))}
            </ul>
          </Section>
        )
      })}
      <IgnoredList items={items.filter((i) => i.state === 'ignored')} />
    </Page>
  )
}

function InboxRow({ item, onJob }: { item: InboxItem; onJob: (id: number) => void }) {
  const file = useFileFromInbox()
  const ignore = useIgnoreInInbox()
  const undo = useUndoInboxFiling()
  const t = inboxTone(item.state)
  const plan = item.plan
  const canFile = item.state === 'sure' || item.state === 'unsure'
  return (
    <article
      aria-labelledby={`inbox-${item.id}`}
      className="flex min-w-0 flex-col gap-2 rounded-card border border-line bg-panel p-4"
    >
      <h3 id={`inbox-${item.id}`} className="m-0 text-base font-semibold [overflow-wrap:anywhere]">
        {item.name}
      </h3>
      <p className="m-0 font-mono text-xs text-text-2 [overflow-wrap:anywhere]">{item.path}</p>
      <p className="t-small m-0">{inboxFacts(item, formatBytes)}</p>
      <div className="flex flex-wrap items-center gap-2">
        <Pill tone={t.tone}>{t.words}</Pill>
        <span className="t-small">{item.note}</span>
      </div>
      {item.state === 'unsure' && item.guesses.length > 0 ? (
        <ul className="m-0 flex list-none flex-col gap-2 p-0" aria-label={`What ${item.name} may be`}>
          {item.guesses.map((g, i) => (
            <li key={`${g.groupMbid}-${g.artistMbid}`} className="flex flex-wrap items-center gap-2.5">
              <span className="min-w-0 flex-1 text-sm">{g.why}</span>
              <Button
                variant="secondary"
                size="sm"
                busy={file.isPending}
                onClick={() => file.mutate({ id: item.id, pick: i }, { onSuccess: (j) => onJob(j.id) })}
              >
                File as this
                <span className="sr-only">
                  : {g.album}, {g.artist}
                </span>
              </Button>
            </li>
          ))}
        </ul>
      ) : null}
      {plan && plan.moves.length > 0 && item.state !== 'filed' ? (
        <details className="text-sm">
          <summary className="cursor-pointer font-semibold">
            Where the files go ({plan.moves.length}
            {plan.complete ? '' : ` of ${plan.tracks} tracks`})
          </summary>
          <p className="t-small m-0 mt-2 font-mono [overflow-wrap:anywhere]">{plan.artistFolder}</p>
          <ul className="m-0 mt-1 flex list-none flex-col gap-1 p-0 font-mono text-xs [overflow-wrap:anywhere]">
            {plan.moves.map((m) => (
              <li key={m.from}>{shortPath(m.to)}</li>
            ))}
          </ul>
          {plan.problems.length > 0 ? <p className="t-small m-0 mt-2">▲ {plan.problems.join(' ')}</p> : null}
        </details>
      ) : null}
      <div className="flex flex-wrap items-center gap-2.5">
        {item.state === 'sure' ? (
          <Button
            variant="primary"
            busy={file.isPending}
            aria-label={`File it (${item.name})`}
            onClick={() => file.mutate({ id: item.id }, { onSuccess: (j) => onJob(j.id) })}
          >
            File it
          </Button>
        ) : null}
        {item.state === 'filed' ? (
          <Button
            variant="secondary"
            busy={undo.isPending}
            aria-label={`Undo (${item.name})`}
            onClick={() => undo.mutate(item.id)}
          >
            Undo
          </Button>
        ) : null}
        {canFile || item.state === 'unknown' || item.state === 'had' || item.state === 'failed' ? (
          <Button
            variant="quiet"
            busy={ignore.isPending}
            aria-label={`Ignore ${item.name}`}
            onClick={() => ignore.mutate({ id: item.id, ignore: true })}
          >
            Ignore
          </Button>
        ) : null}
      </div>
      {undo.data ? (
        <p role="status" className="t-small m-0">
          ● {undo.data.summary}
        </p>
      ) : null}
      <InlineProblem error={file.error ?? ignore.error ?? undo.error} />
    </article>
  )
}

function IgnoredList({ items }: { items: InboxItem[] }) {
  const ignore = useIgnoreInInbox()
  if (items.length === 0) return null
  return (
    <details className="rounded-card border border-line p-4">
      <summary className="cursor-pointer text-sm font-semibold">Ignored ({items.length})</summary>
      <ul className="m-0 mt-3 flex list-none flex-col gap-2 p-0">
        {items.map((it) => (
          <li key={it.id} className="flex flex-wrap items-center justify-between gap-2">
            <span className="min-w-0 text-sm [overflow-wrap:anywhere]">
              {it.name} <span className="font-mono text-xs text-text-2">{it.path}</span>
            </span>
            <Button
              variant="secondary"
              size="sm"
              busy={ignore.isPending}
              onClick={() => ignore.mutate({ id: it.id, ignore: false })}
            >
              Bring back<span className="sr-only"> {it.name}</span>
            </Button>
          </li>
        ))}
      </ul>
      <InlineProblem error={ignore.error} />
    </details>
  )
}
