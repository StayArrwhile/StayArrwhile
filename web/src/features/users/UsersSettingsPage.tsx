import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { mediaServersQuery, usersQuery } from '@/api/household'
import { Button, StatusText } from '@/components/primitives'
import { InviteDialog } from '@/features/requests/InviteDialog'
import { UsersTable } from './UsersTable'
import { ErrorPanel } from '@/features/shell/ErrorPanel'
import { Page, PageHead } from '@/components/v2'
import { PageIcon } from '@/features/shell/pageIcons'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { useUrlSort } from '@/features/shell/useUrlSort'

/** People (Settings · Users): everyone in the household, with Invite (both moved here from Requests in v0.3.3). */
export function UsersSettingsPage() {
  usePageTitle('People')
  const users = useQuery(usersQuery)
  const servers = useQuery(mediaServersQuery)
  const [inviting, setInviting] = useState(false)
  const [sort, setSort] = useUrlSort()
  const household = servers.data?.settings.householdSignIn
  const signIn = (servers.data?.servers ?? []).filter((s) => s.signIn && s.enabled).map((s) => s.name)
  return (
    <Page>
      <PageHead
        title="People"
        icon={<PageIcon path="/settings/users" size={26} />}
        lede={
          <>
            {users.data ? `${users.data.length} ${users.data.length === 1 ? 'account' : 'accounts'}. ` : ''}
            {household && signIn.length ? (
              <StatusText tone="ok">Household signs in with {signIn.join(' or ')}</StatusText>
            ) : (
              <StatusText tone="idle">Only invited accounts can sign in</StatusText>
            )}
          </>
        }
        saves="Auto-approve saves as you switch it; open someone to change the rest, which saves on their page."
        actions={
          <Button variant="primary" onClick={() => setInviting(true)}>
            Invite user
          </Button>
        }
      />
      {users.error ? <ErrorPanel error={users.error} onRetry={() => void users.refetch()} /> : null}
      <UsersTable users={users.data ?? []} loading={users.isLoading} sort={sort} onSortChange={setSort} />
      <p className="t-body m-0 max-w-[720px] text-text-2">
        Open someone to set their quotas, permissions, allowed profiles, certification limit and
        notifications. Household sign-in with Jellyfin and Plex accounts is switched on and off under{' '}
        <Link to="/settings/connections" className="underline underline-offset-2">
          Connections
        </Link>
        .
      </p>
      {inviting ? <InviteDialog onClose={() => setInviting(false)} /> : null}
    </Page>
  )
}
