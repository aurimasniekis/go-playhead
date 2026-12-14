import { connectSpotify, expect, signIn, test } from './fixtures'

test.beforeEach(async ({ page }) => {
  await signIn(page)
  await connectSpotify(page)
})

// The stand-in Spotify starts on Harbour Lights (3:12). Playing another track from Liked songs ends that play after a
// few seconds, far below the default 35% of the track.
test('a short play is hidden from the history by default and shown with Show all plays', async ({ page }) => {
  await page.goto('/liked')
  await page.getByRole('button', { name: 'Play Night Bus Home from liked songs' }).click()

  await page.goto('/history')
  const night = page.getByRole('button', { name: /^Night Bus Home/ })
  await expect(night).toBeVisible({ timeout: 30_000 })
  const harbour = page.getByRole('button', { name: /^Harbour Lights/ })
  await expect(harbour).toHaveCount(0)

  const toggle = page.getByRole('switch', { name: 'Show all plays' })
  await expect(toggle).not.toBeChecked()
  await toggle.click()
  await expect(page).toHaveURL(/[?&]all=1|[?&]all=true/)
  await expect(harbour).toBeVisible({ timeout: 15_000 })
  await expect(page.getByText('Short listen')).toBeVisible()
  await expect(night).toBeVisible()

  // The choice lives in the address: a reload keeps it, and switching it off hides the short play again.
  await page.reload()
  await expect(page.getByRole('switch', { name: 'Show all plays' })).toBeChecked()
  await expect(harbour).toBeVisible()
  await page.getByRole('switch', { name: 'Show all plays' }).click()
  await expect(harbour).toHaveCount(0)
  await expect(page).not.toHaveURL(/all=/)
})

test('the statistics page has the same toggle', async ({ page }) => {
  await page.goto('/stats?all=1')
  await expect(page.getByRole('switch', { name: 'Show all plays' })).toBeChecked()
  await page.getByRole('switch', { name: 'Show all plays' }).click()
  await expect(page).not.toHaveURL(/all=/)
  await expect(page.getByRole('region', { name: 'Totals' }).or(page.getByRole('heading', { level: 1, name: 'Statistics' })).first()).toBeVisible()
})
