import { useEffect, useState } from 'react'

const KEY = 'stayarr.viewerMode'

/** The owner's viewer-mode toggle on Overview, remembered in this browser. */
export function useViewerMode(): [boolean, (v: boolean) => void] {
  const [on, setOn] = useState(() => {
    try {
      return window.localStorage.getItem(KEY) === '1'
    } catch {
      return false
    }
  })
  useEffect(() => {
    try {
      window.localStorage.setItem(KEY, on ? '1' : '0')
    } catch {
      // private mode: the toggle lasts for this visit
    }
  }, [on])
  return [on, setOn]
}
