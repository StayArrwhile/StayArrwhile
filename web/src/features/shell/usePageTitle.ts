import { useQuery } from '@tanstack/react-query'
import { useEffect } from 'react'
import { summaryQuery } from '@/api/queries'

/** Sets the tab title to "Page · Instance name" (or just the instance name). */
export function usePageTitle(page?: string) {
  const { data } = useQuery({ ...summaryQuery, enabled: false })
  const instance = data?.instanceName || 'StayArrwhile'
  useEffect(() => {
    document.title = page ? `${page} · ${instance}` : instance
  }, [page, instance])
}
