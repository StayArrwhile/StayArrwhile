import type { FileFit, FitReplaced, ReplaceInfo } from '@/api/fit'
import type { Clock } from './titleWords'
import { formatBytes } from '@/lib/format'
import { stamp } from './titleWords'

/**
 * The words for a file that doesn't fit its profile (v0.4.5), kept out of
 * the components so they are tested on their own.
 */

/** "Doesn't fit HD-1080p" (or "its profile" when the name isn't known). */
export function fitHeading(profile?: string): string {
  return `Doesn't fit ${profile || 'its profile'}`
}

/**
 * What has been done about it, in a sentence, or "": kept as it is, or the
 * last search's verdict with when ("Nothing that fits was found on Fri 4
 * Dec, 10:00: …").
 */
export function fitStanding(fit: FileFit, c: Clock): string {
  if (fit.kept) return "You're keeping this file as it is: it isn't offered for a replace."
  if (fit.searchNote && fit.searchedAt)
    return `Nothing that fits was found on ${stamp(fit.searchedAt, c)}: ${fit.searchNote}.`
  return ''
}

/** "Replaced on Fri 4 Dec, 10:00, from Northlight.2024…, which didn't fit." */
export function replacedLine(r: FitReplaced, c: Clock): string {
  return `Replaced on ${stamp(r.at, c)}, from ${r.fromRelease}, which didn't fit.`
}

/** How a copy's size compares with the file's: "32.6 GB smaller", "1.2 GB larger". */
export function sizeChange(copy: number, file: number): string {
  if (!copy || !file) return ''
  const d = copy - file
  if (Math.abs(d) < 50e6) return 'about the same size'
  return `${formatBytes(Math.abs(d))} ${d < 0 ? 'smaller' : 'larger'}`
}

/** A resolution in words: "2160p", or "an unknown resolution". */
export function resWords(res: number): string {
  return res > 0 ? `${res}p` : 'an unknown resolution'
}

/**
 * Where the file a copy replaces goes, once the copy is in: "Once it's in,
 * your current file goes to the recycle bin (/media/_recycle) for 7 days."
 * A bin kept until you empty it says so; no bin set says the import waits.
 */
export function binWords(info?: Pick<ReplaceInfo, 'recycleBin' | 'recycleDays'>): string {
  if (!info) return ''
  if (!info.recycleBin)
    return "No recycle bin is set in Media management, so once it's in, the import waits for you in Needs you before your current file goes."
  const days = info.recycleDays
  const howLong = days > 0 ? `for ${days} ${days === 1 ? 'day' : 'days'}` : 'until you empty it'
  return `Once it's in, your current file goes to the recycle bin (${info.recycleBin}) ${howLong}.`
}
