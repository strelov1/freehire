// Journey: the profile is open in two tabs. What the newer tab saves survives the next save of
// the older one, a retried save too, and shows in it when the person comes back.
import { expect as baseExpect, type Page, test } from '@playwright/test';

// The dev server compiles a route on its first visit (5-15s): wait longer than the 5s default.
const expect = baseExpect.configure({ timeout: 30_000 });
test.use({ actionTimeout: 15_000 });

const shot = (name: string) => `${process.env.VERIFY_EVIDENCE ?? 'test-results'}/profile-two-tabs-${name}.png`;

async function signUp(page: Page) {
  const account = { email: `verify+${crypto.randomUUID()}@example.com`, password: 'verify-password-123' };
  expect((await page.request.post('/api/v1/auth/register', { data: account })).ok()).toBe(true);
  expect((await page.request.post('/api/v1/me/onboarding/complete', { data: {} })).ok()).toBe(true);
}

async function open(page: Page, path: string) {
  await page.goto(path);
  await page.waitForLoadState('networkidle');
  return page;
}

/** What the account holds, read back from the API. */
async function saved(page: Page, path: string) {
  return (await (await page.request.get(`/api/v1/me/${path}`)).json()).data;
}

test('an older tab keeps the contacts a newer one saved', async ({ page, context }) => {
  test.setTimeout(120_000);
  await signUp(page);
  const contact = (tab: Page, name: string) => tab.locator('#account-contacts').getByLabel(name, { exact: true });
  const enter = async (tab: Page, name: string, value: string) => {
    await contact(tab, name).fill(value);
    await contact(tab, name).press('Tab');
  };
  const contacts = async () => (await saved(page, 'resume')).contacts ?? {};

  const older = await open(page, '/my/profile');
  const newer = await open(await context.newPage(), '/my/profile');
  await enter(newer, 'Phone', '+351 900 000 000');
  await expect.poll(contacts).toMatchObject({ phone: '+351 900 000 000' });
  await enter(older, 'Full name', 'Ada Lovelace');
  await expect.poll(contacts).toMatchObject({ full_name: 'Ada Lovelace', phone: '+351 900 000 000' });

  // A save that fails stays on screen, and its Retry keeps what was saved meanwhile.
  await older.route('**/api/v1/me/resume/contacts', (route) => route.fulfill({ status: 500, json: {} }));
  await enter(older, 'Location', 'Porto');
  const retry = older.locator('#account-contacts').getByRole('button', { name: 'Retry' });
  await expect(retry).toBeVisible();
  await expect(contact(older, 'Location')).toHaveValue('Porto');
  await older.screenshot({ path: shot('1-save-failed') });
  await enter(newer, 'Phone', '+351 911 111 111');
  await expect.poll(contacts).toMatchObject({ phone: '+351 911 111 111' });
  await older.unroute('**/api/v1/me/resume/contacts');
  await retry.click();
  await expect
    .poll(contacts)
    .toMatchObject({ full_name: 'Ada Lovelace', location: 'Porto', phone: '+351 911 111 111' });
  await expect(contact(older, 'Phone')).toHaveValue('+351 911 111 111');
  await older.screenshot({ path: shot('2-retried') });
});

test('an older tab keeps the screening answers a newer one gave', async ({ page, context }) => {
  test.setTimeout(120_000);
  await signUp(page);
  const answers = () => saved(page, 'screening-answers');

  const older = await open(page, '/my/profile/screening');
  const newer = await open(await context.newPage(), '/my/profile/screening');
  await newer.getByLabel(/^Notice period/).fill('30');
  await newer.getByLabel(/^Notice period/).press('Tab');
  await expect.poll(answers).toMatchObject({ notice_period_days: 30 });
  await older.getByLabel(/relocate/i).selectOption('yes');
  await expect.poll(answers).toMatchObject({ notice_period_days: 30, willing_to_relocate: true });

  // Taking one answer back is a change of its own.
  await newer.getByLabel(/^Notice period/).fill('');
  await newer.getByLabel(/^Notice period/).press('Tab');
  await expect.poll(async () => (await answers()).notice_period_days).toBeUndefined();
  expect((await answers()).willing_to_relocate).toBe(true);
  await newer.screenshot({ path: shot('3-screening') });

  // A Yes to the privacy consent that was not saved gives way to a No from the other tab.
  const consent = (tab: Page) => tab.getByLabel(/privacy/i);
  await older.route('**/api/v1/me/screening-answers', (route) => route.fulfill({ status: 500, json: {} }));
  await consent(older).selectOption('yes');
  await expect(older.getByRole('button', { name: 'Retry' })).toBeVisible();
  await consent(newer).selectOption('no');
  await expect.poll(answers).toMatchObject({ privacy_consent: false });
  await older.unroute('**/api/v1/me/screening-answers');
  await older.getByLabel(/relocate/i).selectOption('no');
  await expect.poll(answers).toMatchObject({ privacy_consent: false, willing_to_relocate: false });
  await expect(consent(older)).toHaveValue('no');
});

