import { expect, signIn, test } from './fixtures'

test('the sign-in page renders', async ({ page }) => {
  await page.goto('/')
  await expect(page).toHaveURL(/\/sign-in/)
  await expect(page.getByRole('heading', { level: 1, name: 'Sign in to PlayHead' })).toBeVisible()
  await expect(page.getByLabel('Username')).toBeVisible()
  await expect(page.getByLabel('Password')).toBeVisible()
})

test('signing in reaches Now playing', async ({ page }) => {
  await signIn(page)
  await expect(page.getByRole('heading', { level: 1, name: 'Now playing' })).toBeVisible()
})

test('create and revoke an API token', async ({ page }) => {
  await signIn(page)
  await page.goto('/settings/tokens')
  await expect(page.getByRole('heading', { level: 1, name: 'API tokens' })).toBeVisible()
  await page.getByRole('button', { name: 'Create token' }).first().click()
  const dialog = page.getByRole('dialog', { name: 'Create API token' })
  await dialog.getByLabel('Name').fill('e2e')
  await dialog.getByRole('button', { name: 'Create token' }).click()
  await expect(page.getByLabel('New API token')).toContainText('ph_')
  await page.getByRole('button', { name: 'Done' }).click()
  await expect(page.getByRole('list', { name: 'API tokens' })).toContainText('e2e')
  await page.getByRole('button', { name: 'Revoke token e2e' }).click()
  await page.getByRole('alertdialog').getByRole('button', { name: 'Revoke token' }).click()
  await expect(page.getByRole('button', { name: 'Revoke token e2e' })).toHaveCount(0)
})

test('search shows only the custom clear button', async ({ page }) => {
  await signIn(page)
  await page.goto('/search')
  const input = page.getByLabel('Search Spotify')
  await input.fill('harbour')
  await expect(page.getByRole('button', { name: 'Clear search' })).toBeVisible()
  // Computed styles do not resolve this pseudo-element, so look for the rule that hides the browser's own cancel button.
  const hidden = await page.evaluate(() =>
    [...document.styleSheets].some((s) => [...s.cssRules].some((r) => r.cssText.includes('::-webkit-search-cancel-button') && r.cssText.includes('display: none'))),
  )
  expect(hidden).toBe(true)
})
