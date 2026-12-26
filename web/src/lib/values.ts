// Plain values, as the stores compare them. Pages that edit nothing load the stores too, so what
// only a form needs stays out of this file (see ownEdit.ts).

export function same(a: unknown, b: unknown): boolean {
  return JSON.stringify(a) === JSON.stringify(b);
}
