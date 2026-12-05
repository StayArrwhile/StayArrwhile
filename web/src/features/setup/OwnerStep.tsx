import { useState, type FormEvent, type RefObject } from 'react'
import { ApiError } from '@/api/client'
import { useCreateOwner } from '@/api/queries'
import { Logo, Tagline, Wordmark } from '@/components/primitives'
import { TextBox } from '@/components/v2'
import { InlineProblem } from '@/features/shell/ErrorPanel'

export const ownerFormId = 'owner-form'

const promises = [
  { k: 'It manages, it does not play.', v: '“Play” hands off to Jellyfin or Plex.' },
  { k: 'It replaces six apps.', v: 'Radarr, Sonarr, Lidarr, Prowlarr, Bazarr and Seerr in one place.' },
  { k: 'It works with what you have.', v: 'Jellyfin and Plex are both first-class. Connect one or several.' },
  { k: 'It stays on your network.', v: 'Only indexer searches and metadata lookups leave the homelab.' },
]

/** Step 1: welcome and the owner account. */
export function OwnerStep({
  headingRef,
  ownerDone,
  onDone,
}: {
  headingRef: RefObject<HTMLHeadingElement | null>
  ownerDone: boolean
  onDone: () => void
}) {
  const create = useCreateOwner()
  const [form, setForm] = useState({
    displayName: '',
    username: 'owner',
    email: '',
    password: '',
    repeat: '',
  })
  const [mismatch, setMismatch] = useState(false)
  const err = create.error instanceof ApiError ? create.error : null
  const set = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setForm({ ...form, [k]: e.target.value })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (form.password !== form.repeat) {
      setMismatch(true)
      return
    }
    setMismatch(false)
    create.mutate(
      {
        displayName: form.displayName,
        username: form.username,
        email: form.email || undefined,
        password: form.password,
      },
      { onSuccess: onDone },
    )
  }

  // Item 98: the calm centre, as sign-in. The stacked lockup with the
  // tagline over one column on flat ink: no sun, no hills, no glass.
  return (
    <div className="flex w-full max-w-[400px] flex-col items-center gap-7">
      <span className="text-sm font-semibold text-teal">Step 1 of 6 · Welcome</span>
      {/* F28: the stacked lockup; the heading is the name, read as "StayArrwhile". */}
      <div className="-mt-2 flex flex-col items-center">
        <Logo height={64} />
        <h1
          id="step-h"
          ref={headingRef}
          tabIndex={-1}
          data-programmatic-focus=""
          className="m-0 leading-none"
          style={{ marginTop: -2 }}
        >
          <Wordmark size={38} />
        </h1>
        <Tagline size={38} />
      </div>
      <p className="t-body m-0 text-center text-text-2">
        One station for films, series and music. It finds, grabs, renames and files everything, then hands
        playback to your media server. Setup takes about five minutes.
      </p>

      {ownerDone ? (
        <div className="flex w-full flex-col gap-2 text-center">
          <p className="m-0 text-[15px]" role="status">
            <span aria-hidden="true" className="text-ok">
              ●{' '}
            </span>
            The owner account is set up and you are signed in.
          </p>
          <p className="t-small m-0">
            Continue to the next step. You can change the password later in Account.
          </p>
        </div>
      ) : (
        <form
          id={ownerFormId}
          onSubmit={submit}
          aria-label="Owner account"
          noValidate
          className="flex w-full flex-col gap-4"
        >
          <TextBox
            label="Display name"
            autoComplete="name"
            value={form.displayName}
            onChange={set('displayName')}
            error={err?.field('displayName')}
            required
          />
          <TextBox
            label="Username"
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            value={form.username}
            onChange={set('username')}
            error={err?.field('username')}
            required
          />
          <TextBox
            label="Email for alerts (optional)"
            type="email"
            autoComplete="email"
            value={form.email}
            onChange={set('email')}
            error={err?.field('email')}
          />
          <TextBox
            label="Password"
            type="password"
            autoComplete="new-password"
            help="12 characters or more. A few unrelated words work well."
            value={form.password}
            onChange={set('password')}
            error={err?.field('password')}
            required
            minLength={12}
          />
          <TextBox
            label="Repeat password"
            type="password"
            autoComplete="new-password"
            value={form.repeat}
            onChange={set('repeat')}
            error={mismatch ? 'The two passwords don’t match.' : undefined}
            required
          />
          <p className="t-small m-0">
            This account is kept on this machine. Connect Jellyfin or Plex in the next step, and the household
            can then sign in with theirs.
          </p>
          {err && !err.problem.fields?.length ? <InlineProblem error={err} /> : null}
          {create.isPending ? (
            <p role="status" className="t-small m-0">
              <span aria-hidden="true" className="text-teal">
                ◐{' '}
              </span>
              Creating the owner account…
            </p>
          ) : null}
        </form>
      )}

      <ul aria-label="What it promises" className="m-0 flex w-full list-none flex-col gap-2 p-0">
        {promises.map((p) => (
          <li key={p.k} className="t-small">
            <span className="font-semibold text-text">{p.k}</span> {p.v}
          </li>
        ))}
      </ul>
    </div>
  )
}
