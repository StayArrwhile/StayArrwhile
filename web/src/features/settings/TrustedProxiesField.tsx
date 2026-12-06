import { useState } from 'react'
import { TextField } from '@/components/primitives'
import { proxiesFrom, proxiesText, sameList } from './proxyList'

/**
 * Settings · General · Security: the proxies beyond 127.0.0.1 whose
 * forwarded headers are believed, typed on one line. The text stays as
 * typed while it says the same list, and follows the list when that
 * changes from outside (Discard changes, or a save that tidied it).
 */
export function TrustedProxiesField({
  value,
  onChange,
  setBy,
  error,
}: {
  value: readonly string[]
  onChange: (list: string[]) => void
  /** The environment variable that fixes the list, if one does. */
  setBy?: string
  error?: string
}) {
  const [text, setText] = useState(() => proxiesText(value))
  const [shown, setShown] = useState<readonly string[]>(value)
  if (!sameList(shown, value)) {
    setShown(value)
    setText(proxiesText(value))
  }
  return (
    <TextField
      label="Trusted proxies"
      mono
      value={text}
      placeholder="172.18.0.0/16"
      autoComplete="off"
      spellCheck={false}
      disabled={!!setBy}
      onChange={(e) => {
        const list = proxiesFrom(e.target.value)
        setText(e.target.value)
        setShown(list)
        onChange(list)
      }}
      help={
        setBy
          ? `Set by ${setBy}. Change it where StayArrwhile is started.`
          : 'A proxy in another container or on another machine, while the switch above is on: its address, or its network, such as 172.18.0.0/16 for a Docker network. Separate several with commas. 127.0.0.1 is always trusted.'
      }
      error={error}
    />
  )
}
