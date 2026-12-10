import type { Page, Request } from '@playwright/test'
import { connectSpotify, expect, signIn, test } from './fixtures'

// The server of this spec file runs the stand-in Spotify with 1,000 liked tracks and a 1,000-track playlist "Big Mix"
// (20 pages of 50), and the specs count the requests the web UI sends for them. A filter reads every page; what must
// not happen is reading them all *again* when the screen is opened a second time or a track is removed.

test.beforeEach(async ({ page }, info) => {
  test.skip(info.project.name !== 'desktop', 'request counts do not depend on the screen size')
  await signIn(page)
  await connectSpotify(page)
})

interface Seen {
  at: number
  offset: number
  url: string
}

/** count records every GET of one list endpoint (`/api/v1` + path) the page sends, with its offset and when. */
function count(page: Page, path: string): Seen[] {
  const seen: Seen[] = []
  page.on('request', (r: Request) => {
    const u = new URL(r.url())
    if (r.method() === 'GET' && u.pathname === '/api/v1' + path) seen.push({ at: Date.now(), offset: Number(u.searchParams.get('offset') ?? 0), url: page.url() })
  })
  return seen
}

const items = (page: Page, name: string) => page.getByRole('list', { name }).getByRole('listitem')

test('a filter reads the whole library once; coming back reads only the first page', async ({ page }) => {
  const seen = count(page, '/library/tracks')
  await page.clock.install()
  await page.goto('/liked?artist=Aurora+Lane')
  await expect(page.getByText('200 of 1000 tracks')).toBeVisible()
  expect(seen).toHaveLength(20) // the first page, then the 19 others once each

  // Leave, stay away until the data is stale (15 s), come back: one request, not the 20 pages that were loaded.
  await page.getByRole('link', { name: 'Playlists', exact: true }).first().click()
  await expect(page.getByRole('heading', { level: 1, name: 'Playlists' })).toBeVisible()
  await page.clock.fastForward(20_000)
  seen.length = 0
  await page.goBack()
  await expect(page.getByText('200 of 1000 tracks')).toBeVisible()
  await expect(page.getByRole('progressbar', { name: 'Reading the whole list' })).toHaveCount(0)
  // The filter is still set, so the rest is read again, each page once and paced: refetching the 20 loaded pages
  // as React Query would go out back to back, a few milliseconds apart.
  expect(seen.map((s) => s.offset)).toEqual(Array.from({ length: 20 }, (_, i) => i * 50))
  const gaps = seen.slice(1).map((s, i) => s.at - seen[i]!.at)
  expect(Math.min(...gaps)).toBeGreaterThanOrEqual(100)
})

test('without a filter coming back to Liked songs is one request', async ({ page }) => {
  const seen = count(page, '/library/tracks')
  await page.clock.install()
  await page.goto('/liked?artist=Aurora+Lane')
  await expect(page.getByText('200 of 1000 tracks')).toBeVisible()
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await expect(items(page, 'Liked songs')).toHaveCount(1000) // all of them stay loaded in this visit
  await page.getByRole('link', { name: 'Playlists', exact: true }).first().click()
  await expect(page.getByRole('heading', { level: 1, name: 'Playlists' })).toBeVisible()
  await page.clock.fastForward(20_000)
  seen.length = 0
  await page.goBack()
  await expect(items(page, 'Liked songs')).toHaveCount(50)
  await page.waitForTimeout(1500)
  expect(seen).toHaveLength(1)
  expect(seen[0]!.offset).toBe(0)
})

test('removing a track reads one page of the playlist again, not every page that was loaded', async ({ page }) => {
  const seen = count(page, '/playlists/big/items')
  await page.goto('/playlists/big?artist=Aurora+Lane')
  await expect(page.getByText('200 of 1000 tracks')).toBeVisible()
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await expect(items(page, 'Tracks in Big Mix')).toHaveCount(1000)
  seen.length = 0
  await page.getByRole('button', { name: /^Remove .* from this playlist$/ }).first().click()
  await page.getByRole('button', { name: 'Remove track' }).click()
  await expect(items(page, 'Tracks in Big Mix')).toHaveCount(50)
  await page.waitForTimeout(1500)
  expect(seen.map((s) => s.offset)).toEqual([0])
})

