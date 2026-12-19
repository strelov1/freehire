import { fireEvent, render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';

// Signed out by default: the warning has to reach somebody who has not signed in yet,
// because that is the state a first-time visitor reads the page in. If it were nested
// under the authenticated branch it would only ever appear to people who had already
// got past the decision it is meant to inform. The buy flow below signs in.
const { promptSignIn, promoPreview, promoRedeem, getApiPlan, openCheckout, authed } = vi.hoisted(() => ({
  promptSignIn: vi.fn(),
  promoPreview: vi.fn(),
  promoRedeem: vi.fn(),
  getApiPlan: vi.fn(),
  openCheckout: vi.fn(),
  authed: { value: false },
}));
vi.mock('#lib/auth.svelte.js', () => ({ isAuthenticated: () => authed.value }));
vi.mock('#lib/signin.js', () => ({ promptSignIn }));
vi.mock('#lib/api.js', () => ({
  api: { promoPreview, promoRedeem, getApiPlan },
}));
vi.mock('#lib/checkout.js', () => ({ openCheckout }));

import type { PlansMatrix, PublicPrice } from '#lib/types.js';

import Page from './+page.svelte';
import type { PageData } from './$types';

beforeEach(() => {
  authed.value = false;
  vi.clearAllMocks();
});

const price = (tier: PublicPrice['tier'], id: string): PublicPrice => ({
  id,
  tier,
  interval: 'month',
  amount_cents: 500,
  currency: 'usd',
  default: true,
});

// Both tiers on sale, so the assertions can count the warning across two cards rather
// than assume which one is present. No features and nothing enforced: the allowance rows
// are another subject entirely, and empty lists render the cards just as well.
const plans: PlansMatrix = {
  prices: [price('pro', 'price_pro'), price('ultra', 'price_ultra')],
  features: [],
  enforced: [],
};

// Typed by hand rather than as `PageData`, which declares `plans` as `null`: the loader's
// success branch does return a matrix, but the two branches collapse in the generated
// `$types`, and the page only ever reaches it through `plans?.`. A populated matrix is
// what production renders, so that is what the spec renders, and the mismatch is narrowed
// to this one boundary instead of being spread across four calls.
function renderPricing(matrix: PlansMatrix = plans) {
  return render(Page, {
    props: { data: { user: null, locale: 'en', plans: matrix, promo: '' } as unknown as PageData },
  });
}

describe('/pricing — the API plans', () => {
  it('lists both API plans and their commercial-use licence', async () => {
    renderPricing({
      ...plans,
      prices: [...plans.prices, price('api', 'price_api'), price('api_data', 'price_data')],
    });
    expect(await screen.findByRole('heading', { name: 'API', level: 3 })).toBeTruthy();
    expect(screen.getByRole('heading', { name: 'Data', level: 3 })).toBeTruthy();
    expect(screen.getByText(/An API plan licenses the data for use in your product/)).toBeTruthy();
    expect(screen.getByText('For builders')).toBeTruthy();
  });

  const apiPrice = (
    id: string,
    tier: 'api' | 'api_data',
    interval: 'month' | 'year',
    amount_cents: number,
  ): PublicPrice => ({ ...price(tier, id), interval, amount_cents, default: interval === 'month' });

  it('opens the API plans on yearly, each priced by its month', async () => {
    renderPricing({
      ...plans,
      prices: [
        ...plans.prices,
        apiPrice('api_m', 'api', 'month', 3900),
        apiPrice('api_y', 'api', 'year', 37200),
        apiPrice('data_m', 'api_data', 'month', 12900),
        apiPrice('data_y', 'api_data', 'year', 123600),
      ],
    });
    const yearly = await screen.findByRole('tab', { name: /Yearly\s*−20%/ });
    expect(yearly.getAttribute('aria-selected')).toBe('true');
    expect(screen.getByText('$31')).toBeTruthy();
    expect(screen.getByText('$372 billed yearly')).toBeTruthy();
    expect(screen.getByText('$103')).toBeTruthy();
    expect(screen.getByText('$1,236 billed yearly')).toBeTruthy();

    await fireEvent.click(screen.getByRole('tab', { name: 'Monthly' }));
    expect(screen.getByText('$39')).toBeTruthy();
    expect(screen.getByText('$129')).toBeTruthy();
    expect(screen.queryByText(/billed yearly/)).toBeNull();
  });

  it('sends the yearly API price to checkout unless monthly is picked', async () => {
    authed.value = true;
    getApiPlan.mockResolvedValue({ tier: '' });
    openCheckout.mockReturnValue(new Promise<void>(() => {}));
    renderPricing({
      ...plans,
      prices: [...plans.prices, apiPrice('api_m', 'api', 'month', 3900), apiPrice('api_y', 'api', 'year', 37200)],
    });
    await fireEvent.click(await screen.findByRole('button', { name: 'Get API' }));
    expect(openCheckout).toHaveBeenCalledWith('api_y');
  });

  it('keeps a tier sold only monthly on the yearly tab', async () => {
    renderPricing({
      ...plans,
      prices: [
        ...plans.prices,
        apiPrice('api_m', 'api', 'month', 3900),
        apiPrice('api_y', 'api', 'year', 37200),
        apiPrice('data_m', 'api_data', 'month', 12900),
      ],
    });
    await screen.findByRole('tab', { name: /Yearly/ });
    expect(screen.getByRole('heading', { name: 'Data', level: 3 })).toBeTruthy();
    expect(screen.getByText('$129')).toBeTruthy();
  });

  it('shows no API switch when only one interval is sold', async () => {
    renderPricing({
      ...plans,
      prices: [...plans.prices, price('api', 'price_api'), price('api_data', 'price_data')],
    });
    await screen.findByRole('heading', { name: 'API', level: 3 });
    expect(screen.queryByRole('tab')).toBeNull();
  });

  it('shows no API section when the product is not sold', async () => {
    renderPricing();
    await Promise.resolve();
    expect(screen.queryByRole('heading', { name: 'Jobs API', level: 2 })).toBeNull();
    expect(screen.queryByText('For builders')).toBeNull();
  });

  it('shows every price as the live one, with no coming price struck through', async () => {
    renderPricing({
      ...plans,
      prices: [...plans.prices, price('api', 'price_api'), price('api_data', 'price_data')],
    });
    await screen.findByRole('heading', { name: 'API', level: 3 });
    expect(screen.queryByText(/Price goes up on/)).toBeNull();
    expect(document.querySelector('s')).toBeNull();
  });

  it('hands the chosen price to the shared checkout flow and waits while it opens', async () => {
    authed.value = true;
    getApiPlan.mockResolvedValue({ tier: '' });
    openCheckout.mockReturnValue(new Promise<void>(() => {}));
    renderPricing();
    const upgrade = screen.getByRole('button', { name: 'Upgrade to Pro' }) as HTMLButtonElement;
    await fireEvent.click(upgrade);
    expect(openCheckout).toHaveBeenCalledWith('price_pro');
    // Busy while the session is being created, so a second click cannot open a second one.
    expect(upgrade.textContent?.trim()).toBe('Opening checkout…');
    expect(upgrade.disabled).toBe(true);
    expect(openCheckout).toHaveBeenCalledOnce();
    await fireEvent.click(upgrade);
    expect(openCheckout).toHaveBeenCalledOnce();
  });

  it('says so when the checkout does not open', async () => {
    authed.value = true;
    getApiPlan.mockResolvedValue({ tier: '' });
    openCheckout.mockRejectedValue(new Error('down'));
    renderPricing();
    await fireEvent.click(screen.getByRole('button', { name: 'Upgrade to Pro' }));
    expect(await screen.findByText(/Checkout is not available/)).toBeTruthy();
  });
});

describe('/pricing — saved-search alert frequency', () => {
  it('says free alerts are daily and that faster ones are a paid benefit', async () => {
    renderPricing();
    expect(await screen.findByText('Daily saved-search alerts by email, Telegram and push')).toBeTruthy();
    expect(screen.getByText('Instant or batched saved-search alerts, not only a daily digest')).toBeTruthy();
    expect(screen.queryByText('Alerts by email, Telegram and push')).toBeNull();
  });
});

describe('/pricing — the headline', () => {
  it('states the offer with the Pro price the backend sells', async () => {
    renderPricing();
    expect(
      await screen.findByRole('heading', {
        level: 1,
        name: 'Free to find a job. $5 a month for the AI that applies with you.',
      }),
    ).toBeTruthy();
  });

  it('names the plan instead of a price when no monthly Pro price is sold', async () => {
    renderPricing({ ...plans, prices: [price('ultra', 'price_ultra')] });
    expect(
      await screen.findByRole('heading', {
        level: 1,
        name: 'Free to find a job. Pro for the AI that applies with you.',
      }),
    ).toBeTruthy();
  });
});

describe('/pricing — the billing interval tabs', () => {
  it('offers three months between the month and the year, with its saving', async () => {
    const pro = price('pro', 'price_m');
    renderPricing({
      ...plans,
      prices: [
        { ...pro, amount_cents: 900 },
        { ...pro, id: 'price_q', interval: 'quarter', amount_cents: 2200, default: false },
        { ...pro, id: 'price_y', interval: 'year', amount_cents: 7900, default: false },
      ],
    });
    const tabs = await screen.findAllByRole('tab');
    expect(tabs.map((t) => t.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
      'Monthly',
      '3 months −19%',
      'Yearly −27%',
    ]);
    screen.getByRole('tab', { name: /3 months/ }).click();
    expect(await screen.findByText('$22 billed every 3 months')).toBeTruthy();
  });
});

describe('/pricing — whichever intervals are sold', () => {
  it('offers the tabs for a month and a quarter with no year', async () => {
    const pro = price('pro', 'price_m');
    renderPricing({ ...plans, prices: [pro, { ...pro, id: 'price_q', interval: 'quarter', amount_cents: 1200 }] });
    expect((await screen.findAllByRole('tab')).length).toBe(2);
  });

  it('shows the only price sold when it is not monthly', async () => {
    renderPricing({ ...plans, prices: [{ ...price('pro', 'price_q'), interval: 'quarter', amount_cents: 2200 }] });
    expect(await screen.findByText('$22 billed every 3 months')).toBeTruthy();
    expect(screen.getByText('$7.33')).toBeTruthy();
    // No monthly price to undercut, so nothing is struck through and no saving is claimed.
    expect(document.querySelector('s')).toBeNull();
    expect(screen.queryByText(/^Save /)).toBeNull();
    expect(screen.queryByRole('tab')).toBeNull();
  });
});

describe('/pricing — the billing interval', () => {
  const pro = (id: string, interval: PublicPrice['interval'], amount_cents: number): PublicPrice => ({
    ...price('pro', id),
    interval,
    amount_cents,
    default: interval === 'month',
  });

  it('opens on three months, priced per month, when a quarterly price is sold', async () => {
    renderPricing({
      ...plans,
      prices: [pro('m', 'month', 900), pro('q', 'quarter', 2200), pro('y', 'year', 7900)],
    });
    const tab = await screen.findByRole('tab', { name: /3 months/ });
    expect(tab.getAttribute('aria-selected')).toBe('true');
    // Headlined by its month, beside the monthly price it undercuts; the charge is underneath.
    expect(screen.getByText('$7.33')).toBeTruthy();
    expect(document.querySelector('s')?.textContent).toBe('$9');
    expect(screen.getByText('Instead of')).toBeTruthy();
    expect(screen.getByText('$22 billed every 3 months')).toBeTruthy();
    expect(screen.getByText('Save $5')).toBeTruthy();
  });

  it('prices the year by its month and says what it saves', async () => {
    renderPricing({
      ...plans,
      prices: [pro('m', 'month', 900), pro('q', 'quarter', 2200), pro('y', 'year', 7900)],
    });
    await fireEvent.click(await screen.findByRole('tab', { name: /Yearly/ }));
    expect(screen.getByText('$6.58')).toBeTruthy();
    expect(screen.getByText('$79 billed yearly')).toBeTruthy();
    expect(screen.getByText('Save $29')).toBeTruthy();
  });

  it('never offers a weekly price, even one the matrix carries', async () => {
    authed.value = true;
    getApiPlan.mockResolvedValue({ tier: '' });
    renderPricing({
      ...plans,
      prices: [pro('m', 'month', 900), pro('w', 'week', 300)],
    });
    await screen.findByRole('button', { name: 'Upgrade to Pro' });
    expect(screen.queryByText(/a week/)).toBeNull();
    expect(screen.queryAllByRole('tab')).toHaveLength(0);
  });

  it('sends the quarterly price to checkout when it is the default', async () => {
    authed.value = true;
    getApiPlan.mockResolvedValue({ tier: '' });
    openCheckout.mockReturnValue(new Promise<void>(() => {}));
    renderPricing({
      ...plans,
      prices: [pro('m', 'month', 900), pro('q', 'quarter', 2200), pro('y', 'year', 7900)],
    });
    await fireEvent.click(await screen.findByRole('button', { name: 'Upgrade to Pro' }));
    expect(openCheckout).toHaveBeenCalledWith('q');
  });

  it('falls back to monthly when no quarterly price is sold', async () => {
    renderPricing({ ...plans, prices: [pro('m', 'month', 900), pro('y', 'year', 7900)] });
    const tab = await screen.findByRole('tab', { name: /Monthly/ });
    expect(tab.getAttribute('aria-selected')).toBe('true');
    expect(screen.getByText('$9')).toBeTruthy();
    expect(document.querySelector('s')).toBeNull();
    expect(screen.queryByText(/billed/)).toBeNull();
  });
});

describe('/pricing — the App Store price', () => {
  // The iPhone app sells Pro at Apple's price, not this page's, and the 14-day refund
  // above is ours to give only for a web purchase.
  it('says the prices are for the web and that Apple manages and refunds App Store subscriptions', async () => {
    renderPricing();
    expect(
      await screen.findByText(/Pro in the iPhone app is sold through the App Store at its own price/),
    ).toBeTruthy();
    expect(screen.getByText(/The prices on this page are for the web\./)).toBeTruthy();
    expect(screen.getByText(/App Store subscriptions are managed and refunded through\s+Apple\./)).toBeTruthy();
    // Our own refund promise names the web, so it is not read as covering an App Store purchase.
    expect(screen.getByText(/Bought on the web and not what you expected\? Email us within 14 days/)).toBeTruthy();
  });
});
