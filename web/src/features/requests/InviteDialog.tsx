import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Dialog } from 'radix-ui'
import { useState } from 'react'
import { api, ApiError, unwrap } from '@/api/client'
import { userOptionsQuery } from '@/api/household'
import { Button, CloseIcon, SelectField, TextField } from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { useShell } from '@/features/shell/ShellContext'

/** Invite someone: a local account, or an account on a connected Jellyfin server. */
export function InviteDialog({ onClose }: { onClose: () => void }) {
  const { me } = useShell()
  const qc = useQueryClient()
  const nav = useNavigate()
  const opts = useQuery(userOptionsQuery)
  const free = (opts.data?.serverUsers ?? []).filter((u) => !u.linkedTo)
  const [via, setVia] = useState<string>('local')
  const [name, setName] = useState('')
  const [username, setUsername] = useState('')
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<'member' | 'kids' | 'admin'>('member')
  const [password, setPassword] = useState('')
  const pick = free.find((u) => `${u.serverId}:${u.externalId}` === via)
  const create = useMutation({
    mutationFn: () =>
      unwrap(
        api.POST('/users', {
          body: {
            displayName: name || pick?.name || '',
            username: username || (pick?.name ?? '').toLowerCase().replace(/\s+/g, '.'),
            email,
            role,
            password: pick ? undefined : password,
            authSource: pick ? 'jellyfin' : 'local',
            serverId: pick?.serverId,
            externalId: pick?.externalId,
          },
        }),
      ),
    onSuccess: (u) => {
      void qc.invalidateQueries({ queryKey: ['household'] })
      onClose()
      void nav({ to: '/settings/users/$id', params: { id: String(u.id) } })
    },
  })
  const err = create.error instanceof ApiError ? create.error : null
  return (
    <Dialog.Root open onOpenChange={(o) => !o && onClose()}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <Dialog.Content className="fixed left-1/2 top-[max(8vh,calc(var(--safe-top)+12px))] z-50 flex max-h-[84vh] w-[min(560px,94vw)] -translate-x-1/2 flex-col gap-4 overflow-y-auto rounded-md border border-line-strong bg-panel p-6 outline-none">
          <Dialog.Title className="t-section m-0">Invite someone</Dialog.Title>
          <Dialog.Description className="m-0 text-sm leading-normal text-text-2">
            Give them a StayArrwhile password, or let them sign in with their Jellyfin account. People with an
            account on a connected Plex server can simply sign in with Plex once household sign-in is on.
          </Dialog.Description>
          <form
            className="flex flex-col gap-3.5"
            onSubmit={(e) => {
              e.preventDefault()
              create.mutate()
            }}
          >
            <SelectField
              label="Signs in with"
              value={via}
              onChange={(e) => setVia(e.target.value)}
              options={[
                { value: 'local', label: 'A StayArrwhile password' },
                ...free.map((u) => ({
                  value: `${u.serverId}:${u.externalId}`,
                  label: `Jellyfin · ${u.name} (${u.server})`,
                })),
              ]}
            />
            <TextField
              label="Name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder={pick?.name ?? 'Sam'}
              error={err?.field('displayName')}
              required={!pick}
            />
            <TextField
              label="Username"
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              placeholder={pick ? pick.name.toLowerCase() : 'sam'}
              autoComplete="off"
              error={err?.field('username')}
            />
            <TextField
              label="Email (for their notifications)"
              type="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              error={err?.field('email')}
            />
            <SelectField
              label="Role"
              value={role}
              onChange={(e) => setRole(e.target.value as typeof role)}
              options={[
                { value: 'member', label: 'Member · browse and request' },
                { value: 'kids', label: 'Kids · only titles up to PG, requests need approval' },
                ...(me.role === 'owner'
                  ? [{ value: 'admin', label: 'Admin · everything except owner settings' }]
                  : []),
              ]}
            />
            {pick ? null : (
              <TextField
                label="Password"
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                autoComplete="new-password"
                help="12 characters or more. Share it with them in person."
                error={err?.field('password')}
              />
            )}
            {err && !err.problem.fields ? <InlineProblem error={err} /> : null}
            <div className="flex justify-end gap-2.5">
              <Dialog.Close asChild>
                <Button variant="secondary">Cancel</Button>
              </Dialog.Close>
              <Button variant="primary" type="submit" busy={create.isPending}>
                Invite
              </Button>
            </div>
          </form>
          <Dialog.Close
            aria-label="Close"
            className="absolute right-2 top-2 flex h-11 w-11 items-center justify-center rounded-md border-0 bg-transparent text-text-2"
          >
            <CloseIcon />
          </Dialog.Close>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
