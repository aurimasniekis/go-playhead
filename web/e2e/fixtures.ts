import path from 'node:path'
import { test as base, expect, type Page } from '@playwright/test'
import AxeBuilder from '@axe-core/playwright'
import { ADMIN, startServer, type PlayHeadServer } from './server'

export { ADMIN }

// The server of the spec file running now in this worker (see server.ts).
let current: { key: string; server: PlayHeadServer } | undefined

/**
 * test gives every spec file (per project) its own fresh server through
 * baseURL and fails on any console error so broken pages cannot pass silently.
 */
export const test = base.extend<{ consoleErrors: string[]; allowedConsoleErrors: RegExp[] }, { playheadServers: void }>({
  /** Console errors matching one of these do not fail the test (4xx responses never do). */
  allowedConsoleErrors: [[], { option: true }],
  playheadServers: [
    async ({}, use) => {
      await use()
      await current?.server.stop()
      current = undefined
    },
    { scope: 'worker', auto: true },
  ],
  baseURL: async ({}, use, testInfo) => {
    const key = `${testInfo.project.name}-${path.basename(testInfo.file).replace(/\.spec\.ts$/, '')}`
    if (current?.key !== key) {
      await current?.server.stop()
      current = undefined
      current = { key, server: await startServer(key) }
    }
    await use(current.server.url)
  },
  consoleErrors: [
    async ({ page, allowedConsoleErrors }, use) => {
      const errors: string[] = []
      page.on('console', (m) => {
        if (m.type() !== 'error') return
        const t = m.text()
        // 4xx responses are expected (validation errors, permission checks).
        if (/status of 4\d\d/.test(t) || allowedConsoleErrors.some((r) => r.test(t))) return
        errors.push(t)
      })
      page.on('pageerror', (e) => errors.push(e.message))
      await use(errors)
      expect(errors, 'console errors').toEqual([])
    },
    { auto: true },
  ],
})
export { expect }

/** isPhone tells the phone project apart (tab bar instead of sidebar). */
export function isPhone(page: Page) {
  return (page.viewportSize()?.width ?? 1280) < 768
}

export async function signIn(page: Page) {
  await page.goto('/sign-in')
  await page.getByLabel('Username').fill(ADMIN.username)
  await page.getByLabel('Password').fill(ADMIN.password)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page).toHaveURL(/\/$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Now playing' })).toBeVisible()
}

/**
 * connectSpotify connects the stand-in Spotify (cmd/fakespotify, started with
 * the server) through Settings, waits for the tracker to record, and ends on
 * Now playing with its track showing. The fake approves at once and redirects back.
 */
export async function connectSpotify(page: Page) {
  await page.goto('/settings/spotify')
  await page.getByRole('link', { name: 'Connect Spotify' }).or(page.getByRole('button', { name: 'Connect Spotify' })).first().click()
  await expect(page.getByText('Spotify is connected')).toBeVisible()
  await page.goto('/')
  // The tracker's first poll follows the connection within seconds.
  await expect(page.getByRole('button', { name: /^(Pause|Play)$/ })).toBeVisible({ timeout: 30_000 })
}

/**
 * expectAccessible runs axe (WCAG 2.2 A/AA rules) on the current page, once
 * toasts have finished fading in. On the
 * phone it also checks that every visible field is at least 16 px, so iOS
 * does not zoom in when one is focused (DESIGN.md "Type").
 */
export async function expectAccessible(page: Page) {
  // A toast that is still fading in has its text at partial opacity; check the settled page.
  await expect
    .poll(() => page.locator('[data-sonner-toast][data-visible="true"]').evaluateAll((els) => els.every((e) => getComputedStyle(e).opacity === '1')), { timeout: 3_000 })
    .toBe(true)
  const r = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa']).analyze()
  expect(r.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
  if (isPhone(page)) expect(await smallFields(page), 'fields under 16 px on a touch screen').toEqual([])
}

/** smallFields lists visible editable fields whose text is under 16 px. */
export async function smallFields(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const out: string[] = []
    const sel = "input:not([type=checkbox]):not([type=radio]):not([type=range]):not([type=hidden]):not([type=file]), textarea, select, [contenteditable='true']"
    for (const el of document.querySelectorAll<HTMLElement>(sel)) {
      const r = el.getBoundingClientRect()
      if (r.width === 0 || r.height === 0 || getComputedStyle(el).visibility === 'hidden') continue
      const size = parseFloat(getComputedStyle(el).fontSize)
      if (size < 16) out.push(`${el.tagName.toLowerCase()}${el.getAttribute('aria-label') ? `[${el.getAttribute('aria-label')}]` : el.id ? `#${el.id}` : ''} ${size}px`)
    }
    return out
  })
}

/** expectNoPageScroll asserts the page itself never scrolls horizontally. */
export async function expectNoPageScroll(page: Page) {
  const sw = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(sw, 'page-wide horizontal overflow (px)').toBeLessThanOrEqual(0)
}
