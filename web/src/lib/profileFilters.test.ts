import { describe, it, expect } from 'vitest';
import { filtersFromParams, filtersToParams, emptyFilters } from './facetModel';
import { filtersFromProfile } from './profileFilters';
import { SENIORITY_VALUES } from './generated/contracts';
import type { LocationPreferences, UserProfile } from './types';

// Build a UserProfile with just the fields the seeder reads.
function mkProfile(
  specializations: string[],
  skills: string[],
  location: LocationPreferences | null = null,
  excludedSkills: string[] = [],
  excludedSources: string[] = [],
  excludedCompanies: string[] = [],
  titles: string[] = [],
): UserProfile {
  return {
    specializations,
    skills,
    seniorities: [],
    excluded_skills: excludedSkills,
    excluded_sources: excludedSources,
    excluded_companies: excludedCompanies,
    titles,
    job_languages: [],
    location_preferences: location,
    derived_location: null,
    cv: null,
    created_at: null,
    updated_at: null,
  };
}

// filtersFromProfile is the pure reset-and-seed used by "Apply my profile": from a
// clean slate it stages the user's profile specializations as `category` values, skills
// as `skills` values, and (when present) the location block as the location facets.
// Seniority preferences include the selected levels and, through the modifier, the
// postings with no classified level.
// StagedFilters.applyProfile is a thin wrapper over it.
describe('filtersFromProfile', () => {
  // Included, not "everything else excluded": the filter UI then shows the levels the
  // user picked (freehire#3397). The unlabelled postings stay in through the modifier.
  it('includes the selected seniorities and keeps postings with no level', () => {
    const profile = { ...mkProfile([], []), seniorities: ['middle', 'junior'] };
    const p = filtersToParams(filtersFromProfile(profile));

    expect(p.get('seniority')).toBe('junior,middle');
    expect(p.get('seniority_include_unspecified')).toBe('true');
    expect(p.has('seniority_exclude')).toBe(false);
  });

  // A level include cannot judge a posting with no level, and for an intern that is
  // nearly everything they are sent (freehire#3397: 19 of 19 alerts unlabelled, ten
  // of them asking for 2-5 years). The experience bound is the backstop for those
  // postings ONLY: a labelled internship passes whatever years it states, and an
  // unlabelled posting must state a bound within the cap (freehire#3655).
  it('bounds experience for an entry-level-only profile on the unlabelled postings only', () => {
    const intern = filtersToParams(filtersFromProfile({ ...mkProfile([], []), seniorities: ['intern'] }));
    expect(intern.get('experience_years_max')).toBe('1');
    expect(intern.get('experience_only_seniority_unspecified')).toBe('true');
    expect(intern.has('experience_include_unspecified')).toBe(false);

    const junior = filtersToParams(filtersFromProfile({ ...mkProfile([], []), seniorities: ['intern', 'junior'] }));
    expect(junior.get('experience_years_max')).toBe('2');
    expect(junior.get('experience_only_seniority_unspecified')).toBe('true');
    expect(junior.has('experience_include_unspecified')).toBe(false);
  });

  // The alert is stored as a query string and read back into the filter UI, so the
  // modifier must survive the round trip or opening the alert would widen it.
  it('keeps the entry-level rule through the saved-search URL round trip', () => {
    const query = filtersToParams(filtersFromProfile({ ...mkProfile([], []), seniorities: ['intern'] })).toString();
    const restored = filtersToParams(filtersFromParams(new URLSearchParams(query)));

    expect(restored.get('experience_years_max')).toBe('1');
    expect(restored.get('experience_only_seniority_unspecified')).toBe('true');
  });

  it('does not bound experience once a level past junior is selected', () => {
    for (const seniorities of [['junior', 'middle'], ['senior'], []]) {
      const p = filtersToParams(filtersFromProfile({ ...mkProfile([], []), seniorities }));
      expect(p.has('experience_years_max')).toBe(false);
      expect(p.has('experience_include_unspecified')).toBe(false);
      expect(p.has('experience_only_seniority_unspecified')).toBe(false);
    }
  });

  it('does not filter seniority when no preference is selected', () => {
    const p = filtersToParams(filtersFromProfile(mkProfile([], [])));

    expect(p.has('seniority')).toBe(false);
    expect(p.has('seniority_exclude')).toBe(false);
  });

  it('does not filter seniority when every level is selected', () => {
    const profile = { ...mkProfile([], []), seniorities: [...SENIORITY_VALUES] };
    const p = filtersToParams(filtersFromProfile(profile));

    expect(p.has('seniority')).toBe(false);
    expect(p.has('seniority_exclude')).toBe(false);
  });

  it('preserves the seniority selection through the saved-search URL round trip', () => {
    const profile = { ...mkProfile(['backend'], ['go']), seniorities: ['junior', 'middle'] };
    const query = filtersToParams(filtersFromProfile(profile)).toString();
    const restored = filtersFromParams(new URLSearchParams(query));
    const p = filtersToParams(restored);

    expect(p.get('seniority')).toBe('junior,middle');
    expect(p.get('seniority_include_unspecified')).toBe('true');
    expect(p.toString()).toBe(query);
  });

  it('seeds category from specializations and skills from skills, and nothing else', () => {
    const f = filtersFromProfile(mkProfile(['backend', 'devops'], ['go', 'kubernetes']));
    const p = filtersToParams(f);
    expect(p.getAll('category')).toEqual(['backend,devops']);
    expect(p.getAll('skills')).toEqual(['go,kubernetes']);
    // No other facet or field leaks in.
    expect([...p.keys()].sort()).toEqual(['category', 'skills']);
  });

  it('starts from a clean slate (independent of any prior state)', () => {
    const f = filtersFromProfile(mkProfile(['frontend'], ['react']));
    // Everything outside the two seeded facets matches an empty filter set.
    const empty = emptyFilters();
    expect(f.q).toEqual(empty.q);
    expect(f.visa).toEqual(empty.visa);
    expect(f.salaryMin).toEqual(empty.salaryMin);
    expect(f.postedWithinDays).toEqual(empty.postedWithinDays);
  });

  it('trims and dedupes seeded values, and drops empties', () => {
    const f = filtersFromProfile(mkProfile([' backend ', 'backend', ''], ['go', 'go', '  ']));
    const p = filtersToParams(f);
    expect(p.getAll('category')).toEqual(['backend']);
    expect(p.getAll('skills')).toEqual(['go']);
  });

  it('empty inputs yield an empty filter set', () => {
    const p = filtersToParams(filtersFromProfile(mkProfile([], [])));
    expect([...p.keys()]).toEqual([]);
  });

  it('flattens the location block: the Florianópolis case', () => {
    const location: LocationPreferences = {
      work_modes: ['remote', 'onsite'],
      remote: { regions: ['latam'], countries: ['br'] },
      base: { country: 'br', city: 'Florianópolis' },
      relocation: { open: true, regions: ['eu'], cities: ['Berlin'] },
    };
    const p = filtersToParams(filtersFromProfile(mkProfile(['backend'], ['go'], location)));
    expect(p.getAll('work_mode')).toEqual(['remote,onsite']);
    // Remote and on-site with a home stated: the remote-anywhere modifier, with the
    // remote reach on the remote arm…
    expect(p.get('work_mode_remote_anywhere')).toBe('true');
    expect(p.get('work_mode_remote_regions')).toBe('latam');
    expect(p.get('work_mode_remote_countries')).toBe('br');
    // …and the physical arm bounded by home ∪ relocation targets.
    expect(p.getAll('regions')).toEqual(['eu']);
    expect(p.getAll('countries')).toEqual(['br']);
    expect(p.getAll('cities')).toEqual(['Florianópolis,Berlin']);
    // The relocation facet would AND over the remote arm too; the targets bound the
    // physical arm instead.
    expect(p.getAll('relocation')).toEqual([]);
  });

  it('seeds no relocation facet when the user is not open to relocating', () => {
    const location: LocationPreferences = {
      remote: { regions: ['latam'] },
      base: {},
      relocation: { open: false, cities: ['Berlin'] },
    };
    const p = filtersToParams(filtersFromProfile(mkProfile(['backend'], ['go'], location)));
    expect(p.getAll('relocation')).toEqual([]);
    // Relocation targets are ignored when not open (open is the gate for the whole block).
    expect(p.getAll('regions')).toEqual(['latam']);
    expect(p.getAll('cities')).toEqual([]);
  });

  it('seeds the skills exclude set from excluded_skills', () => {
    const f = filtersFromProfile(mkProfile(['backend'], ['go'], null, ['php', 'wordpress']));
    const p = filtersToParams(f);
    expect(p.getAll('skills')).toEqual(['go']);
    expect(p.getAll('skills_exclude')).toEqual(['php,wordpress']);
  });

  it('keeps a skill wanted when it also appears in excluded_skills (include wins)', () => {
    // The backend already drops the overlap, but the seeder must not self-cancel either.
    const f = filtersFromProfile(mkProfile(['backend'], ['go'], null, ['go', 'php']));
    const p = filtersToParams(f);
    expect(p.getAll('skills')).toEqual(['go']);
    expect(p.getAll('skills_exclude')).toEqual(['php']);
  });

  // `base` is where the user LIVES, not where they want the work. For someone who
  // accepts only remote work those are different places, and seeding their home country
  // as a job-country filter would narrow their search to the one country they least need
  // the job to be in. The gate used to be implicit — the profile form only ever collected
  // `base` from on-site/hybrid users — so un-gating that form makes it load-bearing here.
  it('does not seed countries or cities from base for a remote-only user', () => {
    const location: LocationPreferences = {
      work_modes: ['remote'],
      remote: { regions: ['latam'] },
      base: { country: 'co', city: 'Manizales' },
      relocation: { open: false },
    };
    const p = filtersToParams(filtersFromProfile(mkProfile(['backend'], ['go'], location)));
    expect(p.getAll('work_mode')).toEqual(['remote']);
    expect(p.getAll('regions')).toEqual(['latam']);
    expect(p.getAll('countries')).toEqual([]);
    expect(p.getAll('cities')).toEqual([]);
  });

  // Someone who accepts physical work does need the job near where they are, so for them
  // the two coincide and the contribution is kept.
  it('still seeds countries and cities from base for a hybrid user', () => {
    const location: LocationPreferences = {
      work_modes: ['hybrid'],
      remote: { regions: [] },
      base: { country: 'co', city: 'Manizales' },
      relocation: { open: false },
    };
    const p = filtersToParams(filtersFromProfile(mkProfile(['backend'], ['go'], location)));
    expect(p.getAll('countries')).toEqual(['co']);
    expect(p.getAll('cities')).toEqual(['Manizales']);
  });

  it('a profile with no location block seeds only category and skills', () => {
    const p = filtersToParams(filtersFromProfile(mkProfile(['backend'], ['go'], null)));
    expect(p.getAll('category')).toEqual(['backend']);
    expect(p.getAll('skills')).toEqual(['go']);
    for (const param of ['work_mode', 'regions', 'countries', 'cities', 'relocation']) {
      expect(p.getAll(param)).toEqual([]);
    }
  });

  // A profile may hold up to 200 skills and, independently, up to 200 excluded skills,
  // each up to 64 characters (userprofile.go's own caps — free text, no dictionary
  // check), which would blow well past the saved-search query length limit long before
  // the rest of the filter got a chance to matter (freehire "query is too long" bug: a
  // rich profile's own "notify me about jobs matching my profile" toggle failing against
  // its own server-side query bound). filtersFromProfile must cap what it feeds into the
  // query regardless of how many or how long the stored values are.
  describe('excluded sources', () => {
    it('stages an avoided source as an EXCLUDED source facet value', () => {
      // The profile has held excluded_sources since migration 0167, and until now nothing
      // read them: the list was editable in the profile and changed no result anywhere.
      // Seeding here is what makes both that card and the job page's Avoid button true,
      // and it reaches the saved-search alert too, since profileAlertSync builds from the
      // same function.
      const f = filtersFromProfile(mkProfile([], [], null, [], ['smartrecruiters', 'adzuna']));
      const p = filtersToParams(f);

      expect(p.getAll('source_exclude')).toEqual(['smartrecruiters,adzuna']);
      expect(p.getAll('source')).toEqual([]);
    });

    it('seeds nothing when the profile avoids no source', () => {
      const p = filtersToParams(filtersFromProfile(mkProfile(['backend'], [])));

      expect([...p.keys()]).not.toContain('source_exclude');
    });

    it('bounds the contribution so a maxed-out list cannot break the alert query', () => {
      // Same hazard charBudget exists for, and the same cap behind it: a profile may
      // hold up to 200 excluded sources (maxExcludedCount == maxSkills). Fed through whole
      // they would push the profile-derived query past savedsearch's maxQueryLen and the
      // alert toggle would fail with a raw "query is too long".
      const many = Array.from({ length: 200 }, (_, i) => `source-number-${i}`);

      const p = filtersToParams(filtersFromProfile(mkProfile([], [], null, [], many)));
      const kept = p.getAll('source_exclude')[0]?.split(',') ?? [];

      expect(kept.length).toBeGreaterThan(0);
      expect(kept.length).toBeLessThan(many.length);
      // Whole values only — a truncated source key would filter on a source that does not exist.
      expect(kept.every((v) => many.includes(v))).toBe(true);
    });
  });

  describe('excluded companies', () => {
    it('stages an avoided company as an EXCLUDED company_slug facet value', () => {
      // `company_slug_exclude` is the param the search backend reads (a StringFacet's
      // `_exclude` modifier) and the one the MCP search already sends for
      // exclude_company_slugs. It reaches the saved-search alert too, since
      // profileAlertSync builds from the same function.
      const f = filtersFromProfile(mkProfile([], [], null, [], [], ['acme', 'globex']));
      const p = filtersToParams(f);

      expect(p.getAll('company_slug_exclude')).toEqual(['acme,globex']);
      expect(p.getAll('company_slug')).toEqual([]);
    });

    it('seeds nothing when the profile avoids no company', () => {
      const p = filtersToParams(filtersFromProfile(mkProfile(['backend'], [])));

      expect([...p.keys()]).not.toContain('company_slug_exclude');
    });

    it('keeps avoided companies and avoided sources independent', () => {
      const p = filtersToParams(filtersFromProfile(mkProfile([], [], null, [], ['smartrecruiters'], ['acme'])));

      expect(p.getAll('source_exclude')).toEqual(['smartrecruiters']);
      expect(p.getAll('company_slug_exclude')).toEqual(['acme']);
    });

    it('bounds the contribution so a maxed-out list cannot break the alert query', () => {
      // A profile may hold up to 200 excluded companies (maxExcludedCount), each up to 100
      // characters (maxExcludedLen).
      const many = Array.from({ length: 200 }, (_, i) => `company-number-${i}`);

      const p = filtersToParams(filtersFromProfile(mkProfile([], [], null, [], [], many)));
      const kept = p.getAll('company_slug_exclude')[0]?.split(',') ?? [];

      expect(kept.length).toBeGreaterThan(0);
      expect(kept.length).toBeLessThan(many.length);
      // A prefix of the profile's own order, whole values only — half a slug excludes an
      // employer that does not exist and lets the real one through.
      expect(many.slice(0, kept.length)).toEqual(kept);
    });
  });

  describe('bounding the skills contribution', () => {
    // Longer than any real dictionary skill name, to model the free-text worst case
    // rather than the ~8-character average a real pick from the skill picker produces.
    const longSkills = (prefix: string, count: number) =>
      Array.from({ length: count }, (_, i) => `${prefix}-${String(i).padStart(50, '0')}`);

    it('keeps the query well under the server-side length limit for a maximally sized profile', () => {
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
      // Every list the seeder reads at its stored cap, so a budget added for one more list
      // is measured against the others rather than alone.
      const profile = mkProfile(
        ['backend', 'devops'],
        longSkills('skill', 200),
        location,
        longSkills('avoid', 200),
        longSkills('source', 200),
        longSkills('company', 200),
        // Cyrillic titles up to the store's bound on their encoded length: a percent escape
        // makes each letter six characters long.
        Array.from({ length: 3 }, (_, i) => `${i} ${'я'.repeat(40)}`),
      );
      const query = filtersToParams(filtersFromProfile(profile)).toString();
      // The saved-search service's own bound (internal/search/savedsearch/savedsearch.go);
      // duplicated as a literal because this module stays free of any Go/API import.
      expect(query.length).toBeLessThan(4000);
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

// The profile's most common shape — remote anywhere, hybrid/on-site at home — must
// survive the flatten: the plain AND of work_mode with the location facets narrows
// remote work to the home country, exactly the complaint that motivated the
// work_mode_remote_anywhere modifier.
describe('filtersFromProfile remote-anywhere flattening', () => {
  const loc = (workModes: string[], extra: Partial<LocationPreferences> = {}): LocationPreferences => ({
    work_modes: workModes,
    remote: {},
    base: { country: 'de', city: 'Berlin' },
    relocation: { open: false },
    ...extra,
  });

  it('stages the modifier for remote plus physical with a base geography', () => {
    const p = filtersToParams(filtersFromProfile(mkProfile([], [], loc(['remote', 'hybrid']))));
    expect(p.get('work_mode')).toBe('remote,hybrid');
    expect(p.getAll('countries')).toContain('de');
    expect(p.get('work_mode_remote_anywhere')).toBe('true');
  });

  it('stages the modifier when the geography comes from relocation instead', () => {
    const p = filtersToParams(
      filtersFromProfile(
        mkProfile([], [], loc(['remote', 'onsite'], { relocation: { open: true, countries: ['pl'] } })),
      ),
    );
    expect(p.get('work_mode_remote_anywhere')).toBe('true');
    expect(p.get('countries')?.split(',')).toContain('pl');
    // ANDed around the whole disjunction, the relocation facet would demand that
    // remote postings offer relocation too.
    expect(p.has('relocation')).toBe(false);
  });

  // The reach bounds the remote arm only; the location facets carry just the home
  // geography, so hybrid work is not widened to the whole reach.
  it('stages the remote reach on the remote arm, not on the location facets', () => {
    const p = filtersToParams(
      filtersFromProfile(
        mkProfile([], [], loc(['remote', 'hybrid'], { remote: { regions: ['eu'], countries: ['us'] } })),
      ),
    );
    expect(p.get('work_mode_remote_anywhere')).toBe('true');
    expect(p.get('work_mode_remote_regions')).toBe('eu');
    // Home stays reachable: a remote job restricted to Germany is one this user can take.
    expect(p.get('work_mode_remote_countries')).toBe('us,de');
    expect(p.get('countries')).toBe('de');
    expect(p.has('regions')).toBe(false);
  });

  // `regions=global` matches only postings labelled worldwide, so it does not cover home.
  it('keeps home on the remote arm when the reach is worldwide', () => {
    const p = filtersToParams(
      filtersFromProfile(mkProfile([], [], loc(['remote', 'hybrid'], { remote: { regions: ['global'] } }))),
    );
    expect(p.get('work_mode_remote_regions')).toBe('global');
    expect(p.get('work_mode_remote_countries')).toBe('de');
  });

  // No reach is unbounded: home needs no entry, and adding one would bound the arm to it.
  it('leaves the remote arm unbounded when no reach is stated', () => {
    const p = filtersToParams(filtersFromProfile(mkProfile([], [], loc(['remote', 'hybrid']))));
    expect(p.has('work_mode_remote_regions')).toBe(false);
    expect(p.has('work_mode_remote_countries')).toBe(false);
  });

  // Remote only: no physical arm, so the reach stays an ordinary location filter.
  it('keeps the plain flatten for a remote-only profile with a reach', () => {
    const p = filtersToParams(filtersFromProfile(mkProfile([], [], loc(['remote'], { remote: { regions: ['eu'] } }))));
    expect(p.get('regions')).toBe('eu');
    expect(p.has('work_mode_remote_anywhere')).toBe(false);
  });

  it('leaves a remote-only profile global — no base-country narrowing, no modifier', () => {
    const p = filtersToParams(filtersFromProfile(mkProfile([], [], loc(['remote']))));
    expect(p.get('work_mode')).toBe('remote');
    expect(p.has('countries')).toBe(false);
    expect(p.has('work_mode_remote_anywhere')).toBe(false);
  });

  it('leaves a physical-only profile unchanged', () => {
    const p = filtersToParams(filtersFromProfile(mkProfile([], [], loc(['hybrid', 'onsite']))));
    expect(p.get('work_mode')).toBe('hybrid,onsite');
    expect(p.getAll('countries')).toContain('de');
    expect(p.has('work_mode_remote_anywhere')).toBe(false);
  });

  it('leaves remote plus physical without any stated geography unchanged', () => {
    const p = filtersToParams(filtersFromProfile(mkProfile([], [], loc(['remote', 'hybrid'], { base: {} }))));
    expect(p.has('work_mode_remote_anywhere')).toBe(false);
  });
});

describe('profile job languages', () => {
  it('includes either chosen language in the shared feed and alert query', () => {
    const p = filtersToParams(filtersFromProfile({ ...mkProfile([], []), job_languages: ['en', 'ru'] }));
    expect(p.get('posting_language')).toBe('en,ru');
  });

  it('keeps every language when no preference is set or the choice is cleared', () => {
    const p = filtersToParams(filtersFromProfile({ ...mkProfile([], []), job_languages: [] }));
    expect(p.has('posting_language')).toBe(false);
  });
});
