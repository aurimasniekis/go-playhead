import { connectSpotify, expect, expectAccessible, expectNoPageScroll, signIn, test } from './fixtures'

// The server of this spec file runs the stand-in Spotify with a bigger account (see e2e/server.ts): 130 liked tracks
// by five artists, a 130-track playlist "Big Mix" and 59 playlists in all, so every list spans several pages of 50.
// Track i (from 0) is by artist i mod 5 (Aurora Lane, Blue Harbor, ...); "Garden" is in the title of tracks 60-69,
// so "garden" by Blue Harbor is "Brisk Garden" (61) and "Golden Garden" (66), both past the first page.

test.beforeEach(async ({ page }) => {
  await signIn(page)
  await connectSpotify(page)
})

const tracksIn = (page: import('@playwright/test').Page, name: string) => page.getByRole('list', { name }).getByRole('listitem')

async function nowPlayingIs(page: import('@playwright/test').Page, title: string) {
  await page.goto('/')
  await expect(page.getByRole('heading', { level: 2, name: title })).toBeVisible({ timeout: 15_000 })
}

test('Liked songs: search, artist filter and play-filtered cover the whole library', async ({ page }) => {
  await page.goto('/liked')
  const list = tracksIn(page, 'Liked songs')
  await expect(list).toHaveCount(50) // the first page only, until a filter is set

  const box = page.getByRole('searchbox', { name: 'Filter liked songs' })
  await box.fill('garden')
  await expect(page.getByText('10 of 130 tracks')).toBeVisible()
  await expect(list).toHaveCount(10)
  await expect(page).toHaveURL(/[?&]q=garden/)

  await page.getByRole('combobox', { name: 'Artist' }).selectOption({ label: 'Blue Harbor (2)' })
  await expect(page.getByText('2 of 130 tracks')).toBeVisible()
  await expect(list).toHaveCount(2)
  await expect(list.first()).toContainText('Brisk Garden')
  await expect(list.last()).toContainText('Golden Garden')
  await expect(page).toHaveURL(/artist=Blue(\+|%20)Harbor/)
  await expectNoPageScroll(page)
  await expectAccessible(page)

  // The filter is in the URL, so a reload keeps it.
  await page.reload()
  await expect(box).toHaveValue('garden')
  await expect(page.getByRole('combobox', { name: 'Artist' })).toHaveValue('Blue Harbor')
  await expect(list).toHaveCount(2)

  // Playing from the filtered view plays the filtered tracks, in order.
  await page.getByRole('button', { name: 'Play Brisk Garden from liked songs' }).click()
  await nowPlayingIs(page, 'Brisk Garden')
  await expect(page.getByText('Golden Garden').first()).toBeVisible({ timeout: 15_000 }) // next in the queue

  // Clearing brings the unfiltered list back.
  await page.goto('/liked?q=garden&artist=Blue+Harbor')
  await expect(list).toHaveCount(2)
  await expect(page.getByText('2 of 130 tracks')).toBeVisible() // the read is over; clearing earlier would stop it
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await expect(box).toHaveValue('')
  await expect(list).toHaveCount(130) // the pages read for the filter stay loaded
  await expect(page).not.toHaveURL(/[?&]q=/)
  await expect(page).not.toHaveURL(/artist=/)
})

