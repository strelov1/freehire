import { formatMinorUnits } from '#lib/money.js';
import type { PublicPrice } from '#lib/types.js';

/** A price as a headline amount: "$9" when it has no cents, "$7.33" when it does. */
export const money = (p: Pick<PublicPrice, 'amount_cents' | 'currency'>): string =>
  formatMinorUnits(p.amount_cents, p.currency, undefined, { trimWhole: true });

/** How many months one payment covers. A week is not a share of a month, so it has none. */
const MONTHS: Partial<Record<PublicPrice['interval'], number>> = { month: 1, quarter: 3, year: 12 };

const BILLED: Partial<Record<PublicPrice['interval'], string>> = {
  quarter: 'billed every 3 months',
  year: 'billed yearly',
};

/** What the same months cost paid monthly, beyond what `p` charges for them, in minor units.
 *  Zero when `p` is monthly, saves nothing, or is in another currency than the monthly price. */
function savedCents(p: PublicPrice, monthly: PublicPrice | null): number {
  const months = MONTHS[p.interval];
  if (!monthly || !months || months === 1 || monthly.currency !== p.currency) return 0;
  return Math.max(0, monthly.amount_cents * months - p.amount_cents);
}

/** What a longer price saves against the same months paid monthly, as a whole percentage.
 *  Zero when there is no real saving: a "save 0%" badge is worse than none. */
export function savingPercent(p: PublicPrice | null, monthly: PublicPrice | null): number {
  if (!p || !monthly) return 0;
  const saved = savedCents(p, monthly);
  return saved > 0 ? Math.round((saved / (saved + p.amount_cents)) * 100) : 0;
}

/** How a plan card states one price. */
export type PriceTag = {
  /** The headline amount: what the price comes to a month, or a week for a weekly one. */
  amount: string;
  per: 'month' | 'week';
  /** The monthly price, struck through beside a longer price that undercuts it. */
  regular: string | null;
  /** What is charged and how often, under a price that is not monthly: "$79 billed yearly". */
  billed: string | null;
  /** What a longer price saves over its term against paying monthly: "$29". */
  saving: string | null;
};

/** A longer price is headlined by what it comes to a month, beside the monthly price it
 *  undercuts, so the saving reads at a glance; what is actually charged goes underneath. */
export function priceTag(p: PublicPrice, monthly: PublicPrice | null): PriceTag {
  const months = MONTHS[p.interval];
  if (!months) return { amount: money(p), per: 'week', regular: null, billed: null, saving: null };
  const saved = savedCents(p, monthly);
  return {
    amount: money({ ...p, amount_cents: Math.round(p.amount_cents / months) }),
    per: 'month',
    regular: saved > 0 && monthly ? money(monthly) : null,
    billed: months > 1 ? `${money(p)} ${BILLED[p.interval]}` : null,
    saving: saved > 0 ? money({ ...p, amount_cents: saved }) : null,
  };
}
