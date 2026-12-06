import { expect, test, type Page } from '@playwright/test'
import { axe, call, ensureProfile, login } from './helpers'

// Activity's "Left in the download folder" (#91): an imported leftover
// that can't go yet says why and until when; Remove all imported says what
// it kept and why, not "Freed 0 B"; and the section says when it last
// looked, so Look again visibly does something.
//
// The scene is this spec's own: Cormorant Tally (the fake TMDB's 812033)
// has one release no other title shares (cmd/stayarrwhile fakes). The spec
// adds it, lets it import, then has the fake qBittorrent forget its torrent
// with its files kept, as qBittorrent's share limit does. Its file is
// dated by the real clock, ahead of the server's fixture clock, so it
// waits. The spec removes the leftover at the end and gives the torrent back.

const film = { tmdbId: 812033, title: 'Cormorant Tally' }
const release = 'Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY'
const qbit = `http://${process.env.E2E_FAKES_HOST ?? '127.0.0.1'}:7705`

type Leftover = { path: string; name: string; kind: string; wait?: string; note: string }

async function leftovers(page: Page, fresh = true) {
  return call<{ items: Leftover[]; checkedAt: number }>(page, 'GET', `/downloads/leftovers?fresh=${fresh}`)
}

test('Left in the download folder: a waiting leftover says why, and Remove all says what it kept', async ({
  page,
}) => {
  test.setTimeout(240_000)
  await login(page)
  // A profile of the spec's own that takes the release (as v033-flights).
  const own = await ensureProfile(page, 'E2E films', 'Any')
  const added = await call<{ id: number }>(page, 'POST', '/films', {
    tmdbId: film.tmdbId,
    profileId: own.id,
    monitored: true,
    search: true,
  })
  await expect
    .poll(
      async () => {
        const h = await call<{ items: Array<{ event: string }> }>(
          page,
          'GET',
          `/history?itemKind=film&itemId=${added.id}&event=imported`,
        )
        return h.items.length
      },
      { message: `${film.title} imported`, timeout: 180_000 },
    )
    .toBeGreaterThan(0)

  // The client forgets the torrent and keeps its file: a leftover the
  // library has its own copy of, so "imported".
  const forgot = await page.request.post(`${qbit}/_fake/forget?name=${encodeURIComponent(release)}`)
  expect(forgot.status(), 'the fake client forgot the torrent').toBe(204)
  let mine: Leftover | undefined
  let removed = false
  try {
    await expect
      .poll(
        async () => {
          mine = (await leftovers(page)).items.find((l) => l.name.startsWith(release))
          return mine?.kind
        },
        { message: `${release} left in the download folder`, timeout: 30_000 },
      )
      .toBe('imported')
    expect(mine!.wait, 'an imported leftover dated ahead of the clock waits, and says why').toBeTruthy()

    await page.setViewportSize({ width: 1440, height: 1000 })
    // "Looked … ago" counts from the server's clock (the fixtures' day), so
    // the browser's Date reads the server's now; its timers run as usual.
    const serverNow = (await leftovers(page)).checkedAt
    await page.clock.setFixedTime(new Date(serverNow))
    await page.goto('/activity')
    const list = page.getByRole('list', { name: 'Left in the download folder' })
    const row = list.getByRole('listitem').filter({ hasText: mine!.name })
    await expect(row).toContainText('Imported')
    await expect(row).toContainText('Waits')
    await expect(row).toContainText(mine!.wait!)
    // When it last looked, and Look again looks.
    const section = page.getByRole('region', { name: 'Left in the download folder' })
    await expect(section.getByRole('status').filter({ hasText: 'Looked just now' })).toBeVisible()
    const before = (await leftovers(page)).checkedAt
    await section.getByRole('button', { name: 'Look again' }).click()
    await expect(section.getByRole('status').filter({ hasText: 'Looked just now' })).toBeVisible()
    // The look the button made (a look from the last two minutes is reused).
    expect((await leftovers(page, false)).checkedAt, 'Look again looked').toBeGreaterThan(before)

    // Remove all imported keeps it, and says why, in words. The button
    // removes every imported leftover that may go, and other specs' aren't
    // this spec's to remove; but every file the fakes write is dated by the
    // real clock, ahead of the server's, so in a lane every imported
    // leftover waits and the button removes none. Said first, so a lane
    // where that stops being true fails here rather than losing files.
    const imported = (await leftovers(page)).items.filter((l) => l.kind === 'imported')
    expect(
      imported.filter((l) => !l.wait).map((l) => l.name),
      'imported leftovers that may go now (Remove all imported would delete them)',
    ).toEqual([])
    await section.getByRole('button', { name: /^Remove all imported/ }).click()
    const said = section.getByRole('status').filter({ hasText: 'Nothing removed yet' })
    await expect(said).toContainText(`${mine!.name}: ${mine!.wait}.`)
    await expect(section).not.toContainText('Freed 0 B')
    await expect(row).toBeVisible()
    await axe(page, '/activity with a waiting leftover')

    // Its own Remove asks first and doesn't wait.
    await row.getByRole('button', { name: `Remove ${mine!.name}` }).click()
    const ask = page.getByRole('alertdialog', { name: `Remove ${mine!.name}?` })
    // Its answer first: while the dialog is open the page behind it is
    // hidden from the accessibility tree, so the row "is hidden" at once,
    // and a look then could still find the folder being deleted.
    const answered = page.waitForResponse(
      (r) =>
        r.request().method() === 'POST' &&
        new URL(r.url()).pathname.endsWith('/api/v1/downloads/leftovers/remove'),
    )
    await ask.getByRole('button', { name: 'Remove', exact: true }).click()
    const answer = await answered
    expect(answer.status(), `Remove: ${answer.status()} ${await answer.text()}`).toBe(200)
    await expect(ask).toBeHidden()
    await expect(row).toBeHidden()
    expect((await leftovers(page)).items.find((l) => l.name.startsWith(release))).toBeUndefined()
    removed = true
  } finally {
    // Nothing left behind for the lane's later specs: had the spec stopped
    // before its Remove, the torrent comes back, and the file is its own
    // again rather than a leftover dated ahead of the clock.
    if (!removed) await page.request.post(`${qbit}/_fake/remember?name=${encodeURIComponent(release)}`)
  }
})
