import { describe, expect, it } from 'vitest';

import { filtersToParams } from './facetModel';

import { filtersFromProfile } from './profileFilters';
import {
  asProfile,
  classifyInput,
  levelChoices,
  matchQuery,
  nextPhase,
  notApplied,
  panelFromInterpretation,
  panelFromParse,
  panelSummary,
  profileFromPanel,
  roleChoices,
  roleFacetQuery,
  skillFit,
  whereChoices,
  widenedWindow,
  type Panel,
} from './onboardingFlow';
import type { Interpretation, OnboardingParse } from './types';

function parse(over: Partial<OnboardingParse> = {}): OnboardingParse {
  return {
    structured_available: true,
    first_name: 'Ana',
    headline: 'Backend engineer',
    country: 'br',
    total_years: 9,
    companies: ['Nubank', 'Stone'],
    skills: ['go', 'kubernetes', 'postgresql'],
    categories: ['backend', 'devops'],
    seniority: 'senior',
    report: {
      overall: 70,
      potential: 90,
      categories: [],
      strong_keywords: [],
      recommended_keywords: [],
      reviewed: false,
    },
    ...over,
  };
}

function interpretation(over: Partial<Interpretation> = {}): Interpretation {
  return {
    summary: '',
    facets: {},
    exclude: {},
    query: '',
    unresolved: [],
    empty: false,
    ...over,
  };
}

const panel = (over: Partial<Panel> = {}): Panel => ({ ...panelFromParse(parse()), ...over });
const ids = (choices: { id: string }[]) => choices.map((c) => c.id);

describe('classifyInput', () => {
  it('tells a phrase from a pasted CV by its length and lines', () => {
    expect(classifyInput('  ')).toBe('empty');
    expect(classifyInput('senior Go, remote EU, 120k+')).toBe('phrase');
    expect(classifyInput('x'.repeat(300))).toBe('cv');
    expect(classifyInput('Ana Lima\nBackend engineer\nNubank 2019–2024\nGo, Kubernetes')).toBe('cv');
  });

  it('recognises a LinkedIn link, which cannot be read', () => {
    expect(classifyInput('https://www.linkedin.com/in/ana-lima/')).toBe('linkedin');
    expect(classifyInput('linkedin.com/in/ana')).toBe('linkedin');
    // A CV that merely mentions its LinkedIn is still a CV.
    expect(classifyInput(`Ana Lima linkedin.com/in/ana ${'x'.repeat(300)}`)).toBe('cv');
  });
});

describe('nextPhase', () => {
  it('walks the flow from the start to results and into the account', () => {
    expect(nextPhase('drop', 'read')).toBe('reading');
    expect(nextPhase('reading', 'ready')).toBe('results');
    expect(nextPhase('results', 'carry')).toBe('carrying');
  });

  it('returns to the start when a read fails, and reads again from results', () => {
    expect(nextPhase('reading', 'failed')).toBe('drop');
    expect(nextPhase('results', 'read')).toBe('reading');
  });

  it('starts over from anywhere and ignores an event the phase does not take', () => {
    for (const p of ['reading', 'results', 'carrying'] as const) expect(nextPhase(p, 'restart')).toBe('drop');
    expect(nextPhase('drop', 'ready')).toBe('drop');
    expect(nextPhase('carrying', 'read')).toBe('carrying');
  });
});

describe('panelFromParse', () => {
  it('fills the panel from the CV, with no place or pay preference', () => {
    expect(panelFromParse(parse())).toEqual({
      role: 'backend',
      level: 'senior',
      skills: ['go', 'kubernetes', 'postgresql'],
      where: 'any',
      country: 'br',
      region: '',
      salaryMin: null,
      currency: 'USD',
    });
  });

  it('says no preference where the CV said nothing, and caps the skills at fifty', () => {
    const many = Array.from({ length: 60 }, (_, i) => `s${i}`);
    const p = panelFromParse(parse({ categories: [], seniority: undefined, skills: many }));
    expect(p.role).toBe('any');
    expect(p.level).toBe('any');
    expect(p.skills).toHaveLength(50);
  });
});

