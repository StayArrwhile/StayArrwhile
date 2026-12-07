import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'
import { ApiError } from '@/api/client'
import {
  autopilotSettingsQuery,
  diskStagesQuery,
  useCheckVPN,
  useSaveAutopilot,
  vpnQuery,
  type AutopilotSettings,
  type DiskStage,
} from '@/api/autopilot'
import { Button, StatusText, SwitchRow, TextField, type Tone } from '@/components/primitives'
import {
  OnThisPageLayout,
  Page,
  PageHead,
  Pill,
  SegmentedControl,
  SettingsGroup,
  Skeleton,
} from '@/components/v2'
import { ErrorPanel, InlineProblem } from '@/features/shell/ErrorPanel'
import { PlaceIcon } from '@/features/shell/pageIcons'
import { usePageTitle } from '@/features/shell/usePageTitle'
import { formatBytes } from '@/lib/format'
import { fitModeItems, modeItems, vpnModeItems, vpnWords } from '@/features/autopilot/words'

type Group = keyof AutopilotSettings

const modeWords: Record<string, string> = { off: 'Off', ask: 'Ask me', warn: 'Warn only', auto: 'Automatic' }

/**
 * Settings · Autopilot (v0.4.0): what StayArrwhile fixes by itself. The
 * stalled-download rescue (F8), self-healing held-up imports (F13) and the
 * VPN guard (F15), each Off, Ask me (or Warn only) or Automatic, each step
 * written to Activity with its reason. The manual path stays: Remove, Try
 * again and Pause are still on every download.
 */
export function AutopilotPage() {
  usePageTitle('Autopilot')
  const q = useQuery(autopilotSettingsQuery)
  const d = q.data
  // Every group's mode: how many are on is said out of these, so a new
  // group can't leave the total behind.
  const modes = d
    ? [
        d.stalled.mode,
        d.size.mode,
        d.imports.mode,
        d.vpn.mode,
        d.leftovers.mode,
        d.fallback.mode,
        d.disk.mode,
        d.fit.mode,
      ]
    : []
  const on = modes.filter((m) => m !== 'off').length
  return (
    <Page>
      <PageHead
        title="Autopilot"
        icon={<PlaceIcon path="/settings/autopilot" size={26} />}
        lede={
          <>
            What StayArrwhile fixes by itself, and how far it may go. Every step it takes is in{' '}
            <Link to="/activity" hash="autopilot" className="underline underline-offset-2">
              Activity
            </Link>{' '}
            with its reason, and anything it can't fix waits for you in Needs you with what it tried.{' '}
            {d ? (
              <StatusText tone={on ? 'ok' : 'idle'}>
                {on} of {modes.length} on
              </StatusText>
            ) : null}
          </>
        }
        saves="Each group saves on its own."
      />
      {q.error ? (
        <ErrorPanel error={q.error} onRetry={() => void q.refetch()} />
      ) : !d ? (
        <Skeleton shape="text" />
      ) : (
        <Groups initial={d} />
      )}
    </Page>
  )
}

