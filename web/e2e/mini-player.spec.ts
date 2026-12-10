import type { Page } from '@playwright/test'
import { connectSpotify, expect, expectAccessible, expectNoPageScroll, isPhone, signIn, test } from './fixtures'

test.beforeEach(async ({ page }) => {
  await signIn(page)
  await connectSpotify(page)
})

test('Liked songs is in the navigation and plays a track', async ({ page }) => {
  if (isPhone(page)) {
    await page.goto('/more')
    await page.getByRole('link', { name: /Liked songs/ }).click()
  } else {
    await page.getByRole('navigation', { name: 'Primary' }).getByRole('link', { name: 'Liked songs' }).click()
  }
  await expect(page).toHaveURL(/\/liked$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Liked songs' })).toBeVisible()
  const list = page.getByRole('list', { name: 'Liked songs' })
  await expect(list.getByRole('listitem')).toHaveCount(4)
  await expectAccessible(page)
  await page.getByRole('button', { name: 'Play Night Bus Home from liked songs' }).click()
  await page.goto('/')
  await expect(page.getByRole('heading', { level: 2, name: 'Night Bus Home' })).toBeVisible({ timeout: 15_000 })
})

test('the mini player shows away from Now playing and controls playback', async ({ page }) => {
  const mini = page.getByRole('region', { name: 'Mini player' })
  await expect(mini).toHaveCount(0) // not on the home page
  await page.goto('/liked')
  await expect(mini).toBeVisible()
  await expect(mini).toContainText(/\S/)
  await expectNoPageScroll(page)

  const pause = mini.getByRole('button', { name: 'Pause' })
  await expect(pause).toBeVisible()
  await pause.click()
  await expect(mini.getByRole('button', { name: 'Play', exact: true })).toBeVisible({ timeout: 15_000 })
  await mini.getByRole('button', { name: 'Play', exact: true }).click()
  await expect(mini.getByRole('button', { name: 'Pause' })).toBeVisible({ timeout: 15_000 })

  // Neither the tab bar nor the bar itself covers the end of the page.
  await squeeze(page)
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight))
  const box = (await mini.boundingBox())!
  const main = (await page.locator('main').boundingBox())!
  expect(main.y + main.height, 'main ends where the bar starts or below').toBeGreaterThanOrEqual(box.y)
  const nav = page.locator('nav[aria-label=Primary]')
  if (isPhone(page)) {
    const tab = (await nav.boundingBox())!
    expect(box.y + box.height, 'the bar sits directly above the tab bar').toBeLessThanOrEqual(tab.y + 1)
    expect(box.y + box.height).toBeGreaterThanOrEqual(tab.y - 1)
  }
  await expectAccessible(page)

  await mini.getByRole('link', { name: /^Open Now playing/ }).click()
  await expect(page).toHaveURL(/\/$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Now playing' })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Mini player' })).toHaveCount(0)
})

test('a seek on another client moves the mini player', async ({ page, context }) => {
  await page.goto('/liked')
  const mini = page.getByRole('region', { name: 'Mini player' })
  const bar = mini.getByRole('progressbar', { name: 'Track progress' })
  await expect(bar).toBeVisible()
  const before = Number(await bar.getAttribute('aria-valuenow'))
  // A second client stands in for another device: the first page only hears of the seek through the change stream.
  const other = await context.newPage()
  await other.goto('/')
  const seek = other.getByRole('slider', { name: 'Seek' })
  await expect(seek).toBeVisible()
  await seek.focus()
  for (let i = 0; i < 6; i++) await seek.press('PageUp') // 10 s each
  await expect
    .poll(async () => Number(await bar.getAttribute('aria-valuenow')), { message: 'the mini player follows the seek', timeout: 15_000 })
    .toBeGreaterThanOrEqual(before + 50_000)
  await other.close()
})

/** The least room, in px, between the last item of a page and the top of the bar. */
const MIN_GAP = 16

/**
 * squeeze makes the viewport short enough that the page scrolls (the seeded
 * library has only four tracks), so the room reserved under the content
 * matters; without it the last row would end behind the bar.
 */
