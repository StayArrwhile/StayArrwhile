import type { Definition } from '@/api/indexers'
import { SelectBox, SwitchLine, TextBox } from '@/components/v2'
import { plainText } from './picker'

/** Words for Prowlarr's notes that come without any (`info_cookie` and the like). */
const notes: Record<string, { label: string; text: string } | null> = {
  // Said by the Add indexer screen's "what it needs" (item 62).
  info_flaresolverr: null,
  info_cookie: {
    label: 'How to get the cookie',
    text: 'Sign in to the site in your browser, open its developer tools (F12), and on the Network tab copy the Cookie header of any page.',
  },
  info_useragent: {
    label: 'How to get the User-Agent',
    text: 'In the same place as the cookie, copy the User-Agent header of the browser you signed in with.',
  },
  info_category_8000: {
    label: 'About the categories',
    text: "When the site doesn't say what a result is, it is listed under Other.",
  },
}

/**
 * The settings a Cardigann definition asks for (username, cookie, sort…),
 * as version 2 fields. With `cookie`, a site whose sign-in shows a captcha
 * also gets a Cookie field: the cookie from the owner's browser stands in
 * for the sign-in (field notes item 62).
 */
export function DefinitionFields({
  def,
  values,
  secretsSet = [],
  onChange,
  cookie,
}: {
  def: Definition
  values: Record<string, string>
  secretsSet?: string[]
  onChange: (v: Record<string, string>) => void
  cookie?: { value: string; onChange: (v: string) => void }
}) {
  const set = (k: string, v: string) => onChange({ ...values, [k]: v })
  const captchaCookie = def.captcha && def.login !== 'cookie' && cookie
  return (
    <>
      {def.captcha && !captchaCookie ? (
        <p className="m-0 text-[13px] text-warn">
          <span aria-hidden="true">▲ </span>This site shows a captcha at sign-in, which StayArrwhile can't
          answer. If the test asks for it, sign in in your browser and use the site's cookie.
        </p>
      ) : null}
      {def.settings.map((s) => {
        if (s.type === 'info' || s.type.startsWith('info_')) {
          const note = s.type in notes ? notes[s.type] : { label: s.label, text: plainText(s.default) }
          if (!note || !note.text) return null
          return (
            <p key={s.name} className="m-0 flex flex-col gap-0.5 text-[13px] leading-snug text-text-2">
              <span className="t-label">{note.label}</span>
              {note.text}
            </p>
          )
        }
        if (s.type === 'checkbox') {
          const v = values[s.name] ?? s.default
          return (
            <SwitchLine
              key={s.name}
              title={s.label}
              checked={v === 'true' || v === 'True' || v === '1'}
              onCheckedChange={(on) => set(s.name, on ? 'true' : 'false')}
            />
          )
        }
        if (s.type === 'select' && s.options.length > 0) {
          return (
            <SelectBox
              key={s.name}
              label={s.label}
              value={values[s.name] ?? s.default}
              onChange={(e) => set(s.name, e.target.value)}
              options={s.options.map((o) => ({ value: o.value, label: o.label }))}
            />
          )
        }
        return (
          <TextBox
            key={s.name}
            label={s.label}
            type={s.secret ? 'password' : 'text'}
            autoComplete="off"
            mono={s.secret}
            placeholder={s.secret && secretsSet.includes(s.name) ? 'unchanged (set)' : undefined}
            value={values[s.name] ?? (s.secret ? '' : s.default)}
            onChange={(e) => set(s.name, e.target.value)}
          />
        )
      })}
      {captchaCookie ? (
        <TextBox
          label="Cookie"
          type="password"
          autoComplete="off"
          mono
          placeholder="uid=…; pass=…"
          value={cookie.value}
          onChange={(e) => cookie.onChange(e.target.value)}
          help={`${def.name} shows a captcha at sign-in, which StayArrwhile can't answer: sign in there in your browser and paste the site's cookie here. It is used in place of signing in.`}
        />
      ) : null}
    </>
  )
}
