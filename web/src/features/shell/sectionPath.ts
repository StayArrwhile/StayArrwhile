const tops = [
  '/discover',
  '/films',
  '/series',
  '/music',
  '/forecast',
  '/activity',
  '/requests',
  '/indexers',
  '/profiles',
  '/settings',
  '/system',
]

/** The section a path belongs to ("/films/12" → "/films", the Overview → "/"), or undefined. */
export function sectionPath(path: string): string | undefined {
  if (path === '/' || path === '/overview') return '/'
  const top = '/' + (path.split('/')[1] ?? '')
  return tops.includes(top) ? top : undefined
}
