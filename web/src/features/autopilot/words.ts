import type { Tone } from '@/components/primitives'
import type { AutopilotEntry, VPNStatus } from '@/api/autopilot'

/**
 * A step of the autopilot's in words and a tone (v0.4.0). The tone comes
 * with its symbol wherever it is shown (● ◐ ○ ▲ ✕), never colour alone:
 * done is ●, still trying ◐, left alone ○, waiting on the owner ▲ and a
 * step that failed ✕.
 */
export function entryWord(e: Pick<AutopilotEntry, 'action' | 'outcome'>): { word: string; tone: Tone } {
  if (e.outcome === 'failed') return { word: `${actionWords[e.action] ?? e.action} · failed`, tone: 'error' }
  return { word: actionWords[e.action] ?? e.action, tone: actionTones[e.action] ?? 'idle' }
}

const actionWords: Record<string, string> = {
  rescued: 'Rescued',
  asked: 'Asked you',
  kept: 'Kept waiting',
  gave_up: 'Gave up',
  recovered: 'Picked up',
  retried: 'Tried again',
  healed: 'Fixed itself',
  paused: 'Paused',
  resumed: 'Resumed',
  warned: 'Warned',
  stopped: 'Stopped trying',
  resolved: 'Dealt with',
  cleaned: 'Cleared',
  lowered: 'Lowered the bar',
  raised: 'Back to the profile',
  saving: 'Saving space',
  eased: 'Back to normal',
  refused: 'Refused',
}

const actionTones: Record<string, Tone> = {
  rescued: 'ok',
  asked: 'warn',
  kept: 'idle',
  gave_up: 'warn',
  recovered: 'ok',
  retried: 'progress',
  healed: 'ok',
  paused: 'warn',
  resumed: 'ok',
  warned: 'warn',
  stopped: 'warn',
  resolved: 'ok',
  cleaned: 'ok',
  lowered: 'progress',
  raised: 'ok',
  saving: 'warn',
  eased: 'ok',
  refused: 'ok',
}

/** What an area of the autopilot is called. */
export const areaWords: Record<string, string> = {
  stalled: 'Stuck downloads',
  imports: 'Held-up imports',
  subtitles: 'Subtitles',
  vpn: 'VPN guard',
  leftovers: 'Left in the download folder',
  fallback: 'Lower the bar',
  disk: 'Save disk space',
  size: 'Sizes the indexer got wrong',
  fit: "Files that don't fit",
  // v0.4.5: a one-time notice an upgrade left (the Upscaled and Interpolated formats).
  notice: 'What changed',
}

/** The three-way choice every part of the autopilot has. */
export const modeItems = [
  { value: 'off', label: 'Off' },
  { value: 'ask', label: 'Ask me' },
  { value: 'auto', label: 'Automatic' },
] as const

/** Files that don't fit (v0.4.5): Off or Ask me; replacing them by itself comes later. */
export const fitModeItems = [
  { value: 'off', label: 'Off' },
  { value: 'ask', label: 'Ask me' },
] as const

/** The VPN guard's choice. */
export const vpnModeItems = [
  { value: 'off', label: 'Off' },
  { value: 'warn', label: 'Warn only' },
  { value: 'auto', label: 'Pause automatically' },
] as const

/** The VPN guard's state in words and a tone (shown with its symbol). */
export function vpnWords(v: VPNStatus | undefined): { tone: Tone; text: string } {
  if (!v || v.state === 'off') return { tone: 'idle', text: 'VPN guard off' }
  if (v.down)
    return { tone: 'warn', text: v.paused ? `VPN down: ${v.paused} paused` : 'VPN down: torrents running' }
  if (v.state === 'unknown') return { tone: 'idle', text: "VPN: can't tell" }
  return { tone: 'ok', text: 'VPN up' }
}
