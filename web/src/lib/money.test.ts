import { describe, expect, it } from 'vitest';
import { formatMinorUnits } from './money';

// The expected strings are built with Intl rather than written out, because the separators
// and symbol placement are the RUNTIME's business and vary with its locale. What is being
// asserted here is only the divisor — which unit amount the minor amount stands for — and
// that is the whole of what this function decides.
const asCurrency = (amount: number, code: string) =>
  new Intl.NumberFormat(undefined, { style: 'currency', currency: code }).format(amount);

describe('formatMinorUnits', () => {
  it('yields the unit amount that its own rendering divides by, in every currency class', () => {
    // One formatter for both the divisor and the string: the two cannot disagree.
    for (const [minor, code, value] of [
      [500, 'usd', 5],
      [1234, 'jpy', 1234],
      [5000, 'kwd', 5],
      [500, 'isk', 5],
      [500, '', 5],
    ] as const) {
      expect(formatMinorUnits(minor, code, 'en')).toBe(asCurrency(value, code ? code.toUpperCase() : 'USD'));
    }
  });

  it('divides by a hundred where the currency has two decimals', () => {
    expect(formatMinorUnits(500, 'usd')).toBe(asCurrency(5, 'USD'));
    expect(formatMinorUnits(4900, 'eur')).toBe(asCurrency(49, 'EUR'));
  });

  it('divides by nothing where the currency has none', () => {
    expect(formatMinorUnits(1000, 'jpy')).toBe(asCurrency(1000, 'JPY'));
  });

  it('divides by a thousand where the currency has three decimals', () => {
    expect(formatMinorUnits(5000, 'kwd')).toBe(asCurrency(5, 'KWD'));
  });

  // Stripe's exceptions: no decimals, but the amount still arrives multiplied by a hundred.
  // Taking Intl's exponent at face value here would print 500 for a charge of 5.
  it('divides by a hundred for the currencies Stripe encodes that way anyway', () => {
    expect(formatMinorUnits(500, 'isk')).toBe(asCurrency(5, 'ISK'));
    expect(formatMinorUnits(1800000, 'ugx')).toBe(asCurrency(18000, 'UGX'));
  });

  it('falls back to dollars when the provider sent no currency', () => {
    expect(formatMinorUnits(500, '')).toBe(asCurrency(5, 'USD'));
  });

  it('drops a zero fraction only when asked, and keeps real cents', () => {
    expect(formatMinorUnits(500, 'usd', 'en')).toBe('$5.00');
    expect(formatMinorUnits(500, 'usd', 'en', { trimWhole: true })).toBe('$5');
    expect(formatMinorUnits(499, 'usd', 'en', { trimWhole: true })).toBe('$4.99');
    expect(formatMinorUnits(1000, 'jpy', 'en', { trimWhole: true })).toBe('¥1,000');
  });
});
