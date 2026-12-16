import { describe, expect, it } from 'vitest';
import { normalizeTitle, titleOptions, titlesQueryLength } from './profileTitles';
import { MAX_TITLES_QUERY_LENGTH } from './profileLimits';
import type { ApiSuggestion } from './types';

const title = (text: string, jobs: number): ApiSuggestion => ({ text, jobs, parts: [{ kind: 'title', text }] });

describe('titleOptions', () => {
  it('offers the saved titles, then suggested titles with their jobs, then the typed text', () => {
    const got = titleOptions(['Product Manager'], 'product own', [title('Product Owner', 4330)]);
    expect(got).toEqual([
      { value: 'Product Manager', label: 'Product Manager', count: undefined },
      { value: 'Product Owner', label: 'Product Owner', count: 4330 },
      { value: 'product own', label: 'product own', count: undefined },
    ]);
  });

  it('offers a title once, whatever its letter case', () => {
    const got = titleOptions(['Product Owner'], 'PRODUCT OWNER', [title('product owner', 10)]);
    expect(got.map((o) => o.value)).toEqual(['Product Owner']);
  });

  it('skips rows that name more than a title', () => {
    const titleAndCompany: ApiSuggestion = {
      text: 'Менеджер ПО Старт',
      jobs: 11,
      parts: [
        { kind: 'title', text: 'Менеджер ПО' },
        { kind: 'company', slug: 'start', text: 'Старт' },
      ],
    };
    expect(titleOptions([], 'менеджер по продукту', [titleAndCompany]).map((o) => o.value)).toEqual([
      'менеджер по продукту',
    ]);
  });

  it('offers no blank, one-letter or over-long typed text', () => {
    expect(titleOptions([], '   ', [])).toEqual([]);
    expect(titleOptions([], ' P ', [])).toEqual([]);
    expect(titleOptions([], 'x'.repeat(101), [])).toEqual([]);
  });

  it('counts a title in code points, as the server does', () => {
    // 51 code points, 102 UTF-16 units: within the 100-character cap.
    const astral = '𠮷'.repeat(51);
    expect(titleOptions([], astral, []).map((o) => o.value)).toEqual([astral]);
    expect(titleOptions([], '𠮷'.repeat(101), [])).toEqual([]);
  });

  it('keeps every saved title on offer, so each can be removed', () => {
    const long = 'x'.repeat(120);
    expect(titleOptions([long], '', []).map((o) => o.value)).toEqual([long]);
  });
});

describe('normalizeTitle', () => {
  it('drops the title search quotes and folds whitespace', () => {
    expect(normalizeTitle('  "Senior   Product\tOwner" ')).toBe('Senior Product Owner');
  });
});

describe('titlesQueryLength', () => {
  // The same lists the server's NormalizeTitles test bounds (titles_test.go).
  const five = (fill: string, n: number) => Array.from({ length: 5 }, (_, i) => `${i} ${fill.repeat(n)}`);

  it('fits five long Latin titles and not five long Cyrillic ones', () => {
    expect(titlesQueryLength(five('x', 98))).toBe(586);
    expect(titlesQueryLength(five('x', 98))).toBeLessThanOrEqual(MAX_TITLES_QUERY_LENGTH);
    expect(titlesQueryLength(five('я', 40))).toBeGreaterThan(MAX_TITLES_QUERY_LENGTH);
    expect(titlesQueryLength(five('я', 40).slice(0, 3))).toBe(776);
  });
});
