// Journey: a visitor creates an account with email + password, saves a posting from the
// feed, and finds it on their tracking board. Evidence: screenshots + the saved row in Postgres
// (check it with the psql line in features/signup-and-save.md).
import { expect as baseExpect, test } from '@playwright/test';

// The dev server compiles a route on its first visit (5-15s): wait longer than the 5s default.
const expect = baseExpect.configure({ timeout: 30_000 });

const shot = (name: string) => `${process.env.VERIFY_EVIDENCE ?? 'test-results'}/signup-save-${name}.png`;

test('register, save a job from the feed, see it on the board', async ({ page }) => {
  test.setTimeout(120_000);
  const email = `verify+${Date.now()}@example.com`;
  await page.goto('/signin#register');
  // Before hydration the form submits natively (a GET to /signin?) and nothing registers.
  await page.waitForLoadState('networkidle');
  await expect(page.getByRole('heading', { name: 'Create your account' })).toBeVisible();
  // The screen opens on a mailed code, which this stack cannot send.
  await page.getByRole('button', { name: 'Use a password instead' }).click();
  await page.getByLabel('Email').fill(email);
  await page.getByLabel('Password').fill('verify-password-123');
  // A new account is sent through /onboarding once. The page reports itself seen as it opens; a
  // page load before that lands would be sent back to it.
  const seen = page.waitForResponse('**/me/onboarding/complete');
  await page.getByRole('button', { name: 'Create your account' }).click();
  await seen;
  await page.getByRole('link', { name: 'Skip for now' }).click();
  await expect(page).not.toHaveURL(/\/(signin|onboarding)/);
  await page.screenshot({ path: shot('1-registered'), fullPage: false });

  await page.goto('/jobs');
  await page.waitForLoadState('networkidle');
  const card = page.getByTestId('job-card').first();
  const href = await card.locator('a[href^="/jobs/"]').first().getAttribute('href');
  // A full card says "Save to board" in its footer; a compact one has a glyph named "Save to your board".
  await card.getByRole('button', { name: /^Save to (your )?board$/ }).click();
  // The button flips at once and stays disabled until the save request finishes (and flips
  // back if it fails): wait for enabled, or leaving the page can cancel the save.
  await expect(card.getByRole('button', { name: /^Remove from (your board|saved)$/ })).toBeEnabled();
  await page.screenshot({ path: shot('2-saved'), fullPage: false });

  await page.goto('/my/tracking');
  await page.waitForLoadState('networkidle');
  // The board names each card "Open <title> at <company>"; read the title the API serves.
  const job = await (await page.request.get(`/api/v1${href}`)).json();
  await expect(page.getByRole('button', { name: `Open ${job.data.title.trim()} at`, exact: false })).toBeVisible();
  await page.screenshot({ path: shot('3-board'), fullPage: false });
  console.log(`VERIFY account=${email} saved=${href}`);
});
