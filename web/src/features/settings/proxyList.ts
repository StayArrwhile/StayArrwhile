/** The trusted proxies list as typed: entries separated by commas or spaces. */
export function proxiesFrom(text: string): string[] {
  return text.split(/[\s,]+/).filter(Boolean)
}

/** The trusted proxies list as the field shows it. */
export function proxiesText(list: readonly string[]): string {
  return list.join(', ')
}

/** Whether two lists say the same, in the same order. */
export const sameList = (a: readonly string[], b: readonly string[]) =>
  a.length === b.length && a.every((x, i) => x === b[i])
