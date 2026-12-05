// What "Empty now" did (Files and naming), in words: the files it deleted,
// and the folders they left empty (field notes item 177).

type Emptied = { removed: number; folders?: number }

const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

/** The status line under "Empty now": a symbol and the words. */
export function EmptiedNote({ result }: { result: Emptied }) {
  const files = result.removed === 0 ? 'no files' : count(result.removed, 'file', 'files')
  const folders = result.folders ? ` and ${count(result.folders, 'empty folder', 'empty folders')}` : ''
  return (
    <p role="status" className="m-0 text-[13px] text-ok">
      <span aria-hidden="true">● </span>
      {`Removed ${files}${folders}.`}
    </p>
  )
}