async function squeeze(page: Page, height = 360) {
  const size = page.viewportSize()!
  await page.setViewportSize({ width: size.width, height })
  const scrolls = await page.evaluate(() => document.documentElement.scrollHeight > document.documentElement.clientHeight)
  expect(scrolls, 'the page scrolls, so the reserved space is exercised').toBe(true)
}

test('the last row of a page stays clear of the mini player', async ({ page }) => {
  await page.goto('/liked')
  await expect(page.getByRole('list', { name: 'Liked songs' }).getByRole('listitem')).toHaveCount(4)
  await squeeze(page)
  const mini = page.getByRole('region', { name: 'Mini player' })
  await expect(mini).toBeVisible()
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight))
  const last = (await page.getByRole('list', { name: 'Liked songs' }).getByRole('listitem').last().boundingBox())!
  const bar = (await mini.boundingBox())!
  expect(bar.y - (last.y + last.height), 'the last track ends a clear gap above the bar').toBeGreaterThanOrEqual(MIN_GAP)
  // The page's own bottom padding can hide a missing reservation, so check the shell's too: it must hold the bar.
  const reserved = await page.locator('main').evaluate((el) => parseFloat(getComputedStyle(el).paddingBottom))
  // On phones the same padding also clears the tab bar, so that height is part of what must be reserved.
  const tabbar = isPhone(page) ? await page.evaluate(() => parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--tabbar-height'))) : 0
  if (isPhone(page)) expect(tabbar, 'the tab bar height is read from --tabbar-height').toBeGreaterThan(0)
  expect(reserved, 'the shell reserves the tab bar, the bar and a gap under the content').toBeGreaterThanOrEqual(tabbar + bar.height + MIN_GAP)
})

for (const v of [
  { width: 390, height: 664 },
  { width: 320, height: 568 },
]) {
  test(`the mini player fits at ${v.width}px`, async ({ page }, info) => {
    test.skip(info.project.name !== 'phone', 'phone shapes only')
    await page.setViewportSize(v)
    await page.goto('/liked')
    await expect(page.getByRole('list', { name: 'Liked songs' }).getByRole('listitem')).toHaveCount(4)
    const mini = page.getByRole('region', { name: 'Mini player' })
    await expect(mini).toBeVisible()
    await expectNoPageScroll(page)
    const bar = (await mini.boundingBox())!
    expect(bar.x).toBeGreaterThanOrEqual(0)
    expect(bar.x + bar.width).toBeLessThanOrEqual(v.width)
    for (const b of await mini.getByRole('button').all()) {
      const r = (await b.boundingBox())!
      expect(r.x + r.width, 'a control stays on screen').toBeLessThanOrEqual(v.width)
      expect(r.width).toBeGreaterThanOrEqual(40)
    }
    await squeeze(page, v.height - 200)
    const bar2 = (await mini.boundingBox())!
    await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight))
    const after = (await page.getByRole('list', { name: 'Liked songs' }).getByRole('listitem').last().boundingBox())!
    expect(bar2.y - (after.y + after.height), 'the last track ends a clear gap above the bar').toBeGreaterThanOrEqual(MIN_GAP)
  })
}

test('the mini player sits above the tab bar in the installed PWA', async ({ page }, info) => {
  test.skip(info.project.name !== 'phone', 'the tab bar needs the touch screen')
  await page.setViewportSize({ width: 844, height: 390 })
  // Chromium cannot emulate display-mode, so the page's media queries are asked as if every width were standalone.
  await page.addInitScript(() => {
    const ask = window.matchMedia.bind(window)
    window.matchMedia = (q) => ask(q.replaceAll('(display-mode: standalone)', '(min-width: 0px)'))
  })
  await page.goto('/liked')
  const mini = page.getByRole('region', { name: 'Mini player' })
  await expect(mini).toBeVisible()
  const bar = (await mini.boundingBox())!
  const tab = (await page.locator('nav[aria-label=Primary]').boundingBox())!
  expect(bar.y + bar.height, 'the bar ends where the tab bar starts').toBeLessThanOrEqual(tab.y + 1)
  expect(bar.y + bar.height).toBeGreaterThanOrEqual(tab.y - 1)
})
