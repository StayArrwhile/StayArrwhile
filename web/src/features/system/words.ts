import { formatBytes } from '@/lib/format'

/** "6 d 4 h", "3 h 12 min", "4 min". */
export function uptime(s: number): string {
  const d = Math.floor(s / 86400)
  const h = Math.floor((s % 86400) / 3600)
  const m = Math.floor((s % 3600) / 60)
  if (d > 0) return `${d} d ${h} h`
  if (h > 0) return `${h} h ${m} min`
  return `${Math.max(m, 0)} min`
}

/** Binary sizes for memory and databases ("312 MB", "1.4 GB"). */
export function mib(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return '0 MB'
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(1)} GB`
  if (n >= 10 << 20) return `${Math.round(n / (1 << 20))} MB`
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MB`
  return `${Math.max(1, Math.round(n / 1024))} KB`
}

export { formatBytes }

/** The slice of "Read file details" its words are made from (FileFactsStatus). */
export interface FileDetailsState {
  state: 'reading' | 'waiting' | 'paused' | 'idle' | 'unavailable'
  total: number
  read: number
  failed: number
  pace: 'gentle' | 'normal'
  perMinute: number
}

export interface FileDetailsWords {
  /** The status mark: never colour alone. */
  symbol: '●' | '◐' | '○' | '▲'
  word: string
  tone: 'ok' | 'progress' | 'idle' | 'warn'
  /** One line under the progress: what it does, and what the state means. */
  help: string
  /** How far along, 0 to 1 (files read or found unreadable, of all). */
  progress: number
}

/**
 * System's words for "Read file details" (v0.3.2): a symbol and a word for
 * the state, and a line saying what happens next.
 */
export function fileDetailsWords(st: FileDetailsState): FileDetailsWords {
  const progress = st.total > 0 ? Math.min(1, (st.read + st.failed) / st.total) : 0
  const rate = `${st.perMinute} ${st.perMinute === 1 ? 'file' : 'files'} a minute while Background work is ${
    st.pace === 'normal' ? 'Normal' : 'Gentle'
  }`
  const never = 'It only reads: no file is ever changed, moved or renamed.'
  switch (st.state) {
    case 'reading':
      return {
        symbol: '◐',
        word: 'Reading',
        tone: 'progress',
        progress,
        help: `One file at a time, ${rate}. ${never}`,
      }
    case 'waiting':
      return {
        symbol: '◐',
        word: 'Waiting',
        tone: 'progress',
        progress,
        help: `An import is using the disk; reading carries on when it has finished. ${never}`,
      }
    case 'paused':
      return {
        symbol: '○',
        word: 'Paused',
        tone: 'idle',
        progress,
        help: 'Paused until you resume it. A restart or the schedule won’t start it again.',
      }
    case 'unavailable':
      return {
        symbol: '▲',
        word: 'ffprobe missing',
        tone: 'warn',
        progress,
        help: 'File details come from release names until ffprobe is installed. Health says how.',
      }
    default: {
      const left = st.total - st.read - st.failed
      if (st.total > 0 && left <= 0) {
        return {
          symbol: '●',
          word: 'Up to date',
          tone: 'ok',
          progress,
          help: `New and changed files are read on the schedule, ${rate}. ${never}`,
        }
      }
      return {
        symbol: '○',
        word: 'Between runs',
        tone: 'idle',
        progress,
        help: `The next scheduled run carries on where this one stopped, ${rate}. ${never}`,
      }
    }
  }
}

export const kindWord: Record<string, string> = {
  scheduled: 'Scheduled',
  manual: 'Manual',
  'pre-update': 'Before update',
  safety: 'Safety',
  uploaded: 'Uploaded',
}

export const kindHelp: Record<string, string> = {
  scheduled: 'taken on the backup schedule',
  manual: 'taken with Back up now',
  'pre-update': 'taken automatically before a new version changed the database',
  safety: 'taken automatically just before a restore',
  uploaded: 'a file you uploaded to restore from',
}

/** How the "Contains" column reads: "Database, settings and secrets key". */
export function contents(list: string[]): string {
  const words = list.map((c, i) => (i === 0 ? c : c.toLowerCase()))
  if (words.length <= 1) return words.join('')
  return `${words.slice(0, -1).join(', ')} and ${words[words.length - 1]}`
}

/** What the Memory reading shows (item 123). */
export interface MemoryReading {
  /** The big number: memory in use, without the file cache. */
  value: string
  /** The line under it. */
  note: string
  /** ▲ when the memory in use is above 80% of the container's limit. */
  tone?: 'warn'
}

/**
 * Memory, as StayArrwhile uses it (item 123). In Docker the container's
 * total (cgroup memory.current) counts the file cache: the files read
 * while importing, hashing and syncing subtitles, and SQLite's pages.
 * Linux fills that up to the limit and gives it back whenever something
 * needs the room, so a full total is normal. The reading is the memory in
 * use (anonymous memory), against the limit, with the cache said apart;
 * the warning goes by the memory in use alone.
 */
export function memoryReading(st: {
  memoryBytes: number
  memoryAnonBytes?: number
  memoryLimitBytes?: number
}): MemoryReading {
  const anon = st.memoryAnonBytes ?? 0
  const inUse = anon > 0 ? anon : st.memoryBytes
  const cache = anon > 0 ? Math.max(0, st.memoryBytes - anon) : 0
  const limit = st.memoryLimitBytes ?? 0
  if (limit <= 0) return { value: mib(inUse), note: 'No container limit set' }
  const pct = (inUse / limit) * 100
  const share = pct > 0 && pct < 1 ? 'under 1' : String(Math.round(pct))
  const parts = [`${share}% of the ${mib(limit)} limit`]
  if (cache >= 1 << 20) parts.push(`plus ${mib(cache)} of file cache the system can reclaim`)
  return { value: mib(inUse), note: parts.join(', '), tone: pct > 80 ? 'warn' : undefined }
}