test('an older tab keeps the levels and the place answers a newer one gave', async ({ page, context }) => {
  test.setTimeout(120_000);
  await signUp(page);
  const button = (tab: Page, name: string) => tab.getByRole('button', { name, exact: true });
  const place = (tab: Page) => tab.locator('#account-location');
  const row = () => saved(page, 'profile');

  const older = await open(page, '/my/profile');
  const newer = await open(await context.newPage(), '/my/profile');
  await button(newer, 'Senior').click();
  await expect.poll(row).toMatchObject({ seniorities: ['senior'] });
  await button(older, 'Lead').click();
  await expect.poll(row).toMatchObject({ seniorities: ['senior', 'lead'] });

  // On-site work alone hides how far remote work may be, and must not erase it.
  await button(newer, 'Remote').click();
  await button(newer, 'Europe').click();
  await expect.poll(async () => (await row()).location_preferences?.remote?.regions).toEqual(['eu']);
  await button(older, 'On-site').click();
  await expect
    .poll(async () => (await row()).location_preferences)
    .toMatchObject({ work_modes: ['remote', 'onsite'], remote: { regions: ['eu'] } });
  await expect(button(older, 'Europe')).toHaveAttribute('aria-pressed', 'true');
  await place(older).screenshot({ path: shot('4-place') });

  // A place save that fails, and its Retry.
  await older.route('**/api/v1/me/profile', (route) =>
    route.request().method() === 'PUT' ? route.fulfill({ status: 500, json: {} }) : route.continue(),
  );
  await button(older, 'Hybrid').click();
  const retry = place(older).getByRole('button', { name: 'Retry' });
  await expect(retry).toBeVisible();
  await button(newer, 'Africa').click();
  await expect.poll(async () => (await row()).location_preferences?.remote?.regions).toEqual(['eu', 'africa']);
  await older.unroute('**/api/v1/me/profile');
  await retry.click();
  await expect
    .poll(async () => (await row()).location_preferences)
    .toMatchObject({ work_modes: ['remote', 'onsite', 'hybrid'], remote: { regions: ['eu', 'africa'] } });
  await expect(button(older, 'Africa')).toHaveAttribute('aria-pressed', 'true');

  // Coming back to a tab with half a place typed in it.
  const base = place(older).getByRole('combobox').first();
  await base.fill('Lis');
  await button(newer, 'Senior').click();
  await expect.poll(row).toMatchObject({ seniorities: ['lead'] });
  await button(newer, 'Remote').click();
  await expect.poll(async () => (await row()).location_preferences?.work_modes).toEqual(['onsite', 'hybrid']);
  await older.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  await expect(button(older, 'Senior')).toHaveAttribute('aria-pressed', 'false');
  await expect(button(older, 'Remote')).toHaveAttribute('aria-pressed', 'false');
  await expect(base).toHaveValue('Lis');
  await older.screenshot({ path: shot('5-back') });

  // Coming back to a whole place typed there, after another one was saved.
  await base.fill('Madrid, Spain');
  await expect(place(older).getByRole('option', { name: 'Madrid, Spain' })).toBeVisible();
  await place(newer).getByRole('combobox').first().fill('Germany');
  await place(newer).getByRole('option', { name: 'Germany', exact: true }).click();
  await expect.poll(async () => (await row()).location_preferences?.base).toEqual({ country: 'de' });
  await older.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  await expect(base).toHaveValue('Germany');
  await expect(place(older).getByRole('listbox')).toHaveCount(0);

  // Opened anew, neither tab knows how far remote work may be. The last two formats go, one in
  // each tab, and the search stays at home.
  await open(older, '/my/profile');
  await open(newer, '/my/profile');
  await button(newer, 'On-site').click();
  await expect.poll(async () => (await row()).location_preferences?.work_modes).toEqual(['hybrid']);
  await button(older, 'Hybrid').click();
  await expect.poll(async () => (await row()).location_preferences?.remote?.countries).toEqual(['de']);
  expect((await row()).location_preferences.work_modes).toBeUndefined();

  // Both tabs show that search. On-site work hides it in one, and the server forgets it. The other
  // one still knows it when the person comes back and accepts remote work there.
  await newer.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  await expect(button(newer, 'Germany')).toHaveAttribute('aria-pressed', 'true');
  await button(newer, 'On-site').click();
  await expect.poll(async () => (await row()).location_preferences?.work_modes).toEqual(['onsite']);
  expect((await row()).location_preferences.remote.countries).toBeUndefined();
  await older.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  await expect(button(older, 'On-site')).toHaveAttribute('aria-pressed', 'true');
  await button(older, 'Remote').click();
  await expect
    .poll(async () => (await row()).location_preferences)
    .toMatchObject({ work_modes: ['onsite', 'remote'], remote: { countries: ['de'] } });
  await place(older).screenshot({ path: shot('6-home') });
});
