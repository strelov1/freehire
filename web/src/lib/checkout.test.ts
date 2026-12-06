import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { openCheckout } from './checkout';
import { beginCheckoutTracking } from './purchaseTracking';

const { billingCheckout, billingAttempts, me, track } = vi.hoisted(() => ({
  billingCheckout: vi.fn(),
  billingAttempts: vi.fn(),
  me: vi.fn(),
  track: vi.fn(),
}));
vi.mock('./api.js', () => ({ api: { billingCheckout, billingAttempts, me } }));
vi.mock('./analytics.js', () => ({ track }));

function storage() {
  const values = new Map<string, string>();
  return {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => {
      values.set(key, value);
    },
    removeItem: (key: string) => {
      values.delete(key);
    },
  };
}
const session = storage();
const attempt = { id: 'ch_x', date: new Date().toISOString(), amount_cents: 500, currency: 'usd', status: 'succeeded' };
const pending = () => JSON.parse(session.getItem('fh:checkout') ?? 'null');

// The `unit` project runs in plain Node with no `window`: one is stubbed so the redirect has
// somewhere to land, and the test reads it back.
const navigated = vi.fn();
beforeEach(() => {
  vi.clearAllMocks();
  me.mockResolvedValue({ id: 7 });
  // A marker left by an earlier attempt: it must not outlive this one.
  beginCheckoutTracking(7, ['ch_older'], session, Date.now() - 1000);
  vi.stubGlobal('sessionStorage', session);
  vi.stubGlobal('window', {
    location: {
      set href(url: string) {
        navigated(url);
      },
    },
  });
  billingAttempts.mockResolvedValue([{ ...attempt, id: 'ch_before' }]);
  billingCheckout.mockResolvedValue({ url: 'https://checkout.example/s' });
});
afterEach(() => vi.unstubAllGlobals());

describe('openCheckout', () => {
  it('records the intent, arms the purchase for the account, then opens the session', async () => {
    await openCheckout('price_m');
    expect(track).toHaveBeenCalledWith('checkout_start', { price_id: 'price_m' });
    expect(billingAttempts).toHaveBeenCalledOnce();
    expect(pending()).toMatchObject({ userId: 7, chargeIds: ['ch_before'] });
    expect(Date.now() - pending().started).toBeLessThan(5000);
    expect(billingCheckout).toHaveBeenCalledWith('price_m');
    expect(navigated).toHaveBeenCalledWith('https://checkout.example/s');
  });

  it('disarms when the session is not created, and rethrows for the caller to word', async () => {
    billingCheckout.mockRejectedValue(new Error('down'));
    await expect(openCheckout('price_m')).rejects.toThrow('down');
    expect(track).toHaveBeenCalledWith('checkout_start', { price_id: 'price_m' });
    expect(pending()).toBeNull();
  });

  it('clears a stale marker when nobody is signed in', async () => {
    me.mockRejectedValue(new Error('401'));
    await openCheckout('price_m');
    expect(billingCheckout).toHaveBeenCalledWith('price_m');
    expect(pending()).toBeNull();
  });

  it('arms for the account the server reports, not the one the page loaded with', async () => {
    // Another tab signed in as account 8 since this page rendered for account 7.
    me.mockResolvedValue({ id: 8 });
    await openCheckout('price_m');
    expect(pending()).toMatchObject({ userId: 8 });
  });

  it('never lets a failing attribution read stop the payment', async () => {
    billingAttempts.mockRejectedValue(new Error('down'));
    await openCheckout('price_m');
    expect(billingCheckout).toHaveBeenCalledWith('price_m');
    expect(pending()).toBeNull();
  });

  it('is inert without a window: the intent is still recorded, no read, no redirect crash', async () => {
    vi.stubGlobal('sessionStorage', undefined);
    await openCheckout('price_m');
    expect(track).toHaveBeenCalledWith('checkout_start', { price_id: 'price_m' });
    expect(billingAttempts).not.toHaveBeenCalled();
    expect(billingCheckout).toHaveBeenCalledWith('price_m');
  });

  it('still opens the session when the browser refuses storage access', async () => {
    Object.defineProperty(globalThis, 'sessionStorage', {
      configurable: true,
      get() {
        throw new DOMException('The operation is insecure.', 'SecurityError');
      },
    });
    try {
      await openCheckout('price_m');
      billingCheckout.mockRejectedValueOnce(new Error('provider down'));
      await expect(openCheckout('price_m')).rejects.toThrow('provider down');
    } finally {
      Object.defineProperty(globalThis, 'sessionStorage', { configurable: true, writable: true, value: undefined });
    }
    expect(billingCheckout).toHaveBeenCalledWith('price_m');
    expect(navigated).toHaveBeenCalledWith('https://checkout.example/s');
  });
});