describe('panelFromInterpretation', () => {
  it('fills the panel from a phrase: role, level, skills, remote reach and pay', () => {
    const p = panelFromInterpretation(
      interpretation({
        facets: {
          category: ['backend'],
          seniority: ['senior'],
          skills: ['go'],
          work_mode: ['remote'],
          countries: ['de'],
          salary_currency: ['EUR'],
        },
        salary_min: 120000,
      }),
    );
    expect(p).toEqual({
      role: 'backend',
      level: 'senior',
      skills: ['go'],
      where: 'remote',
      country: 'de',
      region: '',
      salaryMin: 120000,
      currency: 'EUR',
    });
  });

  it('reads "remote in EU" as remote work within that region', () => {
    const p = panelFromInterpretation(interpretation({ facets: { work_mode: ['remote'], regions: ['eu'] } }));
    expect(p).toMatchObject({ where: 'remote', country: '', region: 'eu' });
    expect(whereChoices(p.country, p.region)[0]?.label).toMatch(/^Remote \(.+\)$/);
    expect(profileFromPanel(p).location?.remote).toEqual({ regions: ['global', 'eu'] });
    expect(new URLSearchParams(matchQuery(p, 7)).get('regions')).toBe('global,eu');
  });

  it('reads a place without remote as that country, and the rest as no preference', () => {
    const p = panelFromInterpretation(interpretation({ facets: { countries: ['de'] } }));
    expect(p).toMatchObject({ role: 'any', level: 'any', skills: [], where: 'country', country: 'de' });
    expect(p.salaryMin).toBeNull();
  });
});

describe('notApplied', () => {
  it('names what a phrase asked for that the panel cannot hold', () => {
    const r = interpretation({
      facets: { work_mode: ['remote'], regions: ['eu', 'latam'], category: ['backend', 'devops'] },
      visa_sponsorship: true,
      unresolved: ['fintech vibes'],
    });
    const got = notApplied(r);
    expect(got[0]).toBe('fintech vibes');
    expect(got).toContain('visa sponsorship');
    expect(got.some((v) => /devops/i.test(v))).toBe(true);
    expect(got.some((v) => /latam|latin/i.test(v))).toBe(true);
    expect(got.some((v) => /backend/i.test(v))).toBe(false);
  });

  it('keeps a monthly pay out of the yearly minimum, and says so', () => {
    const r = interpretation({ facets: { salary_period: ['month'] }, salary_min: 5000 });
    expect(panelFromInterpretation(r).salaryMin).toBeNull();
    expect(notApplied(r)).toEqual(['pay from 5,000 per month']);
  });

  it('is empty when the panel holds the whole phrase', () => {
    const r = interpretation({ facets: { category: ['backend'], skills: ['go'], work_mode: ['remote'] } });
    expect(notApplied(r)).toEqual([]);
  });
});

describe('whereChoices', () => {
  it('offers the country when one is known', () => {
    expect(ids(whereChoices('br'))).toEqual(['remote', 'country', 'anywhere', 'any']);
    expect(whereChoices('br')[1]?.label).toBe('Brazil');
  });

  it('offers remote, anywhere and no preference without one', () => {
    expect(ids(whereChoices(''))).toEqual(['remote', 'anywhere', 'any']);
  });
});

describe('roleChoices', () => {
  it("offers the picked role and the source's own, plus no preference", () => {
    expect(ids(roleChoices('backend', ['backend', 'devops']))).toEqual(['backend', 'devops', 'any']);
    expect(roleChoices('backend', ['backend'])[0]?.label).toBe('Backend');
  });

  it('fills up with what the catalogue holds for the skills, largest first', () => {
    const choices = roleChoices('backend', ['backend', 'devops'], { devops: 0, sre: 50, data_engineering: 90 });
    expect(ids(choices)).toEqual(['backend', 'data_engineering', 'sre', 'any']);
    expect(choices[1]?.count).toBe(90);
  });

  it('keeps the picked role even when the catalogue holds none for it', () => {
    expect(ids(roleChoices('backend', [], {}))).toEqual(['backend', 'any']);
    expect(ids(roleChoices('any', [], {}))).toEqual(['any']);
  });
});

describe('levelChoices', () => {
  it('offers the usual levels and any, with an unusual pick among them', () => {
    expect(ids(levelChoices('senior'))).toEqual(['junior', 'middle', 'senior', 'lead', 'staff', 'any']);
    expect(ids(levelChoices('principal'))).toContain('principal');
  });
});

describe('roleFacetQuery', () => {
  it('counts by the skills under the where answer, with no role, level or window', () => {
    const q = roleFacetQuery(panel({ where: 'remote' }));
    expect(q.get('skills')?.split(',')).toEqual(parse().skills);
    expect(q.get('work_mode')).toBe('remote');
    expect(q.get('regions')).toBe('global,latam');
    expect(q.get('countries')).toBe('br');
    expect(q.has('category')).toBe(false);
    expect(q.has('seniority')).toBe(false);
    expect(q.has('posted_within_days')).toBe(false);
  });
});

