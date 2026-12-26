// Journey: the place someone names in onboarding shows on their profile's Location card and
// survives a change of mind there, and the "Where you're based" field keeps a place until
// another one is chosen. Needs VERIFY_LLM=stub, which reads the onboarding phrase.
import { expect as baseExpect, type Page, test } from '@playwright/test';

// The dev server compiles a route on its first visit (5-15s): wait longer than the 5s default.
const expect = baseExpect.configure({ timeout: 30_000 });

const shot = (name: string) => `${process.env.VERIFY_EVIDENCE ?? 'test-results'}/profile-location-${name}.png`;

async function onboard(page: Page, phrase: string, where: string) {
  await page.goto('/signin#register');
  await page.waitForLoadState('networkidle');
  await page.getByRole('button', { name: 'Use a password instead' }).click();
  await page.getByLabel('Email').fill(`verify+${crypto.randomUUID()}@example.com`);
  await page.getByLabel('Password').fill('verify-password-123');
  const seen = page.waitForResponse('**/me/onboarding/complete');
  await page.getByRole('button', { name: 'Create your account' }).click();
  await seen;
  await page.waitForLoadState('networkidle');
  await page.getByLabel('Paste your CV, or describe the job you want').fill(phrase);
  await page.getByRole('button', { name: /Show jobs/ }).click();
  await page.getByRole('group', { name: 'Where' }).getByRole('button', { name: where, exact: true }).click();
  await page.getByRole('button', { name: 'Save and go to my feed' }).click();
  await expect(page).not.toHaveURL(/\/onboarding/);
}

async function openCard(page: Page) {
  await page.goto('/my/profile#account-location');
  await page.reload();
  await page.waitForLoadState('networkidle');
  const card = page.locator('#account-location');
  const button = (name: string) => card.getByRole('button', { name, exact: true });
  return { card, button, base: card.getByRole('combobox').first() };
}

/** What the account holds, read back from the API. */
async function saved(page: Page) {
  const res = await page.request.get('/api/v1/me/profile');
  const block = (await res.json()).data.location_preferences;
  const { regions = [], countries = [] } = block?.remote ?? {};
  return { modes: block?.work_modes ?? [], reach: [...regions, ...countries], base: block?.base ?? {} };
}

test('a country from onboarding survives the card, and the base changes only by choice', async ({ page }) => {
  test.setTimeout(180_000);
  await onboard(page, 'Senior Go engineer in Portugal', 'Portugal');

  let { card, button, base } = await openCard(page);
  await expect(base).toHaveValue('Portugal');
  await expect(button('Portugal')).toHaveAttribute('aria-pressed', 'true');
  await card.screenshot({ path: shot('1-from-onboarding') });

  // On-site, a page load, and a change of mind.
  await button('On-site').click();
  await expect.poll(() => saved(page)).toEqual({ modes: ['onsite'], reach: [], base: { country: 'pt' } });
  ({ card, button, base } = await openCard(page));
  await button('On-site').click();
  await expect.poll(() => saved(page)).toEqual({ modes: [], reach: ['pt'], base: { country: 'pt' } });
  await card.screenshot({ path: shot('2-format-dropped') });

  // On-site work hides the reach. Saving the timezone below reads the session again, and the card
  // that remembers the reach stays open.
  await button('Europe').click();
  await button('On-site').click();
  await expect.poll(() => saved(page)).toEqual({ modes: ['onsite'], reach: [], base: { country: 'pt' } });
  const session = page.waitForResponse('**/__data.json*');
  await card.getByRole('combobox', { name: 'Timezone' }).selectOption('Asia/Tokyo');
  await session;
  await page.waitForLoadState('networkidle');
  await button('On-site').click();
  await expect.poll(() => saved(page)).toEqual({ modes: [], reach: ['eu', 'pt'], base: { country: 'pt' } });
  await button('Europe').click();
  await expect.poll(async () => (await saved(page)).reach).toEqual(['pt']);

  // Half a name is not a place.
  await base.fill('Lis');
  await expect(card.getByRole('option', { name: 'Lisbon, Portugal' })).toBeVisible();
  await base.press('Tab');
  await expect(base).toHaveValue('Portugal');

  // A place typed in full counts, and the click that leaves the field counts too.
  await base.fill('Lisbon, Portugal');
  await button('Remote').click();
  await expect
    .poll(() => saved(page))
    .toEqual({ modes: ['remote'], reach: ['pt'], base: { country: 'pt', city: 'Lisbon' } });
  await expect(base).toHaveValue('Lisbon, Portugal');
  await card.screenshot({ path: shot('3-city-and-format') });

  // Back to the country alone.
  await base.fill('Portugal');
  await card.getByRole('option', { name: 'Portugal', exact: true }).click();
  await expect.poll(async () => (await saved(page)).base).toEqual({ country: 'pt' });
  ({ card, base } = await openCard(page));
  await expect(base).toHaveValue('Portugal');
});

test('the answer "Anywhere" keeps where the person lives', async ({ page }) => {
  test.setTimeout(180_000);
  await onboard(page, 'Senior Go engineer in Germany', 'Anywhere');
  expect(await saved(page)).toEqual({ modes: [], reach: [], base: { country: 'de' } });
  const { card, base } = await openCard(page);
  await expect(base).toHaveValue('Germany');
  await expect(card.getByText("Where you'd take work (empty = anywhere)")).toBeVisible();
  await expect(card.locator('button[aria-pressed="true"]')).toHaveCount(0);
  await card.screenshot({ path: shot('4-anywhere') });
});
