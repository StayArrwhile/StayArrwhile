import { useViewerMode } from '@/features/overview/useViewerMode'
import { useShell } from '@/features/shell/ShellContext'
import { MemberHome } from './MemberHome'
import { OwnerHome } from './OwnerHome'

/**
 * Home (F25 decision 4): the page at / and /overview, for everyone.
 *
 * - The household's is their own (MemberHome).
 * - The owner's and admins' is the Overview re-ordered (OwnerHome, v0.3.3):
 *   something to watch, Needs you, the harbour board, then the rest. Their
 *   "View as the household" switch, remembered in this browser, shows the
 *   household's Home in its place.
 */
export function HomePage() {
  const { admin } = useShell()
  const [viewer, setViewer] = useViewerMode()
  if (!admin) return <MemberHome />
  if (viewer) return <MemberHome asOwner onBack={() => setViewer(false)} />
  return <OwnerHome onViewAsHousehold={() => setViewer(true)} />
}
