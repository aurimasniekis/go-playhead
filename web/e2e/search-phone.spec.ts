import { connectSpotify, expect, expectNoPageScroll, signIn, test } from './fixtures'

// A search row has to keep its title on a phone: the queue and save actions share one menu there.

test.describe('search rows on a phone', () => {
  test.beforeEach(async ({ page }, info) => {
    test.skip(info.project.name !== 'phone', 'the phone project has the touch screen')
    await signIn(page)
    await connectSpotify(page)
  })

  for (const width of [320, 390]) {
    test(`the title stays visible at ${width} px`, async ({ page }) => {
      await page.setViewportSize({ width, height: 700 })
      await page.goto('/search')
      await page.getByLabel('Search Spotify').fill('harbour')
      const row = page.getByRole('listitem').filter({ has: page.getByRole('button', { name: /^Play / }) }).first()
      await expect(row).toBeVisible({ timeout: 15_000 })
      const title = row.locator('span.truncate').first()
      const box = await title.boundingBox()
      expect(box, 'the title has a box').not.toBeNull()
      expect(box!.width, 'the title is wide enough to read').toBeGreaterThan(80)
      await expectNoPageScroll(page)
      // The queue actions are in the menu, not beside the title.
      await expect(row.getByRole('button', { name: /^Add .* to the queue$/ })).toBeHidden()
      await row.getByRole('button', { name: /^More actions for / }).click()
      await expect(page.getByRole('menuitem', { name: 'Add to queue' })).toBeVisible()
      await expect(page.getByRole('menuitem', { name: 'Play next' })).toBeVisible()
    })
  }

  test('Play next works from the menu', async ({ page }) => {
    await page.goto('/search')
    await page.getByLabel('Search Spotify').fill('harbour')
    const row = page.getByRole('listitem').filter({ has: page.getByRole('button', { name: /^Play / }) }).first()
    await row.getByRole('button', { name: /^More actions for / }).click()
    await page.getByRole('menuitem', { name: 'Play next' }).click()
    await expect(page.getByText('Will play next.')).toBeVisible({ timeout: 15_000 })
  })
})
