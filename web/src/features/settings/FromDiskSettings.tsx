import { Link } from '@tanstack/react-router'
import type { Schemas } from '@/api/client'
import { SegmentedControl } from '@/components/v2'

type MM = Schemas['MediaManagementFull']

const modes = [
  { value: 'off', label: 'Off' },
  { value: 'ask', label: 'Ask me' },
  { value: 'automatic', label: 'Automatic' },
]

/**
 * What StayArrwhile does with music and video already on disk, each Off,
 * Ask me or Automatic: Found on disk (folders no title owns, added where
 * they are) and the music inbox (unsorted music filed into Artist/Album
 * folders).
 */
export function FromDiskSettings({ s, edit }: { s: MM; edit: (p: Partial<MM>) => void }) {
  return (
    <>
      <div className="flex flex-col gap-2 border-t border-line pt-4">
        <SegmentedControl
          label="Found on disk"
          items={modes}
          value={s.foundOnDisk ?? 'ask'}
          onChange={(v) => edit({ foundOnDisk: v as MM['foundOnDisk'] })}
        />
        <p className="t-small m-0 max-w-[72ch]">
          Folders and loose files in your root folders that no title owns. Ask me lists them under{' '}
          <Link to="/library/found" className="text-brass underline underline-offset-2">
            Found on disk
          </Link>{' '}
          with a suggested match. Automatic also adds the sure ones, and never moves a file. Off doesn't look.
        </p>
      </div>
      <div className="flex flex-col gap-2 border-t border-line pt-4">
        <SegmentedControl
          label="Music inbox"
          items={modes}
          value={s.musicInbox || 'off'}
          onChange={(v) => edit({ musicInbox: v as MM['musicInbox'] })}
        />
        <p className="t-small m-0 max-w-[72ch]">
          Unsorted music dropped into the <span className="font-mono">_inbox</span> folder in your music
          folder is identified on MusicBrainz and filed into Artist/Album folders, named by your music
          pattern. Ask me shows each album in the{' '}
          <Link to="/music/inbox" className="text-brass underline underline-offset-2">
            Music inbox
          </Link>{' '}
          with where its files would go, and files it when you say. Automatic files the sure ones and asks
          about the rest. Nothing is ever filed over another file, and Undo puts an album back. Off
          doesn&apos;t look.
        </p>
      </div>
    </>
  )
}
