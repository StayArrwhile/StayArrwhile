import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, unwrap, type Schemas } from './client'
import { filmKeys } from './films'
import { stateOf } from './ownerAsked'

/** The autopilot (v0.4.0): F8 stalled rescue, F13 self-healing Needs you, F15 VPN guard. */
export type AutopilotSettings = Schemas['AutopilotSettings']
export type AutopilotEntry = Schemas['AutopilotEntry']
export type AutopilotCard = Schemas['AutopilotCard']
export type VPNStatus = Schemas['VPNStatus']

export const autopilotKeys = {
  all: ['autopilot'] as const,
  settings: ['autopilot', 'settings'] as const,
  log: (area?: string) => ['autopilot', 'log', area ?? ''] as const,
  cards: ['autopilot', 'cards'] as const,
  vpn: ['autopilot', 'vpn'] as const,
}

export const autopilotSettingsQuery = queryOptions({
  queryKey: autopilotKeys.settings,
  queryFn: () => unwrap(api.GET('/autopilot/settings')),
})

export const autopilotLogQuery = (area?: AutopilotEntry['area'], limit = 30) =>
  queryOptions({
    queryKey: autopilotKeys.log(area),
    queryFn: () => unwrap(api.GET('/autopilot/log', { params: { query: { area, limit } } })),
  })

export const autopilotCardsQuery = queryOptions({
  queryKey: autopilotKeys.cards,
  queryFn: () => unwrap(api.GET('/autopilot/cards')),
})

export const vpnQuery = queryOptions({
  queryKey: autopilotKeys.vpn,
  queryFn: () => unwrap(api.GET('/autopilot/vpn')),
})

export function useSaveAutopilot() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (s: AutopilotSettings) => unwrap(api.PUT('/autopilot/settings', { body: s })),
    onSuccess: (s) => {
      qc.setQueryData(autopilotKeys.settings, s)
      void qc.invalidateQueries({ queryKey: autopilotKeys.vpn })
      void qc.invalidateQueries({ queryKey: filmKeys.queue })
    },
  })
}

export function useResolveCard() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { id: number; action: string }) =>
      unwrap(
        api.POST('/autopilot/cards/{id}/resolve', {
          params: { path: { id: v.id } },
          body: { action: v.action },
        }),
      ),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: autopilotKeys.all })
      void qc.invalidateQueries({ queryKey: filmKeys.queue })
      void qc.invalidateQueries({ queryKey: ['overview'] })
    },
  })
}

export function useCheckVPN() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => unwrap(api.POST('/autopilot/vpn')),
    onSuccess: (v) => {
      qc.setQueryData(autopilotKeys.vpn, v)
      void qc.invalidateQueries({ queryKey: autopilotKeys.all })
    },
  })
}

/** Save disk space (v0.4.3, F18): each root folder now. */
export type DiskStage = Schemas['DiskStage']
/** Lower the bar (v0.4.3, F16): a title's use of its profile's fallback. */
export type TitleFallback = Schemas['TitleFallback']
export type FallbackKind = 'film' | 'series' | 'album'

export const diskStagesQuery = queryOptions({
  queryKey: [...autopilotKeys.all, 'disk'] as const,
  queryFn: () => unwrap(api.GET('/autopilot/disk')),
})

/**
 * The owner's Lower the bar on a title page: on takes the profile's
 * fallback now (and searches), off keeps the title to what the profile
 * itself takes. The title's detail carries the answer, so it is read again.
 */
export function useSetTitleFallback(kind: FallbackKind, id: number) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (on: boolean) =>
      unwrap(api.PUT('/fallback/{kind}/{id}', { params: { path: { kind, id } }, body: { on } })),
    onSuccess: () => {
      // The title's state, not its open searches (160 W-1).
      void qc.invalidateQueries(
        stateOf(kind === 'film' ? ['films'] : kind === 'series' ? ['series'] : ['music']),
      )
      void qc.invalidateQueries({ queryKey: autopilotKeys.all })
      void qc.invalidateQueries({ queryKey: filmKeys.queue })
    },
  })
}
