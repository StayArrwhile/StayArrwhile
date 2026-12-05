import { useSetTitleFallback, type FallbackKind, type TitleFallback } from '@/api/autopilot'
import { Button, StatusText } from '@/components/primitives'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { fallbackWords } from './fallbackWords'

/**
 * Lower the bar (v0.4.3, F16) on a title page: whether the title takes its
 * profile's fallback, in a symbol and a word, and the owner's way to turn it
 * on or off whatever the autopilot does. complete: the title has all it
 * waits for (a film's file, every track), so there is nothing to lower for.
 */
export function FallbackLine({
  kind,
  id,
  fallback,
  complete,
}: {
  kind: FallbackKind
  id: number
  fallback: TitleFallback
  complete: boolean
}) {
  const set = useSetTitleFallback(kind, id)
  const w = fallbackWords(fallback, complete)
  if (!w) return null
  const action = complete || !fallback.lower ? null : fallback.state === 'on' ? 'raise' : 'lower'
  return (
    <span className="flex flex-col items-start gap-1.5">
      <span>
        <StatusText tone={w.tone}>{w.word}</StatusText>
        {w.detail ? <span className="text-text-2"> · {w.detail}</span> : null}
      </span>
      {action ? (
        <Button
          variant="secondary"
          size="sm"
          busy={set.isPending}
          onClick={() => set.mutate(action === 'lower')}
        >
          {action === 'lower' ? 'Lower the bar now' : "Back to the profile's own"}
        </Button>
      ) : null}
      <InlineProblem error={set.error} />
    </span>
  )
}
