import { afterEach, describe, expect, it, vi } from 'vitest';

// The API reference is generated from these rows and committed, and CI fails when the
// committed copy differs: a row that reads the clock turns main red on 1 January.
async function rowsAt(date: string) {
  vi.setSystemTime(new Date(date));
  vi.resetModules();
  const { FILTER_FACETS, COMPANY_FILTERS } = await import('./filters');
  return [...FILTER_FACETS, ...COMPANY_FILTERS].map((f) => `${f.param}: ${f.values}`);
}

describe('documented filter values', () => {
  afterEach(() => vi.useRealTimers());

  it('do not depend on the date', async () => {
    vi.useFakeTimers({ toFake: ['Date'] });

    expect(await rowsAt('2030-06-01')).toEqual(await rowsAt('2027-06-01'));
  });
});