function Groups({ initial }: { initial: AutopilotSettings }) {
  const [f, setF] = useState<AutopilotSettings>(initial)
  const [ipCheck, setIpCheck] = useState(initial.vpn.ipCheckUrl !== '')
  const save = useSaveAutopilot()
  const [saving, setSaving] = useState<Group | null>(null)
  const err = save.error instanceof ApiError ? save.error : null
  const saveGroup = (g: Group) => {
    setSaving(g)
    // Only this group's changes: the others keep what is stored. `initial`
    // is the live settings (a save writes its answer there, and another
    // device's change arrives there too), never an earlier save's answer,
    // which would put back what someone else changed since (137 W1-14).
    const base = initial
    save.mutate({ ...base, [g]: f[g] }, { onSuccess: (s) => setF((cur) => ({ ...cur, [g]: s[g] })) })
  }
  const actions = (g: Group) => (
    <>
      <Button variant="primary" busy={save.isPending && saving === g} onClick={() => saveGroup(g)}>
        Save
      </Button>
      {save.isSuccess && saving === g ? (
        <span role="status" className="t-small text-ok">
          <span aria-hidden="true">● </span>Saved
        </span>
      ) : null}
      {saving === g ? (
        <InlineProblem error={save.error && !err?.problem.fields?.length ? save.error : null} />
      ) : null}
    </>
  )
  const st = f.stalled
  const set = <G extends Group>(g: G, v: Partial<AutopilotSettings[G]>) =>
    setF({ ...f, [g]: { ...f[g], ...v } })
  const num = (v: string) => (v === '' ? 0 : Number(v))
  return (
    <OnThisPageLayout
      items={[
        { id: 'stalled', label: 'Stuck downloads' },
        { id: 'size', label: 'Sizes the indexer got wrong' },
        { id: 'imports', label: 'Held-up imports' },
        { id: 'vpn', label: 'VPN guard' },
        { id: 'leftovers', label: 'Left in the download folder' },
        { id: 'fallback', label: 'Lower the bar' },
        { id: 'disk', label: 'Save disk space' },
        { id: 'fit', label: "Files that don't fit" },
      ]}
    >
      <SettingsGroup
        id="stalled"
        title="Stuck downloads"
        status={<ModePill mode={initial.stalled.mode} />}
        help={
          <>
            A torrent with no seeders, stuck fetching its metadata, or crawling below a speed floor for too
            long is removed from the client with its data, blocklisted, and searched for again. Ask me puts
            each one in Needs you first. After the most tries for one title, it stops and asks.
          </>
        }
        actions={actions('stalled')}
      >
        <SegmentedControl
          label="Stuck downloads"
          items={[...modeItems]}
          value={st.mode}
          onChange={(m) => set('stalled', { mode: m })}
        />
        <Rules>
          <TextField
            label="No seeders for (min)"
            type="number"
            help="0 turns this rule off."
            value={String(st.noSeedersMin)}
            onChange={(e) => set('stalled', { noSeedersMin: num(e.target.value) })}
            error={err?.field('stalled.noSeedersMin')}
          />
          <TextField
            label="Fetching metadata for (min)"
            type="number"
            help="A magnet that never finds its metadata."
            value={String(st.metadataMin)}
            onChange={(e) => set('stalled', { metadataMin: num(e.target.value) })}
            error={err?.field('stalled.metadataMin')}
          />
          <TextField
            label="Speed floor (KB/s)"
            type="number"
            help="0 turns the speed rule off."
            value={String(st.slowKBps)}
            onChange={(e) => set('stalled', { slowKBps: num(e.target.value) })}
            error={err?.field('stalled.slowKBps')}
          />
          <TextField
            label="Below the floor for (min)"
            type="number"
            value={String(st.slowMin)}
            onChange={(e) => set('stalled', { slowMin: num(e.target.value) })}
            error={err?.field('stalled.slowMin')}
          />
          <TextField
            label="Grace for new downloads (min)"
            type="number"
            help="The clocks start this long after a grab."
            value={String(st.graceMin)}
            onChange={(e) => set('stalled', { graceMin: num(e.target.value) })}
            error={err?.field('stalled.graceMin')}
          />
          <TextField
            label="Most rescues per title (30 days)"
            type="number"
            value={String(st.maxTries)}
            onChange={(e) => set('stalled', { maxTries: num(e.target.value) })}
            error={err?.field('stalled.maxTries')}
          />
        </Rules>
        <SwitchRow
          title="Never for private trackers"
          help="Their torrents count towards your ratio, and one removed there can't always be got back."
          checked={st.skipPrivate}
          onCheckedChange={(v) => set('stalled', { skipPrivate: v })}
        />
      </SettingsGroup>

      <SettingsGroup
        id="size"
        title="Sizes the indexer got wrong"
        status={<ModePill mode={initial.size.mode} />}
        help={
          <>
            An indexer's page can show the wrong size, and a release your profile turns down at its real size
            gets grabbed. Once the download client says how big a download really is, it is checked against
            its profile again, and one the profile refuses is stopped before it downloads. Automatic removes
            it with its data, blocklists the release and searches again: it's your own profile refusing it.
            After three of one title in 30 days, for a private tracker's torrent when Stuck downloads leaves
            those alone, or for one you grabbed by hand, it asks instead. Ask me pauses it and asks in Needs
            you. Off leaves it to the import, which checks every file.
          </>
        }
        actions={actions('size')}
      >
        <SegmentedControl
          label="Sizes the indexer got wrong"
          items={[...modeItems]}
          value={f.size.mode}
          onChange={(m) => set('size', { mode: m })}
        />
      </SettingsGroup>

      <SettingsGroup
        id="imports"
        title="Held-up imports"
        status={<ModePill mode={initial.imports.mode} />}
        help={
          <>
            Causes it knows are fixed by itself: files the client moved or is still copying, a copy that
            stalled, a subtitle provider that keeps refusing. It tries again a few times, a little later each
            time, and only what it can't fix reaches Needs you, with what it tried. Ask me leaves each try to
            you.
          </>
        }
        actions={actions('imports')}
      >
        <SegmentedControl
          label="Held-up imports"
          items={[...modeItems]}
          value={f.imports.mode}
          onChange={(m) => set('imports', { mode: m })}
        />
        <TextField
          label="Most tries per import"
          type="number"
          value={String(f.imports.maxTries)}
          onChange={(e) => set('imports', { maxTries: num(e.target.value) })}
          error={err?.field('imports.maxTries')}
          fieldClassName="max-w-[260px]"
        />
      </SettingsGroup>

      <SettingsGroup
        id="vpn"
        title="VPN guard"
        status={<VPNPill />}
        help={
          <>
            If the VPN drops, torrents would carry on over your own connection. The guard pauses every torrent
            in the client while the VPN is down and resumes exactly those once it is back. It looks on this
            box and asks the download client; nothing outside is asked unless you add an address check below.
          </>
        }
        actions={
          <>
            {actions('vpn')}
            <CheckNow />
          </>
        }
      >
        <SegmentedControl
          label="VPN guard"
          items={[...vpnModeItems]}
          value={f.vpn.mode}
          onChange={(m) => set('vpn', { mode: m })}
        />
        <VPNChecks />
        <SwitchRow
          title="Watch the client's network interface"
          help="qBittorrent bound to the VPN's interface (Advanced · Network interface): if that interface goes or loses its address, the VPN is down."
          checked={f.vpn.clientInterface}
          onCheckedChange={(v) => set('vpn', { clientInterface: v })}
        />
        <TextField
          label="An interface on this box that must be up"
          mono
          placeholder="wg0"
          help="When StayArrwhile shares the VPN's network (the same container network). Leave empty if not."
          value={f.vpn.interface}
          onChange={(e) => set('vpn', { interface: e.target.value })}
          error={err?.field('vpn.interface')}
          fieldClassName="max-w-[360px]"
        />
        <SwitchRow
          title="Also check the public address"
          help="Calls an address you choose for the public IP StayArrwhile is seen from, and compares it with your home address. It is the only outside call the guard makes, and it is listed on the privacy page."
          checked={ipCheck}
          onCheckedChange={(on) => {
            setIpCheck(on)
            if (!on) set('vpn', { ipCheckUrl: '', homeIp: '' })
          }}
        />
        {ipCheck ? (
          <>
            <TextField
              label="Address that answers with your public IP"
              mono
              placeholder="https://ip.example.org"
              value={f.vpn.ipCheckUrl}
              onChange={(e) => set('vpn', { ipCheckUrl: e.target.value })}
              error={err?.field('vpn.ipCheckUrl')}
            />
            <TextField
              label="Your home address without the VPN"
              mono
              placeholder="203.0.113.7"
              value={f.vpn.homeIp}
              onChange={(e) => set('vpn', { homeIp: e.target.value })}
              error={err?.field('vpn.homeIp')}
              fieldClassName="max-w-[360px]"
            />
          </>
        ) : null}
        <TextField
          label="Look every (seconds)"
          type="number"
          value={String(f.vpn.checkS)}
          onChange={(e) => set('vpn', { checkS: num(e.target.value) })}
          error={err?.field('vpn.checkS')}
          fieldClassName="max-w-[260px]"
        />
      </SettingsGroup>

      <SettingsGroup
        id="leftovers"
        title="Left in the download folder"
        status={<ModePill mode={initial.leftovers.mode} />}
        help={
          <>
            Files and folders in the download folders that no download in the client matches: a client that
            removed a torrent by itself leaves its files behind. Ask me lists them in Activity, with Remove
            and Remove all imported. Automatic also deletes the imported ones, whose files the library has its
            own copy of. Partial downloads and anything it doesn't know are never deleted by themselves.
          </>
        }
        actions={actions('leftovers')}
      >
        <SegmentedControl
          label="Left in the download folder"
          items={[...modeItems]}
          value={f.leftovers.mode}
          onChange={(m) => set('leftovers', { mode: m })}
        />
      </SettingsGroup>

      <SettingsGroup
        id="fallback"
        title="Lower the bar"
        status={<ModePill mode={initial.fallback.mode} />}
        help={
          <>
            A wanted title that has waited its profile's fallback time with nothing the profile takes settles
            for a step lower, such as 720p for a 1080p profile or fewer seeders, and upgrades once a release
            the profile wants turns up. Ask me asks once per profile, naming the titles. What each profile
            settles for, and after how long, is in{' '}
            <Link to="/settings/profiles" className="underline underline-offset-2">
              Profiles
            </Link>
            ; every title page has Lower the bar by hand.
          </>
        }
        actions={actions('fallback')}
      >
        <SegmentedControl
          label="Lower the bar"
          items={[...modeItems]}
          value={f.fallback.mode}
          onChange={(m) => set('fallback', { mode: m })}
        />
      </SettingsGroup>

      <SettingsGroup
        id="disk"
        title="Save disk space"
        status={<ModePill mode={initial.disk.mode} />}
        help={
          <>
            As a root folder fills up, it first prefers much smaller releases of the same quality, then pauses
            upgrades, so the room left goes to titles you don't have yet. The storm forecast starts the first
            step early, and it goes back to normal once there's room. Ask me asks for each folder. At the
            free-space floor in{' '}
            <Link to="/settings/media" className="underline underline-offset-2">
              Media management
            </Link>{' '}
            grabs stop whatever this says.
          </>
        }
        actions={actions('disk')}
      >
        <SegmentedControl
          label="Save disk space"
          items={[...modeItems]}
          value={f.disk.mode}
          onChange={(m) => set('disk', { mode: m })}
        />
        <Rules>
          <TextField
            label="Prefer smaller releases below (GB free)"
            type="number"
            help="0: three times the free-space floor."
            value={String(f.disk.smallerBelowGb)}
            onChange={(e) => set('disk', { smallerBelowGb: num(e.target.value) })}
            error={err?.field('disk.smallerBelowGb')}
          />
          <TextField
            label="Pause upgrades below (GB free)"
            type="number"
            help="0: twice the free-space floor."
            value={String(f.disk.upgradesBelowGb)}
            onChange={(e) => set('disk', { upgradesBelowGb: num(e.target.value) })}
            error={err?.field('disk.upgradesBelowGb')}
          />
        </Rules>
        <SwitchRow
          title="Pause upgrades now"
          help="Everywhere, whatever the choice above, until you turn it off. Titles with no file are still grabbed."
          checked={f.disk.pauseUpgrades}
          onCheckedChange={(v) => set('disk', { pauseUpgrades: v })}
        />
        <DiskStages />
      </SettingsGroup>

      <SettingsGroup
        id="fit"
        title="Files that don't fit"
        status={<ModePill mode={initial.fit.mode} />}
        help={
          <>
            A film's or an episode's file that breaks its profile as the profile stands today: a size format
            or a format like Upscaled scoring it under the minimum, a size well over its quality's limit, or a
            quality above anything the profile takes. Ask me tells you in Needs you, with one card naming them
            and a link to them; Off says nothing. Films and Series filter on them, and every title page has
            Replace and Keep this file. Replacing many at once, or by itself, comes in a later release.
          </>
        }
        actions={actions('fit')}
      >
        <SegmentedControl
          label="Files that don't fit"
          items={[...fitModeItems]}
          value={f.fit.mode}
          onChange={(m) => set('fit', { mode: m })}
        />
      </SettingsGroup>
    </OnThisPageLayout>
  )
}

