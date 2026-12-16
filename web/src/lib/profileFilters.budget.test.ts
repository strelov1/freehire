import { describe, it, expect } from 'vitest';
import { filtersToParams } from './facetModel';
import { filtersFromProfile } from './profileFilters';
import { mkProfile } from './profileFiltersTestUtils';
import type { LocationPreferences, UserProfile } from './types';

describe('filtersFromProfile', () => {
  describe('bounding the skills contribution', () => {
    // Longer than any real dictionary skill name, to model the free-text worst case
    // rather than the ~8-character average a real pick from the skill picker produces.
    const longSkills = (prefix: string, count: number) =>
      Array.from({ length: count }, (_, i) => `${prefix}-${String(i).padStart(50, '0')}`);

    const location: LocationPreferences = {
      work_modes: ['remote', 'onsite', 'hybrid'],
      remote: { regions: ['latam', 'eu', 'apac'], countries: Array.from({ length: 20 }, (_, i) => `c${i}`) },
      base: { country: 'br', city: 'Florianópolis' },
      relocation: {
        open: true,
        regions: ['africa', 'mena'],
        countries: Array.from({ length: 20 }, (_, i) => `r${i}`),
        cities: Array.from({ length: 10 }, (_, i) => `City${i}`),
      },
    };
    // Cyrillic titles up to the store's bound on their encoded length: a percent escape
    // makes each letter six characters long.
    const cyrillicTitles = Array.from({ length: 3 }, (_, i) => `${i} ${'я'.repeat(40)}`);
    const queryOf = (profile: UserProfile) => filtersToParams(filtersFromProfile(profile)).toString();
    // Two hundred distinct three-character values after `prefix`, a whole list at its cap.
    const tokens = (prefix: string) =>
      Array.from({ length: 200 }, (_, i) => `${prefix}${String.fromCharCode(97 + Math.floor(i / 10))}${i % 10}`);

    it('keeps the query well under the server-side length limit for a maximally sized profile', () => {
      // Every list the seeder reads at its stored cap, so a budget added for one more list
      // is measured against the others rather than alone.
      const profile = mkProfile(
        ['backend', 'devops'],
        longSkills('skill', 200),
        location,
        longSkills('avoid', 200),
        longSkills('source', 200),
        longSkills('company', 200),
        cyrillicTitles,
      );
      // The saved-search service's own bound (internal/search/savedsearch/savedsearch.go);
      // duplicated as a literal because this module stays free of any Go/API import.
      expect(queryOf(profile).length).toBeLessThan(4000);
    });

    it('budgets a list by its escaped length, so non-Latin skills keep the alert under the bound', () => {
      // Each letter escapes to six characters: counted as typed, 800 of them came to 4,800.
      const cyrillic = (prefix: string) =>
        Array.from({ length: 200 }, (_, i) => `${String(i).padStart(2, '0')}${prefix}${'я'.repeat(31)}`);
      const profile = mkProfile(['backend'], cyrillic('с'), location, cyrillic('и'), [], [], cyrillicTitles);
      expect(queryOf(profile).length).toBeLessThan(4000);
    });

    it('takes followed titles out of the skill budgets, so the whole alert stays under the bound', () => {
      // Every list at its budget, onsite work with ten long Cyrillic relocation cities, and three
      // titles near their own bound: before the titles took their room from the skills, the
      // whole query came to 4,086.
      const cities = [
        'Петропавловск-Камчатский',
        'Комсомольск-на-Амуре',
        'Переславль-Залесский',
        'Орехово-Зуево',
        'Ростов-на-Дону',
        'Гусь-Хрустальный',
        'Ленинск-Кузнецкий',
        'Каменск-Шахтинский',
        'Каменск-Уральский',
        'Южно-Сахалинск',
      ];
      const onsite: LocationPreferences = {
        work_modes: ['onsite'],
        remote: { regions: [], countries: [] },
        base: {},
        relocation: { open: true, regions: [], countries: [], cities },
      };
      const lists = [tokens('s'), onsite, tokens('a'), tokens('r'), tokens('c')] as const;
      const without = queryOf(mkProfile(['backend'], ...lists));
      const withTitles = queryOf(mkProfile(['backend'], ...lists, cyrillicTitles));
      expect(withTitles.length).toBeLessThan(4000);
      expect(withTitles.length).toBeLessThanOrEqual(without.length + 'q='.length + '&'.length);
    });

    it('charges each comma its escape, so many short values keep the alert under the bound', () => {
      // A comma escapes to three characters: counted as one, 200 three-letter skills
      // overran their budget by half.
      const profile = mkProfile(
        ['backend'],
        tokens('s'),
        location,
        tokens('a'),
        tokens('r'),
        tokens('c'),
        cyrillicTitles,
      );
      expect(queryOf(profile).length).toBeLessThan(4000);
    });

    it('truncates skills as a prefix of the profile’s own order, not a scattered subset', () => {
      const skills = longSkills('skill', 200);
      const p = filtersToParams(filtersFromProfile(mkProfile([], skills)));
      const kept = p.getAll('skills')[0]?.split(',') ?? [];
      expect(kept.length).toBeGreaterThan(0);
      expect(kept.length).toBeLessThan(skills.length);
      expect(skills.slice(0, kept.length)).toEqual(kept);
    });

    it('truncates excluded skills independently of included skills', () => {
      const excluded = longSkills('avoid', 200);
      const p = filtersToParams(filtersFromProfile(mkProfile([], ['go'], null, excluded)));
      const kept = p.getAll('skills_exclude')[0]?.split(',') ?? [];
      expect(kept.length).toBeGreaterThan(0);
      expect(kept.length).toBeLessThan(excluded.length);
      expect(p.getAll('skills')).toEqual(['go']);
    });

    it('leaves an ordinary profile’s skills untouched', () => {
      const skills = ['go', 'kubernetes', 'terraform', 'postgres'];
      const p = filtersToParams(filtersFromProfile(mkProfile([], skills)));
      expect(p.getAll('skills')).toEqual([skills.join(',')]);
    });
  });
});
