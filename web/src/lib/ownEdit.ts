// What one person changed in one form, made to a value that others write too: another tab, a CV
// upload, the assistant. The form shows an older copy of that value, so it must save the change
// and not the copy.

export function same(a: unknown, b: unknown): boolean {
  return JSON.stringify(a) === JSON.stringify(b);
}

/** `stored` with the change from `from` to `to` made to it, and everything else left as it is.
 *  A list gains and loses items one by one. An object changes field by field, a list among
 *  them item by item again and any other value as a whole. */
export function withEdit<T>(stored: T, from: T, to: T): T {
  if (!isFields(from) || !isFields(to)) return edited(stored, from, to) as T;
  const next: Record<string, unknown> = isFields(stored) ? { ...stored } : {};
  for (const field of Object.keys({ ...from, ...to })) {
    next[field] = edited(next[field], from[field], to[field]);
  }
  return next as T;
}

function isFields(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function edited(stored: unknown, from: unknown, to: unknown): unknown {
  if (same(from, to)) return stored;
  if (same(stored, from) || !(Array.isArray(from) || Array.isArray(to))) return to;
  // An absent list is an empty one.
  const [held, before, after] = [items(stored), items(from), items(to)];
  return [
    ...held.filter((item) => has(after, item) || !has(before, item)),
    ...after.filter((item) => !has(before, item) && !has(held, item)),
  ];
}

const items = (list: unknown) => (list ?? []) as unknown[];
const has = (list: unknown[], item: unknown) => list.some((other) => same(other, item));