function Rules({ children }: { children: ReactNode }) {
  return <div className="grid max-w-[640px] grid-cols-1 gap-3 phone:grid-cols-2">{children}</div>
}

function ModePill({ mode }: { mode: string }) {
  const tone: Tone = mode === 'off' ? 'idle' : mode === 'auto' ? 'ok' : 'warn'
  return <Pill tone={tone}>{modeWords[mode] ?? mode}</Pill>
}

/** What each of the guard's ways of telling saw, with a symbol and a word. */
function VPNChecks() {
  const v = useQuery(vpnQuery)
  const checks = v.data?.checks ?? []
  if (!checks.length) return null
  const word: Record<string, { tone: Tone; text: string }> = {
    up: { tone: 'ok', text: 'Up' },
    down: { tone: 'warn', text: 'Down' },
    unknown: { tone: 'idle', text: "Can't tell" },
  }
  return (
    <ul aria-label="What the VPN guard saw" className="m-0 flex list-none flex-col gap-1.5 p-0">
      {checks.map((c) => {
        const w = word[c.state] ?? word.unknown!
        return (
          <li key={c.name} className="flex flex-wrap items-baseline gap-x-2.5 text-sm">
            <StatusText tone={w.tone}>{w.text}</StatusText>
            <span className="font-semibold">{c.name}</span>
            <span className="text-text-2 [overflow-wrap:anywhere]">{c.detail}</span>
          </li>
        )
      })}
    </ul>
  )
}

