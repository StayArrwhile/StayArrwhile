import { useQuery } from '@tanstack/react-query'
import { systemSettingsQuery, useSaveSystemSettings } from '@/api/system'
import { cx } from '@/components/primitives'
import { ErrorPanel } from '@/features/shell/ErrorPanel'

const modes = [
  ['gentle', 'Gentle'],
  ['normal', 'Normal'],
] as const

/**
 * Background work: Gentle or Normal (field notes item 58), with the
 * resource dials. Gentle reads a film's audio for a subtitle sync at a
 * steady pace and rests disk scans as long as they read, so Plex and the
 * NAS keep most of their time. Syncs run one at a time at low priority
 * either way.
 */
export function BackgroundWork() {
  const st = useQuery(systemSettingsQuery)
  const save = useSaveSystemSettings()
  const v = st.data
  if (!v) return null
  const cur = v.backgroundWork ?? 'gentle'
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
      <span id="bg-work-l" className="t-label">
        Background work
      </span>
      <div role="group" aria-labelledby="bg-work-l" className="flex gap-2">
        {modes.map(([m, label]) => (
          <button
            key={m}
            type="button"
            aria-pressed={cur === m}
            onClick={() => {
              if (cur !== m && !save.isPending) save.mutate({ ...v, backgroundWork: m })
            }}
            className={cx(
              'min-h-11 phone:min-h-10 rounded-md border px-3.5 text-sm',
              cur === m
                ? 'border-brass bg-brass font-bold text-brass-ink'
                : 'border-line-strong bg-panel text-text',
            )}
          >
            {label}
          </button>
        ))}
      </div>
      <span className="max-w-[640px] text-[13px] text-text-2">
        {cur === 'gentle'
          ? 'Gentle: subtitle syncs read a film at a steady pace, and disk scans rest as long as they read, so Plex keeps the box.'
          : 'Normal: subtitle syncs and disk scans read at full speed.'}{' '}
        Subtitle syncs always run one at a time, at low priority.
      </span>
      <span role="status" className="font-mono text-xs text-ok">
        {save.isSuccess ? '● saved' : ''}
      </span>
      {save.error ? <ErrorPanel error={save.error} /> : null}
    </div>
  )
}
