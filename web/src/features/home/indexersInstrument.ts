import type { Tone } from '@/components/primitives'

type Counts = Partial<
  Record<'indexersUp' | 'indexersTotal' | 'indexersResting' | 'indexersFailing' | 'indexersOff', number>
>

const plural = (n: number, one: string, many: string) => (n === 1 ? one : many)

/**
 * Home's Indexers instrument: the number and the line under it, from one
 * set of counts. Item 165: it read "2 of 6" over "● All 6 answering",
 * because the server counted up and the rest from different sets of
 * states. Now up, resting and failing are the switched-on indexers counted
 * once each (indexers.Answering), so "all answering" is only ever said
 * when the number reads N of N. Switched-off ones are said apart.
 */
export function indexersInstrument(c: Counts | undefined): { value: string; tone: Tone; text: string } {
  const total = c?.indexersTotal ?? 0
  const up = c?.indexersUp ?? 0
  const resting = c?.indexersResting ?? 0
  const failing = c?.indexersFailing ?? 0
  const off = c?.indexersOff ?? 0
  const offNote = off ? ` · ${off} switched off` : ''
  if (total === 0)
    return off
      ? { value: 'None on', tone: 'warn', text: `All ${off} switched off: searches have nowhere to look.` }
      : { value: 'None', tone: 'warn', text: 'None set up yet: searches have nowhere to look.' }
  const value = `${up} of ${total}`
  // Counts from an older server, or a moment between two reads: what
  // doesn't answer and isn't said to rest is said as failing, never as
  // answering.
  const missing = Math.max(0, total - up - resting - failing)
  const waiting = failing + missing
  if (waiting > 0)
    return {
      value,
      tone: 'error',
      text: `${waiting} failing and waiting on you${resting ? `, ${resting} resting` : ''}.${offNote}`,
    }
  if (resting > 0)
    return {
      value,
      tone: 'warn',
      text: `${resting} resting; ${plural(resting, 'it comes', 'they come')} back by ${resting === 1 ? 'itself' : 'themselves'}.${offNote}`,
    }
  return {
    value,
    tone: 'ok',
    text: `${total === 1 ? 'The one indexer is answering.' : `All ${total} answering.`}${offNote}`,
  }
}
