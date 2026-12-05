import { useNavigate } from '@tanstack/react-router'
import { Dialog } from 'radix-ui'
import { useMemo, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from '@/api/client'
import { stateOf } from '@/api/ownerAsked'
import {
  seriesKeys,
  useDeleteSeries,
  useMonitorSeries,
  useUpdateSeries,
  type MonitorOption,
  type SeriesDetail,
} from '@/api/series'
import { Button, SelectField, Switch, SwitchRow, TextField } from '@/components/primitives'
import { SubtitleProfileSelect } from '@/features/subtitles/SubtitleProfileSelect'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { movedTo } from '@/features/library/bulkWords'
import { RootFolderField } from '@/features/title/RootFolderField'
import { monitorLabel, seasonPackLabel, seriesTypeLabel } from './seriesStatus'

/** Edit a series: profile, type, monitoring, air time and zone, season
 * packs and season folders; apply a monitoring option; remove it. */
export function EditSeries({
  series,
  open,
  onOpenChange,
  profiles,
}: {
  series: SeriesDetail
  open: boolean
  onOpenChange: (o: boolean) => void
  profiles: Array<{ id: number; name: string }>
}) {
  const update = useUpdateSeries(series.id)
  const monitor = useMonitorSeries(series.id)
  const del = useDeleteSeries()
  const navigate = useNavigate()
  const qc = useQueryClient()
  const [monitored, setMonitored] = useState(series.monitored)
  const [profileId, setProfileId] = useState(String(series.profileId))
  const [type, setType] = useState(series.seriesType)
  const [monitorNew, setMonitorNew] = useState(series.monitorNew)
  const [seasonFolder, setSeasonFolder] = useState(series.seasonFolder)
  const [airTime, setAirTime] = useState(series.airTime)
  const [timezone, setTimezone] = useState(series.timezone)
  const [pack, setPack] = useState(series.seasonPack)
  const [specials, setSpecials] = useState(series.includeSpecials)
  const current = series.rootFolderId ?? 0
  // 0 until the owner picks: a move finishing while this is open changes
  // `current`, and the folder it started from must not become the pick (160 W-3).
  const [rootFolderId, setRootFolderId] = useState(0)
  const [option, setOption] = useState<MonitorOption>('all')
  const [seasonErr, setSeasonErr] = useState<unknown>(null)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [deleteFiles, setDeleteFiles] = useState(false)
  const profileOptions = useMemo(
    () => profiles.map((p) => ({ value: String(p.id), label: p.name })),
    [profiles],
  )
  const setSeason = async (number: number, on: boolean) => {
    setSeasonErr(null)
    try {
      await unwrap(
        api.PUT('/series/{id}/seasons/{season}', {
          params: { path: { id: series.id, season: number } },
          body: { monitored: on },
        }),
      )
      void qc.invalidateQueries(stateOf(seriesKeys.all))
    } catch (e) {
      setSeasonErr(e)
    }
  }
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-bg/80" />
        <Dialog.Content className="fixed left-1/2 top-[max(6vh,calc(var(--safe-top)+12px))] z-50 flex max-h-[88vh] w-[min(620px,94vw)] -translate-x-1/2 flex-col gap-4 overflow-y-auto rounded-md border border-line-strong bg-panel p-6 outline-none">
          <Dialog.Title className="type-display m-0 text-2xl">Edit {series.title}</Dialog.Title>
          <Dialog.Description className="m-0 text-sm text-text-2">
            Changes apply to the next search. Another root folder moves its files there.
          </Dialog.Description>
          <SwitchRow
            title="Monitored"
            help="Grab monitored episodes as they air and search for missing ones."
            checked={monitored}
            onCheckedChange={setMonitored}
          />
          <SelectField
            label="Quality profile"
            value={profileId}
            onChange={(e) => setProfileId(e.target.value)}
            options={profileOptions}
          />
          <SubtitleProfileSelect kind="series" id={series.id} />
          <SelectField
            label="Series type"
            help="Daily shows are named and searched by air date; anime by absolute episode number."
            value={type}
            onChange={(e) => setType(e.target.value as typeof type)}
            options={(['standard', 'daily', 'anime'] as const).map((v) => ({
              value: v,
              label: seriesTypeLabel[v],
            }))}
          />
          <SelectField
            label="Season packs"
            value={pack}
            onChange={(e) => setPack(e.target.value as typeof pack)}
            options={(['auto', 'prefer', 'episodes'] as const).map((v) => ({
              value: v,
              label: seasonPackLabel[v],
            }))}
          />
          <div className="grid grid-cols-1 gap-4 tablet:grid-cols-2">
            <TextField
              label="Airs at"
              help="24-hour time in the series’ zone; empty if unknown."
              mono
              value={airTime}
              onChange={(e) => setAirTime(e.target.value)}
              placeholder="21:00"
            />
            <TextField
              label="Time zone"
              help="Where it’s broadcast, e.g. Europe/London."
              mono
              value={timezone}
              onChange={(e) => setTimezone(e.target.value)}
            />
          </div>
          <SelectField
            label="New seasons"
            value={monitorNew}
            onChange={(e) => setMonitorNew(e.target.value as typeof monitorNew)}
            options={[
              { value: 'all', label: 'Monitor new seasons' },
              { value: 'none', label: 'Don’t monitor new seasons' },
            ]}
          />
          <SwitchRow
            title="Season folders"
            help="File episodes under Season 01, Season 02…"
            checked={seasonFolder}
            onCheckedChange={setSeasonFolder}
          />
          <SwitchRow
            title="Include specials"
            help="Season 0 episodes are searched and counted."
            checked={specials}
            onCheckedChange={setSpecials}
          />
          <RootFolderField
            kind="series"
            id={series.id}
            current={current}
            movingTo={series.movingTo}
            value={rootFolderId}
            onChange={setRootFolderId}
          />
          <InlineProblem error={update.error} />
          <div className="flex justify-end gap-2">
            <Dialog.Close asChild>
              <Button variant="secondary">Cancel</Button>
            </Dialog.Close>
            <Button
              variant="primary"
              busy={update.isPending}
              onClick={() =>
                update.mutate(
                  {
                    monitored,
                    profileId: Number(profileId),
                    seriesType: type,
                    monitorNew,
                    seasonFolder,
                    airTime,
                    timezone,
                    seasonPack: pack,
                    includeSpecials: specials,
                    ...movedTo(rootFolderId, current, series.movingTo),
                  },
                  { onSuccess: () => onOpenChange(false) },
                )
              }
            >
              Save
            </Button>
          </div>

          <fieldset className="m-0 flex flex-col gap-3 rounded-md border border-line p-4">
            <legend className="type-label px-1">Monitoring</legend>
            <ul className="m-0 flex list-none flex-col gap-2 p-0">
              {series.seasons.map((s) => (
                <li key={s.number} className="flex items-center justify-between gap-3">
                  <span id={`season-${s.number}`} className="text-sm">
                    {s.number === 0 ? 'Specials' : `Season ${s.number}`}{' '}
                    <span className="font-mono text-xs text-text-2">
                      {s.onDisk}/{s.episodes} on disk
                    </span>
                  </span>
                  <Switch
                    checked={s.monitored}
                    onCheckedChange={(on) => void setSeason(s.number, on)}
                    labelledBy={`season-${s.number}`}
                  />
                </li>
              ))}
            </ul>
            <InlineProblem error={seasonErr} />
            <div className="flex flex-wrap items-end gap-2">
              <SelectField
                label="Monitor episodes"
                value={option}
                onChange={(e) => setOption(e.target.value as MonitorOption)}
                options={Object.entries(monitorLabel).map(([value, label]) => ({ value, label }))}
              />
              <Button variant="secondary" busy={monitor.isPending} onClick={() => monitor.mutate(option)}>
                {monitor.isSuccess ? '✓ Applied' : 'Apply'}
              </Button>
            </div>
            <InlineProblem error={monitor.error} />
          </fieldset>

          <InlineProblem error={del.error} />
          {confirmDelete ? (
            <div className="flex flex-col gap-2 rounded-md border border-error-edge p-3">
              <span className="text-sm">Remove {series.title} from the library?</span>
              <SwitchRow
                title="Also move its files to the recycle bin"
                checked={deleteFiles}
                onCheckedChange={setDeleteFiles}
              />
              <div className="flex gap-2">
                <Button
                  variant="danger"
                  busy={del.isPending}
                  onClick={() =>
                    del.mutate(
                      { id: series.id, deleteFiles },
                      { onSuccess: () => void navigate({ to: '/series' }) },
                    )
                  }
                >
                  Remove series
                </Button>
                <Button variant="quiet" onClick={() => setConfirmDelete(false)}>
                  Keep it
                </Button>
              </div>
            </div>
          ) : (
            <Button variant="quiet" className="self-start" onClick={() => setConfirmDelete(true)}>
              Remove from library…
            </Button>
          )}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
