import { describe, expect, it } from 'vitest';

import type { Course } from './api-types';
import {
  courseFiltersFromParams,
  courseFiltersToParams,
  courseJsonLd,
  courseListSeo,
  formatDuration,
  languageLabel,
  priceLabel,
} from './courses';

const filters = (qs: string) => courseFiltersFromParams(new URLSearchParams(qs));

describe('courseFiltersFromParams', () => {
  it('keeps known values and drops junk', () => {
    const f = filters('q=+go+&level=beginner,wizard&source=coursera&language=EN&language=english&skill=c%2B%2B');
    expect(courseFiltersToParams(f).toString()).toBe('q=go&source=coursera&level=beginner&language=en&skill=c%2B%2B');
  });

  it('keeps a provider name with a comma whole', () => {
    expect(filters('provider=University+of+California%2C+Davis').provider).toEqual(['University of California, Davis']);
  });

  it('drops the empty values a form submits', () => {
    expect(courseFiltersToParams(filters('q=&source=&level=&language=')).size).toBe(0);
  });
});

describe('courseListSeo', () => {
  it('indexes the bare list and its pages, not a filtered view', () => {
    expect(courseListSeo('https://x.test', filters(''), 2, 100)).toEqual({
      canonical: 'https://x.test/courses?page=2',
      robots: undefined,
    });
    expect(courseListSeo('https://x.test', filters('level=advanced'), 1, 5).robots).toBe('noindex, follow');
    expect(courseListSeo('https://x.test', filters(''), 1, 0).robots).toBe('noindex, follow');
  });
});

describe('labels', () => {
  it('words a duration', () => {
    expect([formatDuration(0.5), formatDuration(1.5), formatDuration(96), formatDuration(null)]).toEqual([
      '30 min',
      '1.5 hours',
      '96 hours',
      null,
    ]);
    expect(formatDuration(1)).toBe('1 hour');
    // Stored to a hundredth of an hour: minutes come back whole, hours read to a tenth.
    expect([formatDuration(0.33), formatDuration(1.77), formatDuration(1.02)]).toEqual([
      '20 min',
      '1.8 hours',
      '1 hour',
    ]);
  });

  it('names a language, and passes an unknown code through', () => {
    expect([languageLabel('pt'), languageLabel('')]).toEqual(['Portuguese', '']);
  });

  it('states a price only when the source does', () => {
    expect([priceLabel(true), priceLabel(false), priceLabel(null)]).toEqual(['Free', 'Paid', null]);
  });
});

describe('courseJsonLd', () => {
  it('names the course and its provider', () => {
    const ld = courseJsonLd({
      title: 'Go',
      summary: 'Learn Go',
      url: 'https://e.test/go',
      provider: 'MITx',
      language: 'en',
      is_free: true,
      level: 'beginner',
    } as Course);
    expect(ld).toMatchObject({
      '@type': 'Course',
      name: 'Go',
      description: 'Learn Go',
      provider: { '@type': 'Organization', name: 'MITx' },
      inLanguage: 'en',
      isAccessibleForFree: true,
      educationalLevel: 'Beginner',
    });
  });

  it('states nothing the source did not', () => {
    const ld = courseJsonLd({ title: 'Go', url: 'https://e.test/go', is_free: null } as Course);
    expect(Object.keys(ld)).toEqual(['@context', '@type', 'name', 'url']);
  });
});
