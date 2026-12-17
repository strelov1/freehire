import { describe, expect, it } from 'vitest';
import { priceTag, savingPercent } from './planPrice.js';
import type { PublicPrice } from './types.js';

const price = (interval: PublicPrice['interval'], amount_cents: number, currency = 'usd'): PublicPrice => ({
  id: `price_${interval}`,
  tier: 'pro',
  interval,
  amount_cents,
  currency,
  default: interval === 'month',
});

const monthly = price('month', 900);

describe('priceTag', () => {
  it('headlines a yearly price by its month, beside the monthly price it undercuts', () => {
    expect(priceTag(price('year', 7900), monthly)).toEqual({
      amount: '$6.58',
      per: 'month',
      regular: '$9',
      billed: '$79 billed yearly',
      saving: '$29',
    });
  });

  it('says how often three months are charged', () => {
    expect(priceTag(price('quarter', 2200), monthly)).toEqual({
      amount: '$7.33',
      per: 'month',
      regular: '$9',
      billed: '$22 billed every 3 months',
      saving: '$5',
    });
  });

  it('prices the API year by a whole-dollar month', () => {
    expect(priceTag({ ...price('year', 37200), tier: 'api' }, { ...price('month', 3900), tier: 'api' })).toEqual({
      amount: '$31',
      per: 'month',
      regular: '$39',
      billed: '$372 billed yearly',
      saving: '$96',
    });
  });

  it('states a monthly price as it is, with nothing struck through', () => {
    expect(priceTag(monthly, monthly)).toEqual({
      amount: '$9',
      per: 'month',
      regular: null,
      billed: null,
      saving: null,
    });
  });

  it('strikes nothing through when there is no monthly price to compare with', () => {
    const tag = priceTag(price('quarter', 2200), null);
    expect([tag.amount, tag.regular, tag.billed, tag.saving]).toEqual([
      '$7.33',
      null,
      '$22 billed every 3 months',
      null,
    ]);
  });

  it('claims no saving a longer price does not make', () => {
    const tag = priceTag(price('year', 12000), monthly);
    expect([tag.regular, tag.saving]).toEqual([null, null]);
  });

  it('compares nothing across currencies', () => {
    const tag = priceTag(price('year', 7900), price('month', 900, 'eur'));
    expect([tag.regular, tag.saving]).toEqual([null, null]);
  });
});

describe('savingPercent', () => {
  it('rounds the saving against the same months paid monthly', () => {
    expect(savingPercent(price('quarter', 2200), monthly)).toBe(19);
    expect(savingPercent(price('year', 7900), monthly)).toBe(27);
    expect(savingPercent(price('year', 37200), price('month', 3900))).toBe(21);
  });

  it('is zero without a saving or a price to compare', () => {
    expect(savingPercent(monthly, monthly)).toBe(0);
    expect(savingPercent(price('year', 12000), monthly)).toBe(0);
    expect(savingPercent(null, monthly)).toBe(0);
    expect(savingPercent(price('year', 7900), null)).toBe(0);
  });
});
