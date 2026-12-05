import type { TitleFallback } from '@/api/autopilot'
import type { Schemas } from '@/api/client'
import type { Profile } from '@/api/films'
import type { Tone } from '@/components/primitives'

/** Lower the bar (v0.4.3, F16) in words: a profile's fallback, and a title's use of it. */

export type Fallback = Schemas['ProfileFallback']

export const fallbackNone: Fallback = { allow: [], afterDays: 14, minSeeders: 0 }

/** The unticked qualities of a profile's ladder, best first: what a fallback may take. */
export function lowerQualities(p: Profile): number[] {
  return [...p.items]
    .reverse()
    .filter((it) => !it.allowed)
    .flatMap((it) => (it.qualities?.length ? it.qualities : it.qualityId ? [it.qualityId] : []))
}

/** "720p, or 5+ seeders", as the server words it; "" when it lowers nothing. */
export function profileFallbackWords(p: Profile, qname: (id: number) => string): string {
  const fb = p.fallback ?? fallbackNone
  const lower = lowerQualities(p).filter((id) => fb.allow.includes(id))
  const names = lower.map(qname)
  const own = p.minSeeders ?? 0
  const seeders = fb.minSeeders > 0 && fb.minSeeders < own ? `${fb.minSeeders}+ seeders` : ''
  const qs = names.length > 1 ? `${names.slice(0, -1).join(', ')} or ${names.at(-1)}` : (names[0] ?? '')
  if (qs && seeders) return `${qs}, or ${seeders}`
  return qs || seeders
}

/**
 * What a profile's fallback does, in the editor's words. A profile that
 * doesn't upgrade never lowers the bar: what it took would be kept for good
 * (item 157 D-6).
 */
export function profileFallbackLead(p: Profile, words: string): string {
  const fb = p.fallback ?? fallbackNone
  if (!words)
    return 'Lowers nothing: titles wait for what this profile takes. Tick a quality below, or lower the seeders, to give it a fallback.'
  if (!p.upgradeAllowed)
    return `Lowers nothing while Upgrade until cutoff is off, because what it took would be kept for good. Turn it on above to let a title that has waited ${fb.afterDays} days settle for ${words}.`
  return `A wanted title that has waited ${fb.afterDays} days with nothing this profile takes settles for ${words}, then upgrades once a release the profile wants turns up.`
}

const byWords: Record<string, string> = {
  autopilot: 'the autopilot',
  owner: 'you',
  card: "you, on the autopilot's card",
}

/** The line's words: null when there is nothing worth a line. */
export function fallbackWords(
  f: TitleFallback,
  complete: boolean,
): { tone: Tone; word: string; detail: string } | null {
  if (f.upgrading)
    return {
      tone: 'progress',
      word: 'Fallback copy, upgrading',
      detail: 'it upgrades once a release the profile wants turns up',
    }
  if (complete) return null
  if (f.state === 'on')
    return {
      tone: 'progress',
      word: 'Bar lowered',
      detail: `takes ${f.lower} for now${f.by ? `, lowered by ${byWords[f.by] ?? f.by}` : ''}`,
    }
  // lower is also empty when the profile doesn't upgrade (item 157 D-6).
  if (!f.lower) return { tone: 'idle', word: 'Not lowered', detail: 'the profile takes nothing lower' }
  if (f.state === 'off')
    return { tone: 'idle', word: "The profile's own only", detail: `you kept it from ${f.lower}` }
  return {
    tone: 'idle',
    word: 'Not lowered',
    detail: `after ${f.afterDays} days with nothing, it may take ${f.lower}`,
  }
}
