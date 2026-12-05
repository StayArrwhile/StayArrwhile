import { Link } from '@tanstack/react-router'
import { useId } from 'react'
import type { Profile } from '@/api/films'
import { Button, TextField } from '@/components/primitives'
import { Pill } from '@/components/v2'
import {
  fallbackNone as none,
  profileFallbackLead,
  profileFallbackWords as fallbackWords,
  lowerQualities,
  type Fallback,
} from '@/features/title/fallbackWords'

/**
 * Lower the bar (v0.4.3, F16): what a profile settles for once a wanted
 * title has waited, and after how long. Settings · Autopilot decides when
 * it is used; every title page has Lower the bar by hand. A profile without
 * one of its own shows the suggestion worked out from its ladder.
 */
export function FallbackSection({
  draft,
  qname,
  update,
}: {
  draft: Profile
  qname: (id: number) => string
  update: (f: (p: Profile) => void) => void
}) {
  const fb = draft.fallback ?? none
  const lower = lowerQualities(draft)
  const words = fallbackWords(draft, qname)
  // Any change makes the fallback the owner's own.
  const edit = (f: (x: Fallback) => void) =>
    update((p) => {
      const n: Fallback = { ...(p.fallback ?? none), suggested: false }
      f(n)
      p.fallback = n
    })
  const id = useId()
  const int = (v: string, max: number) => Math.min(max, Math.max(0, Math.trunc(Number(v) || 0)))
  return (
    <div role="group" aria-labelledby={id} className="flex flex-col gap-3 border-t border-line pt-4">
      <div className="flex flex-wrap items-center gap-2.5">
        <h3 id={id} className="m-0 text-[15px] font-semibold">
          Lower the bar after waiting
        </h3>
        {fb.suggested ? <Pill tone="idle">Suggested</Pill> : null}
      </div>
      <p className="m-0 text-[13px] text-text-2">
        {profileFallbackLead(draft, words)}{' '}
        <Link to="/settings/autopilot" hash="fallback" className="underline underline-offset-2">
          Autopilot
        </Link>{' '}
        decides when it's used.
        {fb.suggested
          ? " Worked out from the qualities above, and it follows them once saved; change anything here to make it this profile's own."
          : ''}
      </p>
      {lower.length ? (
        <fieldset className="m-0 flex flex-wrap gap-x-5 gap-y-2 border-0 p-0">
          <legend className="t-label mb-1.5">Also takes, while lowered</legend>
          {lower.map((q) => (
            <label key={q} className="flex min-h-11 items-center gap-2 text-sm phone:min-h-10">
              <input
                type="checkbox"
                className="h-5 w-5 accent-brass"
                checked={fb.allow.includes(q)}
                onChange={(e) =>
                  edit(
                    (n) =>
                      void (n.allow = e.target.checked ? [...n.allow, q] : n.allow.filter((x) => x !== q)),
                  )
                }
              />
              {qname(q)}
            </label>
          ))}
        </fieldset>
      ) : (
        <p className="m-0 t-small">Every quality is ticked above, so there is nothing lower to take.</p>
      )}
      <div className="grid max-w-[520px] grid-cols-1 gap-3 phone:grid-cols-2">
        <TextField
          label="After (days)"
          type="number"
          inputMode="numeric"
          min={1}
          max={365}
          mono
          value={fb.afterDays}
          onChange={(e) => edit((n) => void (n.afterDays = int(e.target.value, 365)))}
          help="How long a title waits in the library first."
        />
        <TextField
          label="Seeders, while lowered"
          type="number"
          inputMode="numeric"
          min={0}
          max={1000}
          mono
          value={fb.minSeeders}
          onChange={(e) => edit((n) => void (n.minSeeders = int(e.target.value, 1000)))}
          help="0: the profile's own minimum. Only a lower number changes anything."
        />
      </div>
      {fb.suggested ? null : (
        <span>
          <Button
            variant="quiet"
            size="sm"
            onClick={() => update((p) => void (p.fallback = { ...(p.fallback ?? none), suggested: true }))}
          >
            Use the suggestion
          </Button>
        </span>
      )}
    </div>
  )
}
