// Plain values, as the stores compare and change them. Pages that edit nothing load the stores
// too, so what only a form needs stays out of this file (see ownEdit.ts).

export function same(a: unknown, b: unknown): boolean {
  return JSON.stringify(a) === JSON.stringify(b);
}

/** `list` with `value` added at the end or taken out; unchanged when it is that way already. */
export function withValue(list: string[], value: string, on: boolean): string[] {
  if (list.includes(value) === on) return list;
  return on ? [...list, value] : list.filter((v) => v !== value);
}