describe('profileFromPanel', () => {
  it('takes the role, the level and the skills', () => {
    const p = profileFromPanel(panel({ role: 'devops' }));
    expect(p.specializations).toEqual(['devops']);
    expect(p.seniorities).toEqual(['senior']);
    expect(p.skills).toEqual(['go', 'kubernetes', 'postgresql']);
  });

  it('keeps no role and no level under no preference', () => {
    const p = profileFromPanel(panel({ role: 'any', level: 'any' }));
    expect(p.specializations).toEqual([]);
    expect(p.seniorities).toEqual([]);
  });

  // "Remote" means remote work this candidate can take from where they are: open
  // worldwide, open to their region, or open to their country.
  it('bounds remote by the country and its region', () => {
    expect(profileFromPanel(panel({ where: 'remote' })).location).toEqual({
      work_modes: ['remote'],
      remote: { regions: ['global', 'latam'], countries: ['br'] },
      base: { country: 'br' },
      relocation: { open: false },
    });
  });

  it('keeps remote unbounded without a country', () => {
    expect(profileFromPanel(panel({ where: 'remote', country: '' })).location).toEqual({
      work_modes: ['remote'],
      remote: {},
      base: {},
      relocation: { open: false },
    });
  });

  it('keeps where the candidate lives under anywhere, without narrowing the search', () => {
    const p = panel({ where: 'anywhere' });
    expect(profileFromPanel(p).location).toEqual({ remote: {}, base: { country: 'br' }, relocation: { open: false } });
    const q = new URLSearchParams(matchQuery(p, 7));
    expect(q.has('countries')).toBe(false);
    expect(q.has('regions')).toBe(false);
  });

  it('saves no location for no preference, nor for anywhere without a country', () => {
    expect(profileFromPanel(panel({ where: 'any' })).location).toBeNull();
    expect(profileFromPanel(panel({ where: 'anywhere', country: '' })).location).toBeNull();
  });
});

// The saved profile's alert has to find what the flow found: the flow's query is the
// profile's own filters (minus skills, which rank instead of filter) plus what a profile
// does not hold.
describe('matchQuery', () => {
  it('carries the panel as a search filter, with the window', () => {
    const q = new URLSearchParams(matchQuery(panel({ where: 'country' }), 7));
    expect(q.get('countries')).toBe('br');
    expect(q.get('category')).toBe('backend');
    expect(q.get('seniority')).toBe('senior');
    expect(q.get('posted_within_days')).toBe('7');
    expect(q.has('skills')).toBe(false);
    expect(q.has('salary_min')).toBe(false);
  });

  it('reproduces the saved profile’s location, role and level filters', () => {
    for (const where of ['remote', 'country', 'anywhere', 'any'] as const) {
      const p = panel({ where });
      const q = new URLSearchParams(matchQuery(p, 7));
      const fromProfile = filtersToParams(filtersFromProfile(asProfile(profileFromPanel(p))));
      fromProfile.delete('skills');
      for (const [key, value] of fromProfile) expect(q.get(key), key).toBe(value);
    }
  });

  it('adds the minimum pay in its currency', () => {
    const q = new URLSearchParams(matchQuery(panel({ salaryMin: 120000, currency: 'EUR' }), 7));
    expect(q.get('salary_min')).toBe('120000');
    expect(q.get('salary_currency')).toBe('EUR');
  });

  it('adds nothing for no preference', () => {
    const q = new URLSearchParams(matchQuery(panel({ role: 'any', level: 'any', where: 'any' }), 30));
    expect([...q.keys()]).toEqual(['posted_within_days']);
  });
});

describe('panelSummary', () => {
  it('puts the panel on one line', () => {
    expect(panelSummary(panel({ where: 'remote', salaryMin: 120000 }))).toBe(
      'Senior · Backend · go, kubernetes +1 · Remote · 120,000+ USD',
    );
    expect(panelSummary(panel({ role: 'any', level: 'any', skills: [], where: 'any' }))).toBe('');
  });
});

describe('skillFit', () => {
  it('splits the job’s skills into the ones held and the ones missing, ignoring case', () => {
    expect(skillFit(['Go', 'kafka', 'kubernetes'], ['go', 'kubernetes'])).toEqual({
      matched: ['Go', 'kubernetes'],
      missing: ['kafka'],
    });
    expect(skillFit(undefined, ['go'])).toEqual({ matched: [], missing: [] });
  });
});

describe('widenedWindow', () => {
  it('widens an empty week to thirty days, once', () => {
    expect(widenedWindow(7, 0)).toBe(30);
    expect(widenedWindow(7, 3)).toBeNull();
    expect(widenedWindow(30, 0)).toBeNull();
  });
});