test('Liked songs: an empty result says so and "/" focuses the filter', async ({ page }) => {
  await page.goto('/liked')
  await expect(tracksIn(page, 'Liked songs')).toHaveCount(50)
  await page.locator('body').press('/')
  const box = page.getByRole('searchbox', { name: 'Filter liked songs' })
  await expect(box).toBeFocused()
  await expect(page).toHaveURL(/\/liked/) // "/" did not go to Search
  await box.fill('zzzz nothing')
  await expect(page.getByText('No liked songs match')).toBeVisible()
  await expect(page.getByText('0 of 130 tracks')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Play filtered tracks' })).toBeDisabled()
  await page.getByRole('main').getByRole('button', { name: 'Clear filters' }).last().click()
  await expect(tracksIn(page, 'Liked songs')).toHaveCount(130)
})

test('Liked songs: filtering by album and a phrase in the title', async ({ page }) => {
  await page.goto('/liked')
  await page.getByRole('combobox', { name: 'Artist' }).selectOption('Aurora Lane')
  // Tracks 0, 5, 10, ... by Aurora Lane: 26 of them over three albums.
  await expect(page.getByText('26 of 130 tracks')).toBeVisible()
  await page.getByRole('combobox', { name: 'Album' }).selectOption({ index: 1 })
  await expect(tracksIn(page, 'Liked songs').first()).toBeVisible()
  const n = await tracksIn(page, 'Liked songs').count()
  expect(n).toBeGreaterThan(0)
  expect(n).toBeLessThan(26)
  // Changing the artist drops an album it does not have.
  await page.getByRole('combobox', { name: 'Artist' }).selectOption('Blue Harbor')
  await expect(page.getByRole('combobox', { name: 'Album' })).toHaveValue('')
})

test('Playlists: filter by name across pages, and by owner', async ({ page }) => {
  await page.goto('/playlists')
  const list = tracksIn(page, 'Playlists')
  await expect(list).toHaveCount(50)
  const box = page.getByRole('searchbox', { name: 'Filter playlists' })
  await box.fill('road trip')
  await expect(page.getByText('1 of 59 playlists')).toBeVisible() // "Road Trip 2024" is on the second page
  await expect(list).toHaveCount(1)
  await expect(page).toHaveURL(/q=road(\+|%20)trip/)
  await box.fill('alice') // the owner counts too
  await expect(list).toHaveCount(1)
  await box.fill('')
  await page.getByRole('combobox', { name: 'Owner' }).selectOption({ label: 'Spotify (55)' })
  await expect(list).toHaveCount(55)
  await expect(page.getByText('55 of 59 playlists')).toBeVisible()
  await expectAccessible(page)
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await expect(list).toHaveCount(59)
  await box.fill('nope nope')
  await expect(page.getByText('No playlists match')).toBeVisible()
})

test('a playlist: search, artist filter and play-filtered cover the whole playlist', async ({ page }) => {
  await page.goto('/playlists?q=big')
  await page.getByRole('button', { name: /^Big Mix/ }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Big Mix' })).toBeVisible()
  const list = tracksIn(page, 'Tracks in Big Mix')
  await expect(list).toHaveCount(50)
  await page.locator('body').press('/')
  const box = page.getByRole('searchbox', { name: 'Filter this playlist' })
  await expect(box).toBeFocused()
  await box.fill('garden')
  await expect(page.getByText('10 of 130 tracks')).toBeVisible()
  await page.getByRole('combobox', { name: 'Artist' }).selectOption({ label: 'Blue Harbor (2)' })
  await expect(list).toHaveCount(2)
  await expect(list.first()).toContainText('Brisk Garden')
  await expectNoPageScroll(page)
  await expectAccessible(page)

  await page.reload()
  await expect(box).toHaveValue('garden')
  await expect(list).toHaveCount(2)

  await page.getByRole('button', { name: 'Play Brisk Garden from this playlist' }).click()
  await nowPlayingIs(page, 'Brisk Garden')
  await expect(page.getByText('Golden Garden').first()).toBeVisible({ timeout: 15_000 })
})

for (const v of [
  { width: 430, height: 740 },
  { width: 390, height: 664 },
  { width: 320, height: 568 },
]) {
  test(`the filter fits at ${v.width}px above the mini player`, async ({ page }, info) => {
    test.skip(info.project.name !== 'phone', 'phone shapes only')
    await page.setViewportSize(v)
    await page.goto('/liked?q=garden')
    const list = tracksIn(page, 'Liked songs')
    await expect(list).toHaveCount(10)
    await expect(page.getByText('10 of 130 tracks')).toBeVisible() // the whole-list read is over
    const mini = page.getByRole('region', { name: 'Mini player' })
    await expect(mini).toBeVisible()
    await expectNoPageScroll(page)
    for (const el of [page.getByRole('searchbox', { name: 'Filter liked songs' }), page.getByRole('combobox', { name: 'Artist' }), page.getByRole('combobox', { name: 'Album' })]) {
      const r = (await el.boundingBox())!
      expect(r.x).toBeGreaterThanOrEqual(0)
      expect(r.x + r.width).toBeLessThanOrEqual(v.width)
      expect(r.height).toBeGreaterThanOrEqual(40)
    }
    // The end of the filtered list is not hidden by the bar.
    await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight))
    const last = (await list.last().boundingBox())!
    const bar = (await mini.boundingBox())!
    expect(bar.y - (last.y + last.height)).toBeGreaterThanOrEqual(16)
    await expectAccessible(page)
    // Title and artist keep room beside the duration and the buttons (the date is dropped on a phone, the duration too below 360 px).
    for (const path of ['/liked?q=garden', '/playlists/big?q=garden']) {
      await page.goto(path)
      await expect(page.getByText('10 of 130 tracks')).toBeVisible()
      const title = (await page.getByRole('listitem').filter({ hasText: 'Garden' }).first().locator('span.truncate').first().boundingBox())!
      expect(title.width, `title width on ${path}`).toBeGreaterThanOrEqual(100)
    }
  })
}
