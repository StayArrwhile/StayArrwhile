import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { ApiError } from '@/api/client'
import { tmdbKeyQuery, useSetTMDBKey } from '@/api/films'
import { Button, StatusText, TextField } from '@/components/primitives'

/** The owner's TMDB API key: checked against TMDB, stored encrypted, shown as ••••last4. */
export function TMDBKey() {
  const { data } = useQuery(tmdbKeyQuery)
  const set = useSetTMDBKey()
  const [key, setKey] = useState('')
  const err = set.error instanceof ApiError ? set.error : null
  return (
    <div className="flex flex-col gap-2">
      <form
        className="flex flex-wrap items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          set.mutate(key.trim(), { onSuccess: () => setKey('') })
        }}
      >
        <TextField
          label="TMDB API key"
          type="password"
          autoComplete="off"
          mono
          fieldClassName="min-w-[240px] flex-1"
          placeholder={data?.configured ? `saved (••••${data.last4})` : 'v3 key or v4 read token'}
          value={key}
          onChange={(e) => setKey(e.target.value)}
          error={err?.field('apiKey')}
          help="Free from themoviedb.org · Settings · API. Only the titles you look up are sent to TMDB."
        />
        <Button type="submit" variant="secondary" busy={set.isPending} disabled={!key.trim()}>
          Check and save
        </Button>
      </form>
      <span role="status">
        {data?.configured ? (
          <StatusText tone="ok">TMDB connected</StatusText>
        ) : (
          <StatusText tone="warn">No TMDB key yet · adding films needs one</StatusText>
        )}
      </span>
    </div>
  )
}
