import type { ReactNode } from 'react'
import { AnimateContext } from './motion-context'

/** Provides the owner's "Animate dials and rails" setting. */
export function MotionPreference({ animate, children }: { animate: boolean; children: ReactNode }) {
  return <AnimateContext.Provider value={animate}>{children}</AnimateContext.Provider>
}
