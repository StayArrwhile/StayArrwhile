import { useReducedMotion } from 'motion/react'
import { useContext } from 'react'
import { AnimateContext } from './motion-context'

/** True when animation is allowed by both the system and the owner's setting. */
export function useMotionAllowed(): boolean {
  const reduced = useReducedMotion()
  const animate = useContext(AnimateContext)
  return animate && !reduced
}
