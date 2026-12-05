import { queryOptions } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'

export type BannerSlide = Schemas['BannerSlide']

/** The cinematic banner's slides for Films or Series (F1). */
export const bannerQuery = (kind: 'film' | 'series') =>
  queryOptions({
    queryKey: ['banner', kind] as const,
    queryFn: () => unwrap(api.GET('/banner', { params: { query: { kind } } })),
    staleTime: 60_000,
  })
