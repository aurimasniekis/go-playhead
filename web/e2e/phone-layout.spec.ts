import type { Page } from '@playwright/test'
import { connectSpotify, expect, signIn, test } from './fixtures'

/**
 * Now playing must show the seek bar and the transport controls above the tab bar, without scrolling, on
 * every phone shape, including short ones and landscape. The tab bar is fixed over the page.
 */

const PHONES = [
  { name: 'iPhone 14 portrait', width: 390, height: 664 },
  { name: 'small phone portrait', width: 320, height: 568 },
  { name: 'phone landscape', width: 667, height: 375 },
  { name: 'small phone landscape', width: 568, height: 320 },
]

/** The installed PWA keeps the tab bar from 768 px up on a touch screen, so landscape phones use it too. */
const PWA = { name: 'installed PWA landscape', width: 844, height: 390 }

async function expectAbovePrimaryNav(page: Page) {
  expect(await page.evaluate(() => window.scrollY), 'measured at the top of the page').toBe(0)
  const nav = await page.locator('nav[aria-label=Primary]').boundingBox()
  expect(nav, 'the tab bar is shown').not.toBeNull()
  for (const target of [page.getByRole('slider', { name: 'Seek' }), page.getByRole('button', { name: /^(Pause|Play)$/ })]) {
    await expect(target).toBeVisible()
    const box = await target.boundingBox()
    expect(box, 'target has a box').not.toBeNull()
    expect(box!.y, 'target starts on screen').toBeGreaterThanOrEqual(0)
    expect(box!.y + box!.height, 'target ends above the tab bar').toBeLessThanOrEqual(nav!.y)
  }
  // The large title is visually hidden on short landscape (the compact bar stands in); never both at once.
  const compact = await page.locator('[data-compact-title][data-shown]').count()
  const h1 = await page.getByRole('heading', { level: 1 }).first().evaluate((el) => getComputedStyle(el).opacity)
  expect(compact === 0 || h1 === '0', 'the title is not doubled at scroll 0').toBe(true)
  // The elapsed and total time under the seek bar are part of it.
  const times = await page.locator('main [aria-hidden=true].tabular').last().boundingBox()
  expect(times!.y + times!.height, 'the time labels end above the tab bar').toBeLessThanOrEqual(nav!.y)
}

test.describe('phone layout', () => {
  test.beforeEach(async ({ page }, info) => {
    test.skip(info.project.name !== 'phone', 'the phone project has the touch screen the tab bar needs')
    await signIn(page)
    await connectSpotify(page)
  })

  for (const v of PHONES) {
    test(`controls sit above the tab bar: ${v.name} ${v.width}x${v.height}`, async ({ page }) => {
      await page.setViewportSize({ width: v.width, height: v.height })
      await expectAbovePrimaryNav(page)
    })
  }

  test(`controls sit above the tab bar: ${PWA.name} ${PWA.width}x${PWA.height}`, async ({ page }) => {
    await page.setViewportSize({ width: PWA.width, height: PWA.height })
    // Chromium cannot emulate display-mode, so the page's media queries are asked as if every width were standalone.
    await page.addInitScript(() => {
      const ask = window.matchMedia.bind(window)
      window.matchMedia = (q) => ask(q.replaceAll('(display-mode: standalone)', '(min-width: 0px)'))
    })
    await page.reload()
    expect(await page.evaluate(() => matchMedia('(display-mode: standalone)').matches), 'standalone is emulated').toBe(true)
    await expect(page.locator('nav[aria-label=Primary]')).toBeVisible()
    await expectAbovePrimaryNav(page)
  })
})

test.describe('wide layouts keep their cover', () => {
  test.beforeEach(async ({ page }, info) => {
    test.skip(info.project.name !== 'desktop', 'one run is enough for the wide layouts')
    await signIn(page)
    await connectSpotify(page)
  })

  for (const v of [
    { width: 1440, height: 900 },
    { width: 768, height: 1024 },
  ]) {
    test(`the cover is 20rem wide at ${v.width}x${v.height}`, async ({ page }) => {
      await page.setViewportSize(v)
      await expect(page.locator('nav[aria-label=Primary]').first()).toBeVisible()
      const cover = await page.getByRole('img', { name: /^Cover of / }).first().boundingBox()
      // 20rem column, less the cover's 1 px border either side.
      expect(cover!.width).toBeGreaterThanOrEqual(316)
      expect(cover!.width).toBeLessThanOrEqual(320)
    })
  }
})
