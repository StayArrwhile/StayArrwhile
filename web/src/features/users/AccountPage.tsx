import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { api, unwrap } from '@/api/client'
import {
  householdKeys,
  myAccountQuery,
  roleLabel,
  signInLabel,
  usePatchUser,
  usePlexPin,
  type UserNotify,
} from '@/api/household'
import { Button, StatusText, Switch } from '@/components/primitives'
import { QuotaSegments } from '@/features/requests/bits'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { PageFrame, PageHeader } from '@/features/shell/PageFrame'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { ChangePassword } from './Password'
import { NotifyChoices } from './UserPage'
import { DividedGrid } from '@/components/v2'

/** Your account: your quotas, how you're told, and your Plex link (for the watchlist). */
export function AccountPage() {
  usePageTitle('Your account')
  const qc = useQueryClient()
  const acc = useQuery(myAccountQuery)
  const patch = usePatchUser('me')
  const pin = usePlexPin('link')
  const [edited, setNotify] = useState<UserNotify | null>(null)
  const [linkErr, setLinkErr] = useState<unknown>(null)
  const notify = edited ?? acc.data?.notify ?? null
  // Once the plex.tv window approves, link the account.
  const doneFlow = pin.flow?.done ? pin.flow.id : null
  const resetPin = pin.reset
  useEffect(() => {
    if (!doneFlow) return
    resetPin()
    unwrap(api.POST('/users/me/plex/pin/{flow}', { params: { path: { flow: doneFlow } } }))
      .then(() => qc.invalidateQueries({ queryKey: householdKeys.account }))
      .catch(setLinkErr)
  }, [doneFlow, resetPin, qc])
  if (acc.error) {
    return (
      <PageFrame>
        <ErrorPanel error={acc.error} onRetry={() => void acc.refetch()} />
      </PageFrame>
    )
  }
  const u = acc.data
  if (!u || !notify) return <PageFrame>{null}</PageFrame>
  const dirty = !!edited && JSON.stringify(edited) !== JSON.stringify(u.notify)
  const plex = u.links.find((l) => l.serverKind === 'plex')
  return (
    <PageFrame>
      <PageHeader
        eyebrow={
          <StatusText tone="progress" symbol="●">
            {roleLabel(u.role)} · signs in with {signInLabel(u.authSource)}
          </StatusText>
        }
        title="Your account"
        actions={
          <Button
            variant="primary"
            disabled={!dirty}
            busy={patch.isPending}
            onClick={() => patch.mutate({ notify }, { onSuccess: () => setNotify(null) })}
          >
            {dirty ? 'Save changes' : 'Saved'}
          </Button>
        }
      />
      <InlineProblem error={patch.error} />
      <section aria-labelledby="q-h" className="flex max-w-[760px] flex-col gap-3">
        <h2 id="q-h" className="t-section m-0">
          Your asks this week
        </h2>
        <DividedGrid as="ul" rounded="md">
          {u.quotas
            .filter((q) => q.kind !== 'music')
            .map((q) => (
              <li key={q.kind} className="flex flex-col gap-1.5 bg-panel px-4 py-3">
                <span className="flex justify-between">
                  <span className="font-semibold">{q.kind === 'film' ? 'Films' : 'Series'}</span>
                  <span className="font-mono text-[13px] font-semibold text-teal">
                    {q.limit < 0 ? 'no limit' : `${q.used} of ${q.limit}`}
                  </span>
                </span>
                <QuotaSegments
                  used={q.used}
                  limit={q.limit}
                  label={q.kind === 'film' ? 'Films this week' : 'Series this week'}
                />
              </li>
            ))}
        </DividedGrid>
      </section>
      <section aria-labelledby="n-h" className="flex max-w-[760px] flex-col gap-3">
        <h2 id="n-h" className="t-section m-0">
          How you're told
        </h2>
        <NotifyChoices notify={notify} via={u.via} name="me" onChange={setNotify} />
      </section>
      <section aria-labelledby="p-h" className="flex max-w-[760px] flex-col gap-3">
        <h2 id="p-h" className="t-section m-0">
          Plex watchlist
        </h2>
        {plex ? (
          <div className="flex items-center justify-between gap-3 rounded-md border border-line bg-panel p-4">
            <span className="flex flex-col gap-1">
              <span className="font-semibold">
                Linked · {plex.displayName} · {plex.serverName}
              </span>
              <span role="status" className="text-[13px] text-text-2">
                {plex.hasToken
                  ? plex.watchlistSync
                    ? `On. Titles you add to your Plex watchlist arrive here as requests. ${plex.lastSyncNote}`
                    : 'Off. Your Plex watchlist is ignored.'
                  : 'Sign in with Plex below to let StayArrwhile read your watchlist.'}
              </span>
            </span>
            {plex.hasToken ? (
              <Switch
                checked={plex.watchlistSync}
                onCheckedChange={(v) => patch.mutate({ watchlist: { serverId: plex.serverId, on: v } })}
                label="Plex watchlist sync"
              />
            ) : null}
          </div>
        ) : (
          <p className="m-0 text-sm text-text-2">
            Link your Plex account and anything you add to your Plex watchlist is asked for here
            automatically, within your quota.
          </p>
        )}
        {!plex || !plex.hasToken ? (
          <div>
            <Button variant="secondary" busy={pin.busy} onClick={() => void pin.start()}>
              {pin.busy ? 'Waiting for plex.tv…' : 'Link Plex with plex.tv'}
            </Button>
          </div>
        ) : null}
        {pin.busy ? (
          <p role="status" className="m-0 font-mono text-xs text-text-2">
            ◐ Approve StayArrwhile in the plex.tv window. Code {pin.flow?.code ?? '…'}
          </p>
        ) : null}
        <InlineProblem error={pin.error ?? linkErr} />
      </section>
      <section aria-labelledby="pw-h" className="flex max-w-[760px] flex-col gap-3">
        <h2 id="pw-h" className="t-section m-0">
          Password
        </h2>
        {u.hasPassword ? (
          <ChangePassword />
        ) : (
          <p className="m-0 text-sm text-text-2">
            You sign in with {signInLabel(u.authSource)}, so your password is the one you use there.
          </p>
        )}
      </section>
    </PageFrame>
  )
}
