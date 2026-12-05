import { MutationCache, QueryCache, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { useState } from 'react'
import { ApiError } from '@/api/client'
import { createAppRouter } from './router'
import { sessionEnded, type AppRouter } from './sessionEnded'

export function App() {
  const [{ queryClient, router }] = useState(() => {
    const holder: { router?: AppRouter } = {}
    const qc: QueryClient = new QueryClient({
      queryCache: new QueryCache({ onError: (e) => void ended(e) }),
      mutationCache: new MutationCache({ onError: (e) => void ended(e) }),
      defaultOptions: {
        queries: {
          retry: (count, err) =>
            !(err instanceof ApiError && err.status >= 400 && err.status < 500) && count < 2,
          refetchOnWindowFocus: false,
        },
      },
    })
    const ended = sessionEnded(qc, () => holder.router)
    holder.router = createAppRouter(qc)
    return { queryClient: qc, router: holder.router }
  })
  return (
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}
