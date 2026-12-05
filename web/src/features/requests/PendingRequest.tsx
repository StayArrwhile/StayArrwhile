import { Popover } from 'radix-ui'
import { useState } from 'react'
import { urlBase } from '@/api/client'
import { imageUrl } from '@/api/films'
import { useDecideRequest, type HouseholdUser, type MediaRequest } from '@/api/household'
import { Button, buttonClass } from '@/components/primitives'
import { Pill, RequestCard, SplitButton } from '@/components/v2'
import { AddDialog } from '@/features/add/AddDialog'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { useShell } from '@/features/shell/ShellContext'
import { formatWhen } from '@/lib/format'
import { kindWord } from './words'

/** "2 of 5 films this week", "No limit", or nothing when not known. */
export function allowanceWords(r: MediaRequest, asker?: HouseholdUser): string {
  if (!asker) return ''
  if (asker.role === 'owner' || asker.role === 'admin') return 'No limit'
  const q = asker.quotas.find((x) => x.kind === r.kind)
  if (!q || q.limit < 0) return 'No limit'
  const what = r.kind === 'series' ? 'series' : 'films'
  return `${q.used} of ${q.limit} ${what} ${q.periodDays === 7 ? 'this week' : `in ${q.periodDays} days`}`
}

/**
 * A request waiting for a yes (v0.3.3), on Home's Needs you and on
 * Requests: the poster, who asked and when, their allowance and the profile
 * it would use, in words; then Approve | ▾ and Decline. One click approves
 * with that profile; the arrow opens "Approve with…" (the Add dialog, with
 * the folder and a note); Decline asks for an optional reason. Undo stays
 * in reach once it is decided.
 */
export function PendingRequest({
  r,
  asker,
  onDecided,
}: {
  r: MediaRequest
  asker?: HouseholdUser
  onDecided?: () => void
}) {
  const { now, summary } = useShell()
  const tz = summary?.timeZone ?? 'UTC'
  const decide = useDecideRequest()
  const [done, setDone] = useState<MediaRequest | null>(null)
  const [approveWith, setApproveWith] = useState(false)
  const [declining, setDeclining] = useState(false)
  const [reason, setReason] = useState('')
  const profile = r.profileName || asker?.profiles[0]?.name || ''
  const settled = (v: MediaRequest) => {
    setDone(v)
    onDecided?.()
  }
  // The page keeps the card from the click on (v0.3.3): the list it came
  // from may refresh without it before the answer arrives.
  const approve = () => {
    onDecided?.()
    decide.mutate(
      { id: r.id, action: 'approve', profileId: r.profileId ?? undefined },
      { onSuccess: settled },
    )
  }
  const decline = () => {
    onDecided?.()
    decide.mutate(
      { id: r.id, action: 'decline', note: reason.trim() || undefined },
      { onSuccess: (v) => (setDeclining(false), settled(v)) },
    )
  }
  const decided = !!done && done.status !== 'pending'
  const allowance = allowanceWords(r, asker)
  const facts = [
    kindWord(r.kind),
    r.year ? String(r.year) : '',
    r.seasons.length ? `season ${r.seasons.join(', ')}` : '',
    r.certification,
  ]
    .filter(Boolean)
    .join(' · ')
  const who = (
    <>
      Asked by {r.user.name}
      {r.votes.length ? ` and ${r.votes.length} more` : ''} · {formatWhen(r.createdAt, now, tz)}
    </>
  )
  return (
    <RequestCard
      title={r.title}
      facts={facts}
      who={who}
      image={imageUrl(urlBase(), 'w185', r.posterPath)}
      status={
        decided ? (
          <span role="status" className="flex flex-wrap items-center gap-2">
            {done!.status === 'declined' ? (
              <Pill tone="error">Declined</Pill>
            ) : (
              <Pill tone="progress">Approved · looking for it now</Pill>
            )}
          </span>
        ) : (
          [allowance, profile ? `With ${profile}` : ''].filter(Boolean).join(' · ')
        )
      }
      actions={
        decided ? (
          <>
            <span className="t-small">
              {done!.status === 'declined'
                ? 'Changed your mind? Undo puts it back in the queue.'
                : 'Changed your mind? Undo returns it to waiting.'}
            </span>
            <Button
              variant="secondary"
              size="sm"
              busy={decide.isPending}
              onClick={() => decide.mutate({ id: r.id, action: 'undo' }, { onSuccess: () => setDone(null) })}
            >
              Undo
            </Button>
            <InlineProblem error={decide.error} />
          </>
        ) : (
          <>
            {r.kind === 'film' || r.kind === 'series' ? (
              <SplitButton
                label={`Approve: ${r.title}`}
                moreLabel={`Approve ${r.title} with…`}
                busy={decide.isPending && decide.variables?.action === 'approve'}
                onClick={approve}
                onMore={() => setApproveWith(true)}
              >
                Approve
              </SplitButton>
            ) : (
              <Button
                variant="primary"
                aria-label={`Approve: ${r.title}`}
                busy={decide.isPending && decide.variables?.action === 'approve'}
                onClick={approve}
              >
                Approve
              </Button>
            )}
            <Popover.Root open={declining} onOpenChange={setDeclining}>
              <Popover.Trigger asChild>
                <button
                  type="button"
                  aria-label={`Decline: ${r.title}`}
                  className={buttonClass('secondary', 'md')}
                >
                  Decline
                </button>
              </Popover.Trigger>
              <Popover.Portal>
                <Popover.Content
                  align="start"
                  sideOffset={6}
                  className="settle z-50 flex w-[min(340px,90vw)] flex-col gap-2.5 rounded-card border border-line-strong bg-raised p-4 shadow-lift"
                >
                  <label htmlFor={`decline-${r.id}`} className="text-[15px] font-semibold">
                    Reason (optional)
                  </label>
                  <input
                    id={`decline-${r.id}`}
                    value={reason}
                    maxLength={500}
                    onChange={(e) => setReason(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault()
                        decline()
                      }
                    }}
                    className="h-11 w-full rounded-control border border-line-strong bg-panel px-3 text-[15px] text-text"
                  />
                  <span className="t-small">{r.user.name} sees it, and gets the allowance back.</span>
                  <span className="flex flex-wrap justify-end gap-2">
                    <Popover.Close className={buttonClass('quiet', 'sm')}>Cancel</Popover.Close>
                    <Button
                      variant="danger"
                      size="sm"
                      busy={decide.isPending && decide.variables?.action === 'decline'}
                      onClick={decline}
                    >
                      Decline {r.title}
                    </Button>
                  </span>
                </Popover.Content>
              </Popover.Portal>
            </Popover.Root>
            <InlineProblem error={decide.error} />
            {approveWith && (r.kind === 'film' || r.kind === 'series') ? (
              <AddDialog
                target={{
                  kind: r.kind,
                  tmdbId: r.tmdbId,
                  title: r.title,
                  year: r.year,
                  posterPath: r.posterPath,
                }}
                open
                onOpenChange={setApproveWith}
                approve={{ requestId: r.id, by: r.user.name, profileId: r.profileId ?? undefined }}
                onDone={(v) => v && settled(v)}
              />
            ) : null}
          </>
        )
      }
    />
  )
}
