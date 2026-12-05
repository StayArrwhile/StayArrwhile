import { useMutation } from '@tanstack/react-query'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { api, ApiError, unwrap } from '@/api/client'
import { Button, TextField } from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'

const lengthHelp = 'At least 12 characters. A few unrelated words work well.'

/** Your account's password (field notes item 130): the current one, then the new one. */
export function ChangePassword() {
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const change = useMutation({
    mutationFn: () =>
      unwrap(api.POST('/auth/password', { body: { currentPassword: current, newPassword: next } })),
    onSuccess: () => {
      setCurrent('')
      setNext('')
    },
  })
  const err = change.error instanceof ApiError ? change.error : null
  const fieldErr = err?.field('currentPassword') ?? err?.field('newPassword')
  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!change.isPending) change.mutate()
  }
  return (
    <form onSubmit={onSubmit} className="flex flex-col gap-3" aria-label="Change your password">
      <div className="grid gap-3 md:grid-cols-2">
        <TextField
          label="Current password"
          type="password"
          autoComplete="current-password"
          required
          value={current}
          onChange={(e) => {
            change.reset()
            setCurrent(e.target.value)
          }}
          error={err?.field('currentPassword')}
        />
        <TextField
          label="New password"
          type="password"
          autoComplete="new-password"
          required
          value={next}
          onChange={(e) => {
            change.reset()
            setNext(e.target.value)
          }}
          help={lengthHelp}
          error={err?.field('newPassword')}
        />
      </div>
      <div className="flex flex-wrap items-center gap-3">
        <Button type="submit" variant="secondary" busy={change.isPending}>
          Change password
        </Button>
        <span role="status" className="text-[13px] text-text-2">
          {change.isSuccess
            ? '● Changed. You stay signed in here; anywhere else you were signed in is signed out.'
            : ''}
        </span>
      </div>
      {change.error && !fieldErr ? <InlineProblem error={change.error} /> : null}
    </form>
  )
}

/**
 * Set a new password for someone who forgot theirs (field notes item 130):
 * the owner or an admin types one and tells them. Their sessions end.
 */
export function SetPassword({ id, name }: { id: number; name: string }) {
  const [open, setOpen] = useState(false)
  const [next, setNext] = useState('')
  const opener = useRef<HTMLButtonElement>(null)
  const fieldId = `set-password-${id}`
  // Focus goes into the field when it opens, and back to the button when
  // it closes (set or cancelled), never to the page.
  const wasOpen = useRef(false)
  useEffect(() => {
    if (open) document.getElementById(fieldId)?.focus()
    else if (wasOpen.current) opener.current?.focus()
    wasOpen.current = open
  }, [open, fieldId])
  const set = useMutation({
    mutationFn: () =>
      unwrap(api.POST('/users/{id}/password', { params: { path: { id } }, body: { password: next } })),
    onSuccess: () => {
      setNext('')
      setOpen(false)
    },
  })
  const err = set.error instanceof ApiError ? set.error : null
  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!set.isPending) set.mutate()
  }
  return (
    <div className="flex flex-col gap-3">
      {open ? (
        <form
          onSubmit={onSubmit}
          className="flex flex-col gap-3"
          aria-label={`Set a new password for ${name}`}
        >
          <TextField
            id={fieldId}
            label={`New password for ${name}`}
            type="password"
            autoComplete="new-password"
            required
            value={next}
            onChange={(e) => {
              set.reset()
              setNext(e.target.value)
            }}
            help={`${lengthHelp} Tell ${name} the new one yourself; they're signed out everywhere.`}
            error={err?.field('password')}
          />
          <div className="flex flex-wrap items-center gap-3">
            <Button type="submit" variant="secondary" busy={set.isPending}>
              Set password
            </Button>
            <Button
              type="button"
              variant="ghost"
              onClick={() => {
                set.reset()
                setNext('')
                setOpen(false)
              }}
            >
              Cancel
            </Button>
          </div>
        </form>
      ) : (
        <div>
          <Button ref={opener} variant="secondary" onClick={() => setOpen(true)}>
            Set a new password
          </Button>
        </div>
      )}
      {/* Always on the page, so the result is announced. */}
      <span role="status" className="text-[13px] text-text-2 empty:hidden">
        {set.isSuccess ? `● Set. ${name} is signed out everywhere until they sign in with it.` : ''}
      </span>
      {set.error && !err?.field('password') ? <InlineProblem error={set.error} /> : null}
    </div>
  )
}