/** What Save disk space does in each root folder now, with a symbol and a word. */
function DiskStages() {
  const q = useQuery(diskStagesQuery)
  const roots = q.data ?? []
  if (!roots.length) return null
  return (
    <ul aria-label="Each root folder now" className="m-0 flex list-none flex-col gap-1.5 p-0">
      {roots.map((r) => {
        const w = diskWord(r)
        return (
          <li key={r.rootId} className="flex flex-wrap items-baseline gap-x-2.5 text-sm">
            <StatusText tone={w.tone}>{w.text}</StatusText>
            <span className="font-mono [overflow-wrap:anywhere]">{r.path}</span>
            <span className="text-text-2">
              {r.free < 0 ? "Free space: can't tell" : `${formatBytes(r.free)} free`}
              {r.why ? ` · ${r.why}` : ''}
            </span>
          </li>
        )
      })}
    </ul>
  )
}

function diskWord(r: DiskStage): { tone: Tone; text: string } {
  if (r.stage === 'paused') return { tone: 'warn', text: 'Upgrades paused' }
  if (r.stage === 'smaller') return { tone: 'progress', text: 'Smaller releases' }
  if (r.waiting) return { tone: 'warn', text: 'Filling up: asked you' }
  return { tone: 'ok', text: 'Normal' }
}

function VPNPill() {
  const v = useQuery(vpnQuery)
  const w = vpnWords(v.data)
  return <Pill tone={w.tone}>{w.text}</Pill>
}

function CheckNow() {
  const check = useCheckVPN()
  return (
    <>
      <Button variant="secondary" busy={check.isPending} onClick={() => check.mutate()}>
        Check now
      </Button>
      {check.data ? (
        <span role="status" className="t-small">
          {check.data.reason}
        </span>
      ) : null}
      <InlineProblem error={check.error} />
    </>
  )
}
