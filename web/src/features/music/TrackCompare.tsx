import type { AlbumMatch } from '@/api/music'
import { trackLength } from '@/api/music'
import { cx, SegmentedProgress } from '@/components/primitives'

/** The side-by-side comparison a doubtful album import waits with in
 * Needs you: each MusicBrainz track against the file matched to it, with
 * the pairing's confidence and what didn't line up. */
export function TrackCompare({ match, title }: { match: AlbumMatch; title: string }) {
  const tone = (s: number) => (s >= 80 ? 'text-ok' : s >= 60 ? 'text-warn' : 'text-error-text')
  const symbol = (s: number) => (s >= 80 ? '●' : s >= 60 ? '▲' : '✕')
  return (
    <div className="flex flex-col gap-2">
      <p className="m-0 font-mono text-xs text-text-2">
        <span className={tone(match.confidence)}>
          <span aria-hidden="true">{symbol(match.confidence)} </span>
          {match.confidence}% confident
        </span>{' '}
        · an import needs {match.threshold}% · {match.matched} of {match.tracks} tracks line up ·{' '}
        {match.release}
      </p>
      <SegmentedProgress
        value={match.confidence / 100}
        segments={20}
        height={6}
        tone={match.confidence >= match.threshold ? 'ok' : 'warn'}
        label="Match confidence"
        valueText={`${match.confidence}%`}
      />
      <div
        className="relative overflow-x-auto rounded-md border border-line bg-bg"
        tabIndex={0}
        role="region"
        aria-label={`${title}: tracks and files side by side`}
      >
        <table className="w-full min-w-[360px] border-collapse text-[13px]">
          <caption className="sr-only">MusicBrainz tracks against the downloaded files</caption>
          <thead>
            <tr className="text-left font-mono text-[11px] uppercase tracking-[0.12em] text-muted">
              <th scope="col" className="border-b border-line px-2 py-2 font-medium">
                No.
              </th>
              <th scope="col" className="border-b border-line px-2 py-2 font-medium">
                Track
                <span className="sr-only"> (MusicBrainz)</span>
              </th>
              <th scope="col" className="border-b border-line px-2 py-2 font-medium">
                File
                <span className="sr-only"> (its tags)</span>
              </th>
              <th scope="col" className="border-b border-line px-2 py-2 font-medium">
                Match
              </th>
            </tr>
          </thead>
          <tbody>
            {match.rows.map((r) => (
              <tr key={`${r.disc}-${r.number}`} className="align-top">
                <td className="border-b border-line px-2 py-2 font-mono text-text-2">
                  {String(r.number).padStart(2, '0')}
                </td>
                <td className="border-b border-line px-2 py-2">
                  <span className="block font-semibold">{r.title}</span>
                  <span className="block font-mono text-[11px] text-text-2">{trackLength(r.durationMs)}</span>
                </td>
                <td className="border-b border-line px-2 py-2">
                  {r.file ? (
                    <>
                      <span className="block">
                        {r.fileNumber ? `${String(r.fileNumber).padStart(2, '0')} · ` : ''}
                        {r.fileTitle}
                      </span>
                      <span className="block break-all font-mono text-[11px] text-text-2">
                        {r.fileDurationMs ? `${trackLength(r.fileDurationMs)} · ` : ''}
                        {r.file}
                      </span>
                    </>
                  ) : (
                    <span className="text-text-2">no file</span>
                  )}
                </td>
                <td className="border-b border-line px-2 py-2">
                  <span className={cx('whitespace-nowrap font-mono font-semibold', tone(r.score))}>
                    <span aria-hidden="true">{symbol(r.score)} </span>
                    {r.score}%
                  </span>
                  {r.why ? <span className="block text-[11px] text-text-2">{r.why}</span> : null}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {match.extra && match.extra.length > 0 ? (
        <p className="m-0 font-mono text-xs text-text-2">
          Files matched to no track: {match.extra.join(', ')}
        </p>
      ) : null}
    </div>
  )
}
