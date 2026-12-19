import { describe, expect, it } from 'vitest';
import { pinScope } from './feedScope';

describe('pinScope', () => {
  it('sets each scope param over the visitor value', () => {
    const p = pinScope(new URLSearchParams('source_type=aggregator&skills=go'), { source_type: 'ats,company' });
    expect(p.get('source_type')).toBe('ats,company');
    expect(p.get('skills')).toBe('go');
  });

  // An exclusion of the pinned values would empty the positive filter and widen the
  // feed past its scope; `_mode=and` over a comma-joined pin would match nothing.
  it("drops the visitor's exclusion and match mode for a pinned param only", () => {
    const p = pinScope(
      new URLSearchParams('source_type_exclude=ats,company&source_type_mode=and&skills=go,rust&skills_mode=and'),
      { source_type: 'ats,company' },
    );
    expect(p.has('source_type_exclude')).toBe(false);
    expect(p.has('source_type_mode')).toBe(false);
    expect(p.get('skills_mode')).toBe('and');
  });

  // Excluding a value the pin does not name narrows the feed without touching its
  // scope, so it survives: a Germany role page keeps `countries_exclude=us`.
  it('keeps exclusions that do not conflict with the pinned values', () => {
    const p = pinScope(new URLSearchParams('countries_exclude=de,us'), { countries: 'de' });
    expect(p.get('countries')).toBe('de');
    expect(p.get('countries_exclude')).toBe('us');
  });

  it('drops an exclusion of only the pinned value', () => {
    const p = pinScope(new URLSearchParams('company_slug_exclude=acme'), { company_slug: 'acme' });
    expect(p.get('company_slug')).toBe('acme');
    expect(p.has('company_slug_exclude')).toBe(false);
  });

  // The API folds category/regions values to lowercase, so `BACKEND` beside a
  // `backend` pin names the pinned value itself and must not survive as an exclusion.
  it('drops an exclusion that only differs from the pin by case on a case-folded facet', () => {
    const p = pinScope(new URLSearchParams('category_exclude=BACKEND,Design'), { category: 'backend' });
    expect(p.get('category_exclude')).toBe('Design');
  });

  // Shared links may repeat a parameter; the browser joins them, so the server-side
  // pin must read them all or the two searches disagree.
  it('reads exclusions from repeated parameters', () => {
    const p = pinScope(new URLSearchParams('countries_exclude=us&countries_exclude=ca'), { countries: 'de' });
    expect(p.get('countries_exclude')).toBe('us,ca');
    expect(p.getAll('countries_exclude')).toHaveLength(1);
  });

  // The API resolves skill aliases to canonical tags, so `golang` beside a `go` pin
  // names the pinned value itself — alone or in a repeated parameter.
  it('drops a skill exclusion that is an alias of the pinned skill', () => {
    expect(pinScope(new URLSearchParams('skills_exclude=golang,rust'), { skills: 'go' }).get('skills_exclude')).toBe(
      'rust',
    );
    expect(
      pinScope(new URLSearchParams('skills_exclude=rust&skills_exclude=golang'), { skills: 'go' }).get(
        'skills_exclude',
      ),
    ).toBe('rust');
  });
});
