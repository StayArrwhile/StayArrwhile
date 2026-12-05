import { useQuery } from '@tanstack/react-query'
import { itemSubtitlesQuery, subtitleProfilesQuery, useAssignSubtitles } from '@/api/subtitles'
import { SelectField } from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { profileWords } from './words'

/** The film's or series' own subtitle profile (Edit dialogs); saves on change. */
export function SubtitleProfileSelect({ kind, id }: { kind: 'film' | 'series'; id: number }) {
  const item = useQuery(itemSubtitlesQuery(kind, id))
  const profiles = useQuery(subtitleProfilesQuery)
  const assign = useAssignSubtitles()
  const a = item.data?.assignment
  if (!a || !profiles.data) return null
  const value = a.mode === 'profile' ? String(a.profileId) : a.mode
  return (
    <>
      <SelectField
        label="Subtitles"
        help={`Now: ${profileWords(a)}. Saved as soon as you pick.`}
        value={value}
        aria-disabled={assign.isPending || undefined}
        onChange={(e) => {
          // Busy, it keeps focus and changes wait (137 W1-11).
          if (assign.isPending) return
          const v = e.target.value
          assign.mutate(
            v === 'inherit' || v === 'none'
              ? { targetKind: kind, targetId: id, mode: v }
              : { targetKind: kind, targetId: id, mode: 'profile', profileId: Number(v) },
          )
        }}
        options={[
          { value: 'inherit', label: 'As the quality profile says' },
          { value: 'none', label: 'No subtitles' },
          ...profiles.data.profiles.map((p) => ({ value: String(p.id), label: p.name })),
        ]}
      />
      <InlineProblem error={assign.error} />
    </>
  )
}
