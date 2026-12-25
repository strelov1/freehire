import { describe, expect, it } from 'vitest';
import {
  beginCheckoutTracking,
  cancelCheckoutTracking,
  checkoutOrigin,
  claimCheckoutPurchase,
  notePreviousPath,
} from './purchaseTracking';
import type { BillingPaymentAttempt } from './types';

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
const now = Date.parse('2026-11-15T12:00:00Z');
const charge: BillingPaymentAttempt = {
  id: 'ch_new',
  date: new Date(now + 1000).toISOString(),
  amount_cents: 1234,
  amount_refunded_cents: 0,
  currency: 'usd',
  status: 'succeeded',
};
describe('checkout purchase attribution', () => {
  it('requires a checkout and a new confirmed charge, then claims it once', () => {
    const store = storage();
    expect(claimCheckoutPurchase(7, [charge], store, now + 2000)).toBeNull();
    beginCheckoutTracking(7, ['ch_old'], store, now);
    expect(
      claimCheckoutPurchase(
        7,
        [
          { ...charge, id: 'ch_old' },
          { ...charge, status: 'failed' },
        ],
        store,
        now + 2000,
      ),
    ).toBeNull();
    expect(claimCheckoutPurchase(7, [charge], store, now + 2000)).toEqual({
      transaction_id: 'ch_new',
      value: 12.34,
      currency: 'USD',
    });
    expect(claimCheckoutPurchase(7, [charge], store, now + 2000)).toBeNull();
  });
  it('rejects other accounts, old charges and expired checkouts', () => {
    const store = storage();
    beginCheckoutTracking(7, [], store, now);
    expect(claimCheckoutPurchase(8, [charge], store, now + 2000)).toBeNull();
    expect(
      claimCheckoutPurchase(7, [{ ...charge, date: new Date(now - 11 * 60 * 1000).toISOString() }], store, now + 2000),
    ).toBeNull();
    expect(claimCheckoutPurchase(7, [charge], store, now + 86400001)).toBeNull();
  });
  it('converts zero-decimal and provider-specific currencies', () => {
    for (const [currency, value] of [
      ['jpy', 1234],
      ['isk', 12.34],
    ] as const) {
      const store = storage();
      beginCheckoutTracking(7, [], store, now);
      expect(claimCheckoutPurchase(7, [{ ...charge, currency }], store, now + 2000)?.value).toBe(value);
    }
  });
  it('accepts a new successful charge with browser clocks five minutes ahead or behind', () => {
    for (const offset of [-300000, 300000]) {
      const store = storage();
      beginCheckoutTracking(7, ['ch_old'], store, now + offset);
      expect(claimCheckoutPurchase(7, [charge], store, now + offset + 30000)?.transaction_id).toBe('ch_new');
    }
  });
  it('ignores corrupt or unavailable storage', () => {
    const store = storage();
    store.setItem('fh:checkout', '{');
    expect(claimCheckoutPurchase(7, [charge], store, now)).toBeNull();
  });
});

describe('checkoutOrigin', () => {
  const loc = { pathname: '/pricing', origin: 'https://freehire.me' };

  it('reports the referring host or same-site path after a full load', () => {
    expect(checkoutOrigin(loc, 'https://chatgpt.com/c/abc?x=1')).toEqual({ source: '/pricing', from: 'chatgpt.com' });
    expect(checkoutOrigin(loc, 'https://freehire.me/assistant?q=secret')).toEqual({
      source: '/pricing',
      from: '/assistant',
    });
    expect(checkoutOrigin(loc, '')).toEqual({ source: '/pricing', from: '' });
  });

  it('prefers the in-app page navigated from, ignoring same-page navigations', () => {
    notePreviousPath('/jobs/abc', '/pricing');
    notePreviousPath('/pricing', '/pricing');
    expect(checkoutOrigin(loc, 'https://chatgpt.com/')).toEqual({ source: '/pricing', from: '/jobs/abc' });
  });
});

describe('cancelCheckoutTracking', () => {
  it('drops an armed checkout on request, and never throws when storage refuses', () => {
    const store = storage();
    beginCheckoutTracking(7, [], store, now);
    cancelCheckoutTracking(store);
    expect(store.getItem('fh:checkout')).toBeNull();
    expect(() =>
      cancelCheckoutTracking({
        getItem: () => null,
        setItem: () => {},
        removeItem: () => {
          throw new Error('QuotaExceededError');
        },
      }),
    ).not.toThrow();
  });
});