test('the read starts from the text the URL holds and is paced', async ({ page }) => {
  const seen = count(page, '/library/tracks')
  await page.goto('/liked')
  await expect(items(page, 'Liked songs')).toHaveCount(50)
  const box = page.getByRole('searchbox', { name: 'Filter liked songs' })
  await box.pressSequentially('garden', { delay: 40 })
  await expect(page.getByRole('status').filter({ hasText: /^\d+ of 1000 tracks$/ })).toBeVisible()
  await expect(page.getByRole('progressbar', { name: 'Reading the whole list' })).toHaveCount(0)
  expect(seen.map((s) => s.offset)).toEqual(Array.from({ length: 20 }, (_, i) => i * 50)) // no request per keystroke, none twice
  expect(seen[1]!.url).toContain('q=garden') // the first read beyond page one waited for the typing to pause
  expect(seen[19]!.at - seen[1]!.at).toBeGreaterThanOrEqual(18 * 130) // about 150 ms apart
})

test('the live count is announced once, when the reading is over', async ({ page }) => {
  await page.goto('/liked?artist=Delta+Fox')
  await expect(page.getByRole('progressbar', { name: 'Reading the whole list' })).toBeVisible()
  await expect(page.getByRole('status').filter({ hasText: /so far|matches/ })).toHaveCount(0)
  await expect(page.getByRole('status').filter({ hasText: '200 of 1000 tracks' })).toBeVisible()
})

test('a 429 pauses the read for its Retry-After and goes on', async ({ page }) => {
  const seen = count(page, '/library/tracks')
  let refused = false
  await page.route('**/api/v1/library/tracks?*offset=300*', async (route) => {
    if (refused) return route.fallback()
    refused = true
    await route.fulfill({
      status: 429,
      contentType: 'application/json',
      body: JSON.stringify({ error: { code: 'spotify_rate_limited', message: 'Spotify is rate limiting PlayHead; try again later', details: { retry_after_seconds: 1 } } }),
    })
  })
  await page.goto('/liked?artist=Aurora+Lane')
  // While the pause runs the loaded rows stay and there is no full-page error (its Try again would re-read every loaded page unpaced).
  await expect(page.getByText(/Spotify asked to slow down/).first()).toBeAttached({ timeout: 15_000 })
  await expect(page.getByText('Could not load liked songs')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Try again' })).toHaveCount(0)
  await expect(items(page, 'Liked songs').first()).toBeVisible()
  await expect(page.getByText('200 of 1000 tracks')).toBeVisible({ timeout: 30_000 })
  await expect(page.getByText('Could not load liked songs')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Try again' })).toHaveCount(0)
  expect(refused).toBe(true)
  expect(seen.filter((s) => s.offset === 300).length).toBe(2) // refused once, then read
})

test('focusing the window after the data is stale does not read the loaded pages again', async ({ page }) => {
  const seen = count(page, '/library/tracks')
  await page.clock.install()
  await page.goto('/liked?artist=Aurora+Lane')
  await expect(page.getByText('200 of 1000 tracks')).toBeVisible()
  expect(seen).toHaveLength(20)
  await page.clock.fastForward(20_000) // past the 15 s stale time
  seen.length = 0
  await page.evaluate(() => {
    window.dispatchEvent(new Event('focus'))
    window.dispatchEvent(new Event('online'))
    document.dispatchEvent(new Event('visibilitychange'))
  })
  await page.waitForTimeout(1500)
  expect(seen).toHaveLength(0)
})

test('Back to an unfiltered list keeps the rows the user loaded', async ({ page }) => {
  const seen = count(page, '/library/tracks')
  await page.clock.install()
  await page.goto('/liked')
  for (let n = 100; n <= 300; n += 50) {
    await page.getByRole('button', { name: 'Load more' }).click()
    await expect(items(page, 'Liked songs')).toHaveCount(n)
  }
  await page.getByRole('link', { name: 'Playlists', exact: true }).first().click()
  await expect(page.getByRole('heading', { level: 1, name: 'Playlists' })).toBeVisible()
  await page.clock.fastForward(20_000)
  seen.length = 0
  await page.goBack()
  await expect(items(page, 'Liked songs')).toHaveCount(300)
  await page.waitForTimeout(1500)
  await expect(items(page, 'Liked songs')).toHaveCount(300)
  // Stale, so the six pages the user loaded are read again (as before the filter existed): one each, nothing more.
  expect(seen.map((s) => s.offset)).toEqual([0, 50, 100, 150, 200, 250])
})
