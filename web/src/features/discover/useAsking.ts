import { useQuery } from '@tanstack/react-query'
import { myAccountQuery } from '@/api/household'
import { useShell } from '@/features/shell/ShellContext'
import { isoDay, noneLeftWords, quotaLine } from './words'

/**
 * What asking looks like for the signed-in account: Add or Ask (the
 * owner's choice, F2: accounts approved at once add), the quota line, and
 * whether a kind's quota is used up. Owners and admins are never limited.
 */
export function useAsking() {
  const { me, admin, now } = useShell()
  const account = useQuery(myAccountQuery)
  const quotas = account.data?.quotas
  const autoApprove = account.data?.autoApprove ?? false
  return {
    me,
    autoApprove,
    today: isoDay(now),
    quotaLine: account.data ? quotaLine(quotas, admin) : '',
    noneLeft: (kind: string) => noneLeftWords(quotas, kind, admin),
  }
}
