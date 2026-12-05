import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import type { Schemas } from '@/api/client'
import { useCreateRequest } from '@/api/household'
import { addOptionsQuery } from '@/api/titles'
import { buttonClass, cx, type ButtonSize } from '@/components/primitives'
import { SplitButton } from '@/components/v2'
import { InlineProblem } from '@/features/shell/ErrorPanel'
import { useShell } from '@/features/shell/ShellContext'
import { AddDialog, type AddTarget } from './AddDialog'

/**
 * Whether the arrow beside Add or Ask has anything behind it for this
 * account: owners and admins always (profile, folder, who, search); the
 * household for a series (its seasons), or when they are allowed several
 * profiles. With nothing to choose there is one plain button.
 */
export function useHasChoices(kind: 'film' | 'series'): boolean {
  const { admin } = useShell()
  const opts = useQuery({ ...addOptionsQuery(kind), enabled: !admin && kind === 'film' })
  if (admin || kind === 'series') return true
  return (opts.data?.profiles.length ?? 0) > 1
}

/**
 * Add (or Ask) as a split button (field notes item 56): one click adds
 * with the defaults from Profiles · Defaults, exactly as before; the arrow
 * opens "Add with…". The same button wherever a title can be added: the
 * spotlight, a preview card, a peek sheet, a title's page, search.
 */
export function AddButton({
  target,
  verb,
  size = 'md',
  onArt,
  noneLeft,
  fill,
  source = 'discover',
  follow,
  onDone,
  className,
}: {
  target: AddTarget
  /** Add for accounts approved at once, Ask for the rest. */
  verb: 'Add' | 'Ask'
  /**
   * The library already lists the title but doesn't follow it: you can't
   * add what is there, so the button says Follow (for those who add; a
   * member still asks). The same request, the same dialog.
   */
  follow?: boolean
  size?: ButtonSize
  /** On artwork: the note under it stands on the strong scrim. */
  onArt?: boolean
  /** Set when the quota for this kind is used up: says until when. */
  noneLeft?: string
  /** Fill the width it is given. */
  fill?: boolean
  source?: Schemas['NewMediaRequest']['source']
  /** Called once it is added or asked for (search goes on to the title). */
  onDone?: () => void
  className?: string
}) {
  const create = useCreateRequest()
  const [open, setOpen] = useState(false)
  const choices = useHasChoices(target.kind)
  const following = !!follow && verb === 'Add'
  const word = following ? 'Follow' : verb
  const name = verb === 'Add' ? `${word} ${target.title}` : `Ask for ${target.title}`
  const one = () =>
    create.mutate({ kind: target.kind, tmdbId: target.tmdbId, source }, { onSuccess: () => onDone?.() })
  return (
    <span
      className={cx('flex flex-col gap-2', fill ? 'items-stretch' : 'items-start', className)}
      aria-busy={create.isPending || undefined}
    >
      {noneLeft ? (
        <button
          type="button"
          aria-disabled="true"
          aria-label={name}
          className={buttonClass(onArt ? 'onart' : 'secondary', size, 'rounded-control')}
        >
          {word}
        </button>
      ) : choices ? (
        <SplitButton
          label={name}
          moreLabel={`${name} with…`}
          onClick={one}
          onMore={() => setOpen(true)}
          size={size}
          busy={create.isPending}
          fill={fill}
        >
          {word}
        </SplitButton>
      ) : (
        <button
          type="button"
          aria-label={name}
          disabled={create.isPending}
          onClick={one}
          className={buttonClass('primary', size, cx('rounded-control', fill && 'w-full'))}
        >
          {word}
        </button>
      )}
      {noneLeft ? (
        <span
          className={cx(
            'text-xs leading-snug',
            onArt ? 'rounded-chip bg-scrim-strong px-1.5 py-0.5 text-text' : 'text-text-2',
          )}
        >
          {noneLeft}
        </span>
      ) : null}
      <InlineProblem error={create.error} />
      {open ? (
        <AddDialog
          target={target}
          open
          onOpenChange={setOpen}
          verb={verb}
          follow={following}
          source={source}
          onDone={onDone}
        />
      ) : null}
    </span>
  )
}
