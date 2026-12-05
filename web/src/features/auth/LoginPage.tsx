import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { api, ApiError, unwrap } from '@/api/client'
import { signInMethodsQuery, usePlexPin } from '@/api/household'
import { keys, useLogin } from '@/api/queries'
import { BrandLockup, Button } from '@/components/primitives'
import { TextBox } from '@/components/v2'
import { householdLine } from './signInWords'

const route = getRouteApi('/login')

/**
 * The calm centre (field notes item 98, concept A, chosen by the owner):
 * flat ink, nothing behind it, the stacked lockup with the tagline, and a
 * column of about 360 px under it. Sign-in, the signed-out and session-ended
 * states use it; setup's welcome has the same lockup over its form.
 */
export function CalmCentre({ children, label }: { children: ReactNode; label: string }) {
  return (
    <main
      aria-label={label}
      className="flex min-h-screen flex-col items-center bg-bg px-4 pb-16 pt-[max(48px,10vh)] text-text"
    >
      <div className="flex w-full max-w-[360px] flex-col items-center gap-8">
        <BrandLockup tagline size={34} />
        {children}
      </div>
    </main>
  )
}

/**
 * Sign in with a StayArrwhile account, a Jellyfin account (username and
 * password, checked by the Jellyfin server) or a Plex account (plex.tv PIN
 * in a new window). A button for a media server shows only once one that
 * lets the household sign in is connected.
 */
export function LoginPage() {
  const { next, reason } = route.useSearch()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const login = useLogin()
  const methods = useQuery(signInMethodsQuery)
  const [via, setVia] = useState<'local' | 'jellyfin'>('local')
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const pin = usePlexPin('signin')
  const done = () => void navigate({ to: next ?? '/', replace: true })
  const jellyfin = useMutation({
    mutationFn: () => unwrap(api.POST('/auth/jellyfin', { body: { username, password } })),
    onSuccess: (me) => {
      qc.setQueryData(keys.me, me)
      done()
    },
  })
  const finishPlex = useMutation({
    mutationFn: (flow: string) =>
      unwrap(api.POST('/auth/plex/pin/{flow}/finish', { params: { path: { flow } } })),
    onSuccess: (me) => {
      qc.setQueryData(keys.me, me)
      done()
    },
  })

  useEffect(() => {
    document.title = 'Sign in · StayArrwhile'
  }, [])
  // Each approved Plex flow is finished once: a new try after a failed one
  // is a new flow, so it is finished too (137 W1-6).
  useEffect(() => {
    if (pin.flow?.done && !finishPlex.isPending && finishPlex.variables !== pin.flow.id)
      finishPlex.mutate(pin.flow.id)
  }, [pin.flow, finishPlex])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (via === 'jellyfin') jellyfin.mutate()
    else login.mutate({ username, password }, { onSuccess: done })
  }
  const active = via === 'jellyfin' ? jellyfin : login
  // A failed finish speaks for its own flow only, not for the next try.
  const plexErr = finishPlex.variables === pin.flow?.id ? finishPlex.error : null
  const err = [active.error, plexErr, pin.error].find((x) => x instanceof ApiError) as ApiError | undefined
  const m = methods.data
  const servers = { jellyfin: !!m?.jellyfin, plex: !!m?.plex }
  // An outline button per connected server; the brass one is Sign in.
  const outline =
    'inline-flex min-h-12 w-full items-center justify-center gap-2 rounded-control border border-line-strong bg-transparent px-[22px] font-sans text-[15px] font-semibold text-text transition-colors hover:border-text-2 hover:bg-panel-active'

  return (
    <CalmCentre label="Sign in">
      {/* The lockup is the visible welcome; the heading is for screen readers. */}
      <h1 className="sr-only">Sign in</h1>
      {reason ? (
        <p role="status" data-signin-reason={reason} className="t-small m-0 -mt-3 text-center">
          <span aria-hidden="true">○ </span>
          {reason === 'expired'
            ? 'Your session ended, so you were signed out. Sign in to carry on where you were.'
            : 'You’re signed out.'}
        </p>
      ) : null}
      <form onSubmit={submit} aria-label="Sign in" className="flex w-full flex-col gap-4">
        {via === 'jellyfin' ? (
          <p className="t-small m-0" data-signin-via="jellyfin">
            With the Jellyfin account you watch with.
          </p>
        ) : null}
        <TextBox
          label={via === 'jellyfin' ? 'Jellyfin username' : 'Username'}
          name="username"
          autoComplete="username"
          autoCapitalize="none"
          spellCheck={false}
          required
          value={username}
          onChange={(e) => setUsername(e.target.value)}
        />
        <TextBox
          label={via === 'jellyfin' ? 'Jellyfin password' : 'Password'}
          name="password"
          type="password"
          autoComplete="current-password"
          required
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
        {err ? (
          <div
            role="alert"
            className="flex flex-col gap-1 rounded-control border border-error-edge bg-panel p-3 text-[13px] leading-normal"
          >
            <span className="font-semibold text-error-text">
              <span aria-hidden="true">✕ </span>
              {err.problem.title}
            </span>
            <span>{err.problem.detail}</span>
            {err.problem.fix ? <span className="text-text-2">{err.problem.fix}</span> : null}
          </div>
        ) : null}
        <Button
          type="submit"
          variant="primary"
          size="lg"
          busy={active.isPending}
          className="w-full rounded-control"
        >
          {active.isPending ? 'Signing in…' : via === 'jellyfin' ? 'Sign in with Jellyfin' : 'Sign in'}
        </Button>
        {servers.plex || servers.jellyfin ? (
          <div className="flex flex-col gap-2.5" data-signin-servers="">
            {servers.plex ? (
              <button
                type="button"
                className={outline}
                aria-busy={pin.busy || finishPlex.isPending || undefined}
                onClick={() => void pin.start()}
              >
                {pin.busy ? 'Waiting for plex.tv…' : 'Continue with Plex'}
              </button>
            ) : null}
            {servers.jellyfin ? (
              <button
                type="button"
                className={outline}
                aria-pressed={via === 'jellyfin'}
                onClick={() => setVia(via === 'jellyfin' ? 'local' : 'jellyfin')}
              >
                {via === 'jellyfin' ? 'Use a StayArrwhile account' : 'Continue with Jellyfin'}
              </button>
            ) : null}
            {pin.busy ? (
              <p role="status" className="t-small m-0">
                <span aria-hidden="true">◐ </span>
                Approve StayArrwhile in the plex.tv window (code {pin.flow?.code ?? '…'}).
              </p>
            ) : null}
          </div>
        ) : null}
      </form>
      <div className="flex flex-col items-center gap-1.5 text-center">
        <p className="t-small m-0 [text-wrap:balance]" data-signin-household="">
          {householdLine(servers)}
        </p>
        <p className="t-small m-0 [text-wrap:balance]">Forgot your password? Ask the owner to reset it.</p>
      </div>
    </CalmCentre>
  )
}
