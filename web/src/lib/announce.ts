let region: HTMLElement | null = null

function liveRegion(): HTMLElement {
  if (region && document.body.contains(region)) return region
  region = document.createElement('div')
  region.setAttribute('role', 'status')
  region.setAttribute('aria-live', 'polite')
  region.className = 'sr-only'
  region.dataset.announcer = ''
  document.body.appendChild(region)
  return region
}

/**
 * Says something politely to screen readers through one shared live region
 * (a busy button's "Adding…", field notes item 6). One region for the whole
 * page, so it never doubles up with a form's own status messages.
 */
export function announce(text: string) {
  if (typeof document === 'undefined') return
  const r = liveRegion()
  r.textContent = ''
  // A fresh change after the region exists is what screen readers announce.
  window.setTimeout(() => {
    r.textContent = text
  }, 60)
}
