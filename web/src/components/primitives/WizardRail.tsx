import { cx } from './cx'

export type StepState = 'done' | 'current' | 'todo' | 'later'

export interface WizardStep {
  label: string
  state: StepState
}

export interface WizardRailProps {
  steps: WizardStep[]
  onSelect?: (index: number) => void
  label?: string
}

const stateWord: Record<StepState, string> = {
  done: '✓ Done',
  current: '● In progress',
  todo: '○ To do',
  later: '○ Arrives later',
}

/** Numbered wizard steps with done / current / upcoming states. */
export function WizardRail({ steps, onSelect, label = 'Setup steps' }: WizardRailProps) {
  return (
    <nav aria-label={label} className="flex flex-col gap-0.5">
      <span className="type-label px-2.5 pb-1.5">Steps</span>
      <ol className="m-0 flex list-none flex-col gap-0.5 p-0">
        {steps.map((s, i) => {
          const cur = s.state === 'current'
          const done = s.state === 'done'
          return (
            <li key={s.label}>
              <button
                type="button"
                aria-current={cur ? 'step' : undefined}
                onClick={() => onSelect?.(i)}
                className={cx(
                  'flex min-h-14 w-full items-center gap-3 rounded-md border-0 px-2.5 py-1.5 text-left font-sans',
                  cur ? 'bg-panel-active' : 'bg-transparent hover:bg-panel',
                  cur || done ? 'text-text' : 'text-text-2',
                )}
              >
                <span
                  aria-hidden="true"
                  className={cx(
                    'box-border flex h-7 w-7 flex-none items-center justify-center rounded-full border font-mono text-[13px] font-semibold',
                    cur && 'border-brass bg-brass text-brass-ink',
                    done && 'border-teal text-teal',
                    !cur && !done && 'border-line-strong text-text-2',
                  )}
                >
                  {done ? '✓' : i + 1}
                </span>
                <span className="flex min-w-0 flex-1 flex-col gap-px">
                  <span className="text-sm font-semibold leading-tight">{s.label}</span>
                  <span
                    className={cx(
                      'font-mono text-[11px] tracking-[0.06em]',
                      done ? 'text-teal' : cur ? 'text-brass' : 'text-muted',
                    )}
                  >
                    {stateWord[s.state]}
                  </span>
                </span>
              </button>
            </li>
          )
        })}
      </ol>
    </nav>
  )
}
