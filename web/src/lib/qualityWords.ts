/**
 * A quality in plain words: "1080p web", "4K Blu-ray", "720p TV" (field
 * notes items 103 and 92, and F19's digest). A name it doesn't know comes
 * back as it is; an empty name stays empty.
 *
 * internal/quality/words.go says the same on the server; both are tested
 * against testdata/quality-words.json.
 */
export function qualityWords(name: string | undefined | null): string {
  if (!name) return ''
  const n = name.trim().toLowerCase()
  const fixed: Record<string, string> = {
    'br-disk': 'Blu-ray disc',
    brdisk: 'Blu-ray disc',
    'raw-hd': 'Raw HD TV',
    rawhd: 'Raw HD TV',
    dvdscr: 'DVD screener',
    regional: 'Regional DVD',
    cam: 'Cam',
    telesync: 'Telesync',
    ts: 'Telesync',
    telecine: 'Telecine',
    tc: 'Telecine',
    workprint: 'Workprint',
    dvd: 'DVD',
    'dvd-r': 'DVD disc',
    dvdr: 'DVD disc',
    sdtv: 'SD TV',
    unknown: 'Unknown quality',
  }
  if (fixed[n]) return fixed[n]
  const res = (r: string) => (Number(r) >= 2160 ? '4K' : `${r}p`)
  let m = /^(webdl|webrip)-(\d+)p$/.exec(n)
  if (m) return `${res(m[2] ?? '')} web`
  m = /^hdtv-(\d+)p$/.exec(n)
  if (m) return `${res(m[1] ?? '')} TV`
  m = /^remux-(\d+)p$/.exec(n) ?? /^bluray-(\d+)p remux$/.exec(n)
  if (m) return `${res(m[1] ?? '')} Blu-ray remux`
  m = /^bluray-(\d+)p$/.exec(n)
  if (m) return `${res(m[1] ?? '')} Blu-ray`
  return name
}
