import type { CustomFormat, Profile } from '@/api/films'

/** "+1500", "−10000" (a true minus sign, as the score dial writes it). */
const signed = (n: number) => (n > 0 ? `+${n}` : n < 0 ? `−${Math.abs(n)}` : '0')

/** "A", "A and B", "A, B and C". */
function names(list: string[]): string {
  if (list.length <= 1) return list.join('')
  return `${list.slice(0, -1).join(', ')} and ${list.at(-1)}`
}

/** A condition whose name already says "not" ("Not 2160p", "Non-English"). */
const saysNot = /^(not|no|non|without)\b/i

/**
 * A format's conditions in a line, a negated one with "not": "x265 · Not
 * 2160p", not "x265 · not Not 2160p" for a negated "Not 2160p".
 */
export function conditionWords(format: CustomFormat): string {
  return format.specifications
    .map((s) => (s.negate && !saysNot.test(s.name.trim()) ? `not ${s.name}` : s.name))
    .join(' · ')
}

/**
 * What deleting a custom format does, in words: the profiles that score it
 * and how, since their scores for it go too (137 W1-15).
 */
export function deleteFormatWords(format: CustomFormat, profiles: Profile[]): string {
  const scoring = profiles.filter((p) => (p.formatScores[String(format.id)] ?? 0) !== 0)
  if (scoring.length === 0) return 'No profile scores it, so releases are judged the same without it.'
  const how = scoring.map((p) => `${p.name} ${signed(p.formatScores[String(format.id)] ?? 0)}`).join(', ')
  return `${names(scoring.map((p) => p.name))} ${scoring.length === 1 ? 'scores' : 'score'} it (${how}). Deleting it takes it out of ${scoring.length === 1 ? 'that profile' : 'those profiles'}, and releases are judged without it.`
}
