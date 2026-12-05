import { Link } from '@tanstack/react-router'
import { roleLabel, signInLabel, usePatchUser, type HouseholdUser } from '@/api/household'
import { cx, DataTable, Switch, type Column, type SortState } from '@/components/primitives'
import { Avatar } from '@/features/requests/bits'
import { useShell } from '@/features/shell/ShellContext'
import { formatWhen } from '@/lib/format'

/** The People table (Settings · People; it was on Requests until v0.3.3). */
export function UsersTable({
  users,
  loading,
  sort,
  onSortChange,
}: {
  users: HouseholdUser[]
  loading?: boolean
  /** Keep the sort in the address (Settings · Users); else the table keeps its own. */
  sort?: SortState | null
  onSortChange?: (s: SortState) => void
}) {
  const { now, summary } = useShell()
  const tz = summary?.timeZone ?? 'UTC'
  const cols: Column<HouseholdUser>[] = [
    {
      key: 'user',
      header: 'User',
      sort: (u) => u.displayName,
      render: (u) => (
        <span className="flex min-w-[180px] items-center gap-3 py-1.5">
          <Avatar name={u.displayName} role={u.role} />
          <span className="flex flex-col gap-0.5">
            <Link
              to="/settings/users/$id"
              params={{ id: String(u.id) }}
              className="tap font-semibold text-text no-underline hover:underline"
            >
              {u.displayName}
            </Link>
            <span className="font-mono text-xs text-text-2">
              {u.suspended
                ? '▲ suspended'
                : u.lastSeenAt
                  ? `last seen ${formatWhen(u.lastSeenAt, now, tz)}`
                  : 'not signed in yet'}
            </span>
          </span>
        </span>
      ),
    },
    {
      key: 'role',
      header: 'Role',
      sort: (u) => ['owner', 'admin', 'member', 'kids', 'viewer'].indexOf(u.role),
      render: (u) => (
        <span
          className={cx(
            'inline-block whitespace-nowrap rounded-chip border px-2 py-0.5 text-xs font-semibold',
            u.role === 'owner' || u.role === 'admin'
              ? 'border-brass text-brass'
              : u.role === 'kids'
                ? 'border-teal text-teal'
                : 'border-text text-text',
          )}
        >
          {roleLabel(u.role)}
        </span>
      ),
    },
    {
      key: 'signin',
      header: 'Sign-in',
      sort: (u) => signInLabel(u.authSource),
      render: (u) => {
        const links = u.links.map((l) => l.serverKind).filter((k, i, a) => a.indexOf(k) === i)
        return [
          signInLabel(u.authSource),
          ...links.filter((k) => k !== u.authSource).map((k) => `${signInLabel(k)} linked`),
        ].join(' · ')
      },
    },
    {
      key: 'quota',
      header: 'Quota',
      render: (u) => {
        const f = u.quotas.find((q) => q.kind === 'film')
        return u.role === 'owner' || u.role === 'admin' || !f || f.limit < 0
          ? 'No limit'
          : `${f.limit} / ${f.periodDays === 7 ? 'week' : `${f.periodDays} days`}`
      },
    },
    {
      key: 'profile',
      header: 'Default profile',
      sort: (u) => (u.role === 'owner' || u.role === 'admin' ? '' : (u.profiles[0]?.name ?? '')),
      render: (u) =>
        u.role === 'owner' || u.role === 'admin'
          ? 'Any'
          : `${u.profiles[0]?.name ?? '▲ none allowed'}${u.role === 'kids' && u.maxCertification ? ` · up to ${u.maxCertification}` : ''}`,
    },
    { key: 'auto', header: 'Auto-approve', render: (u) => <AutoSwitch u={u} /> },
  ]
  return (
    <DataTable
      caption="Users"
      columns={cols}
      rows={users}
      sort={sort}
      onSortChange={onSortChange}
      rowKey={(u) => u.id}
      minWidth={860}
      loading={loading}
      empty="Only you so far. Invite someone, or switch on household sign-in under Connections."
    />
  )
}

function AutoSwitch({ u }: { u: HouseholdUser }) {
  const patch = usePatchUser(u.id)
  if (u.role === 'owner') return <span className="font-mono text-xs text-text-2">Always · owner</span>
  if (u.role === 'admin') return <span className="font-mono text-xs text-text-2">Always · admin</span>
  return (
    <Switch
      checked={u.autoApprove}
      onCheckedChange={(v) => patch.mutate({ autoApprove: v })}
      label={`Auto-approve requests from ${u.displayName}`}
      pending={patch.isPending}
    />
  )
}
