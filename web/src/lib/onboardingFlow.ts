// The onboarding flow's rules, kept out of the page so they can be read and tested on
// their own: what the one input field was given, which phase follows which, the panel of
// what was understood (role, level, skills, where, minimum pay) and how it becomes a search
// and a profile.
//
// THE INVARIANT: the profile saved at sign-up narrows the way the visitor's search did,
// as far as a profile can. So the search is not built from its own mapping table — it is
// the profile's own filters (`filtersFromProfile`, the same function the profile alert and
// "Apply my profile" use), minus skills, which rank the results instead of filtering them,
// plus what a profile does not hold: the time window and the minimum pay. The alert
// therefore matches the profile (role, level, place, skills), not those.

import { filtersToParams } from './facetModel';
import { filtersFromProfile } from './profileFilters';
import { countryLabel, dynamicLabel, FACETS } from './facets';
import { salaryLabel } from './filterControls';
import { categoryLabel, REGION_LABELS, SENIORITY_LABELS, titleCase } from './labels';
import { regionFromCountry, WORLDWIDE_REGION } from './geoScope';
import type { Interpretation, LocationPreferences, OnboardingDictionaryParse, UserProfile } from './types';

// ---- the one input field ----

/** What the start screen's field holds: nothing yet, a LinkedIn profile link (which we
 *  cannot read — the visitor is asked for the PDF export), a pasted CV, or a short phrase
 *  describing the search. */
export type InputKind = 'empty' | 'linkedin' | 'cv' | 'phrase';

/** Text at least this long, or on this many lines, is a CV rather than a search phrase. */
const CV_MIN_CHARS = 300;
const CV_MIN_LINES = 4;
const LINKEDIN_LINK = /^(https?:\/\/)?([\w-]+\.)?linkedin\.com\/\S*$/i;

export function classifyInput(text: string): InputKind {
  const t = text.trim();
  if (!t) return 'empty';
  if (LINKEDIN_LINK.test(t)) return 'linkedin';
  const lines = t.split('\n').filter((l) => l.trim()).length;
  return t.length >= CV_MIN_CHARS || lines >= CV_MIN_LINES ? 'cv' : 'phrase';
}

// ---- phases ----

export type Phase = 'drop' | 'reading' | 'results' | 'carrying';
export type FlowEvent = 'read' | 'ready' | 'failed' | 'carry' | 'restart';

const TRANSITIONS: Partial<Record<Phase, Partial<Record<FlowEvent, Phase>>>> = {
  drop: { read: 'reading' },
  reading: { ready: 'results', failed: 'drop' },
  results: { read: 'reading', carry: 'carrying' },
};

/** The phase after `event`. Starting over is allowed from anywhere; an event a phase does
 *  not take leaves it where it is. */
export function nextPhase(phase: Phase, event: FlowEvent): Phase {
  if (event === 'restart') return 'drop';
  return TRANSITIONS[phase]?.[event] ?? phase;
}

// ---- the panel ----

export type WhereId = 'remote' | 'country' | 'anywhere' | 'any';

/** What we understood, every field editable. `any` = no preference. */
export interface Panel {
  /** A category code, or `any`. */
  role: string;
  /** A seniority code, or `any`. */
  level: string;
  /** Canonical skill tags; they rank the results. */
  skills: string[];
  where: WhereId;
  /** The country `country` and the remote reach refer to (lowercase ISO); '' for none. */
  country: string;
  /** A region the remote reach names when no country does ("remote in EU"); '' for none. */
  region: string;
  /** The lowest stated pay a job may have; null for any. A minimum keeps only the jobs
   *  that state their pay, in this currency (the search's `salary_min`). */
  salaryMin: number | null;
  currency: string;
}

const DEFAULT_CURRENCY = 'USD';
/** The match search's cap on skills; the panel holds no more. */
export const MAX_MATCH_SKILLS = 50;

/** The panel as a CV fills it: its first role, its level and skills, its country to offer.
 *  The dictionary half of a read fills all but the country, which only the full read has;
 *  the search is the same either way, since a CV's where answer starts as no preference. */
export function panelFromParse(parse: OnboardingDictionaryParse & { country?: string }): Panel {
  return {
    role: parse.categories[0] ?? 'any',
    level: parse.seniority ?? 'any',
    skills: parse.skills.slice(0, MAX_MATCH_SKILLS),
    where: 'any',
    country: parse.country ?? '',
    region: '',
    salaryMin: null,
    currency: DEFAULT_CURRENCY,
  };
}

/** The panel's minimum pay is yearly: a phrase's pay per month or hour is not applied. */
function yearly(r: Interpretation): boolean {
  const period = r.facets?.salary_period?.[0];
  return !period || period === 'year';
}

function phraseWhere(remote: boolean, country: string): WhereId {
  if (remote) return 'remote';
  return country ? 'country' : 'any';
}

/** The panel as a search phrase fills it ("senior Go, remote EU, 120k+"). What the panel
 *  has no field for is left out: the panel is the search. */
export function panelFromInterpretation(r: Interpretation): Panel {
  const f = r.facets ?? {};
  const country = f.countries?.[0] ?? '';
  const remote = (f.work_mode ?? []).includes('remote');
  return {
    role: f.category?.[0] ?? 'any',
    level: f.seniority?.[0] ?? 'any',
    skills: (f.skills ?? []).slice(0, MAX_MATCH_SKILLS),
    where: phraseWhere(remote, country),
    country,
    region: (f.regions ?? []).find((code) => code !== WORLDWIDE_REGION) ?? '',
    salaryMin: yearly(r) ? (r.salary_min ?? null) : null,
    currency: f.salary_currency?.[0] ?? DEFAULT_CURRENCY,
  };
}

/** The facets the panel holds, in part or whole; the rest of a phrase is not applied. */
const PANEL_FACETS = new Set([
  'category',
  'seniority',
  'skills',
  'work_mode',
  'countries',
  'regions',
  'salary_currency',
]);

function facetValueLabel(param: string, value: string): string {
  const def = FACETS.find((d) => d.param === param);
  return def?.options?.find((o) => o.value === value)?.label ?? dynamicLabel(param, value);
}

/** What a phrase asked for that the panel cannot hold, so the visitor is told rather than
 *  shown a search that silently dropped it: what the interpreter could not place, a second
 *  role, level, country or region, the facets the panel has no field for, exclusions and
 *  the other limits. */
export function notApplied(r: Interpretation): string[] {
  const f = r.facets ?? {};
  const panel = panelFromInterpretation(r);
  const out: string[] = [...(r.unresolved ?? [])];
  const extra = (param: string, kept: string) =>
    (f[param] ?? []).filter((v) => v !== kept).forEach((v) => out.push(facetValueLabel(param, v)));
  extra('category', panel.role);
  extra('seniority', panel.level);
  extra('countries', panel.country);
  (f.regions ?? [])
    .filter((v) => v !== panel.region && v !== WORLDWIDE_REGION)
    .forEach((v) => out.push(facetValueLabel('regions', v)));
  (f.work_mode ?? []).filter((v) => v !== 'remote').forEach((v) => out.push(facetValueLabel('work_mode', v)));
  for (const [param, values] of Object.entries(f)) {
    if (PANEL_FACETS.has(param) || param === 'salary_period') continue;
    for (const v of values ?? []) out.push(facetValueLabel(param, v));
  }
  for (const [param, values] of Object.entries(r.exclude ?? {})) {
    for (const v of values ?? []) out.push(`not ${facetValueLabel(param, v)}`);
  }
  if (r.salary_min != null && !yearly(r))
    out.push(`pay from ${r.salary_min.toLocaleString('en')} per ${r.facets?.salary_period?.[0]}`);
  if (r.visa_sponsorship) out.push('visa sponsorship');
  if (r.experience_years_max != null) out.push(`up to ${r.experience_years_max} years' experience`);
  if (r.posted_within_days != null) out.push(`posted in the last ${r.posted_within_days} days`);
  if (r.query) out.push(`“${r.query}”`);
  return out;
}

export interface Choice {
  id: string;
  label: string;
  /** Open jobs behind the choice, when the catalogue was asked. */
  count?: number;
}

const NO_PREFERENCE: Choice = { id: 'any', label: 'No preference' };

function remoteLabel(country: string, region: string): string {
  return !country && region ? `Remote (${REGION_LABELS[region] ?? region})` : 'Remote';
}

/** Remote (within the region, when a phrase named one), the country (only when one is
 *  known), anywhere. */
export function whereChoices(country: string, region = ''): Choice[] {
  return [
    { id: 'remote', label: remoteLabel(country, region) },
    ...(country ? [{ id: 'country', label: countryLabel(country) }] : []),
    { id: 'anywhere', label: 'Anywhere' },
    NO_PREFERENCE,
  ];
}

const MAX_ROLE_CHOICES = 6;

function seniorityLabel(s: string): string {
  return SENIORITY_LABELS[s] ?? titleCase(s);
}

/** The roles to offer: the one picked, the source's own, then — once the catalogue was
 *  asked (`counts`, open jobs per category for the skills, from `roleFacetQuery`) — the
 *  largest other categories for those skills. With counts, a role with no open jobs is
 *  not offered unless it is the one picked. */
export function roleChoices(picked: string, own: string[], counts?: Record<string, number>): Choice[] {
  const count = new Map(Object.entries(counts ?? {}).filter(([, n]) => n > 0));
  const held = (c: string) => counts === undefined || count.has(c);
  const others = [...count.entries()].sort(([, a], [, b]) => b - a).map(([c]) => c);
  const roles = [...new Set([...(picked !== 'any' ? [picked] : []), ...own.filter(held), ...others])].slice(
    0,
    MAX_ROLE_CHOICES,
  );
  return [
    ...roles.map((c) => ({
      id: c,
      label: categoryLabel(c),
      count: count.get(c),
    })),
    NO_PREFERENCE,
  ];
}

const LEVELS = ['junior', 'middle', 'senior', 'lead', 'staff'];

/** The usual levels, the picked one among them even when it is not usual, and any. */
export function levelChoices(picked: string): Choice[] {
  const levels = picked !== 'any' && !LEVELS.includes(picked) ? [...LEVELS, picked] : LEVELS;
  return [...levels.map((s) => ({ id: s, label: seniorityLabel(s) })), { id: 'any', label: 'Any' }];
}

/** The facet query the role choices are counted under: the skills (any of them) and the
 *  where answer, with no role, level or time window. */
export function roleFacetQuery(panel: Panel): URLSearchParams {
  const draft = profileFromPanel({ ...panel, role: 'any', level: 'any' });
  const params = filtersToParams(filtersFromProfile(asProfile({ ...draft, skills: [] })));
  if (panel.skills.length > 0) params.set('skills', panel.skills.join(','));
  return params;
}

function whereLabel(panel: Panel): string | null {
  if (panel.where === 'remote') return remoteLabel(panel.country, panel.region);
  if (panel.where === 'country') return panel.country ? countryLabel(panel.country) : null;
  return panel.where === 'anywhere' ? 'Anywhere' : null;
}

export function payLabel(panel: Panel): string {
  return panel.salaryMin == null ? 'Any' : `${salaryLabel(panel.salaryMin, null)} ${panel.currency}`;
}

const SUMMARY_SKILLS = 2;

/** The panel on one line, for the collapsed panel on a phone: what is set, in panel order. */
export function panelSummary(panel: Panel): string {
  const skills = panel.skills.slice(0, SUMMARY_SKILLS).join(', ');
  const more = panel.skills.length - SUMMARY_SKILLS;
  return [
    panel.level !== 'any' ? seniorityLabel(panel.level) : null,
    panel.role !== 'any' ? categoryLabel(panel.role) : null,
    skills ? (more > 0 ? `${skills} +${more}` : skills) : null,
    whereLabel(panel),
    panel.salaryMin != null ? payLabel(panel) : null,
  ]
    .filter(Boolean)
    .join(' · ');
}

// ---- panel → profile and search ----

/** What `profileStore.save` takes from the flow. */
export interface ProfileDraft {
  specializations: string[];
  skills: string[];
  seniorities: string[];
  location: LocationPreferences | null;
}

/** The location block for the where answer.
 *
 *  Remote is a remote work mode, and with a country known it is remote work this
 *  candidate can take from there: open worldwide, open to their region, or open to their
 *  country — the remote reach, which `filtersFromProfile` flattens to
 *  `regions=global,<region>&countries=<code>`. Without a country, a region a phrase named
 *  bounds it the same way (`regions=global,<region>`). A country is the remote reach with no work mode — the one
 *  shape `filtersFromProfile` flattens to exactly `countries=<code>`, which is the flow's
 *  search: a base alone would be withheld (it is folded in only for physical work modes),
 *  and naming the physical modes would turn on the remote-anywhere modifier. The base is
 *  recorded too, because that is where the candidate is. Anywhere records the base alone,
 *  which bounds nothing. */
function locationFor(where: WhereId, country: string, region: string): LocationPreferences | null {
  const none = { remote: {}, base: {}, relocation: { open: false } };
  if (where === 'remote' && country) {
    const home = regionFromCountry(country);
    const regions = home ? [WORLDWIDE_REGION, home] : [WORLDWIDE_REGION];
    return {
      ...none,
      work_modes: ['remote'],
      remote: { regions, countries: [country] },
      base: { country },
    };
  }
  if (where === 'remote' && region) {
    return { ...none, work_modes: ['remote'], remote: { regions: [WORLDWIDE_REGION, region] } };
  }
  if (where === 'remote') return { ...none, work_modes: ['remote'] };
  if (where === 'country' && country) {
    return { ...none, remote: { countries: [country] }, base: { country } };
  }
  if (where === 'anywhere' && country) return { ...none, base: { country } };
  return null;
}

/** The profile the flow saves: the role, the level, the skills, the where answer as location. */
export function profileFromPanel(panel: Panel): ProfileDraft {
  return {
    specializations: panel.role !== 'any' ? [panel.role] : [],
    seniorities: panel.level !== 'any' ? [panel.level] : [],
    skills: [...panel.skills],
    location: locationFor(panel.where, panel.country, panel.region),
  };
}

/** The draft as a whole profile with nothing excluded — the shape `filtersFromProfile`
 *  and the profile alert read. */
export function asProfile(draft: ProfileDraft): UserProfile {
  return {
    specializations: draft.specializations,
    skills: draft.skills,
    seniorities: draft.seniorities,
    excluded_skills: [],
    excluded_sources: [],
    excluded_companies: [],
    titles: [],
    job_languages: [],
    location_preferences: draft.location,
    derived_location: null,
    cv: null,
    created_at: null,
    updated_at: null,
  };
}

/** The match search's query string for the panel over the last `days` days. */
export function matchQuery(panel: Panel, days: number): string {
  const filters = filtersFromProfile(asProfile({ ...profileFromPanel(panel), skills: [] }));
  filters.salaryMin = panel.salaryMin;
  const params = filtersToParams(filters);
  if (panel.salaryMin != null) params.set('salary_currency', panel.currency);
  params.set('posted_within_days', String(days));
  return params.toString();
}

export const FIRST_WINDOW_DAYS = 7;
const WIDE_WINDOW_DAYS = 30;

/** The wider window to try when the first found nothing, or null to stop. */
export function widenedWindow(days: number, total: number): number | null {
  return total === 0 && days === FIRST_WINDOW_DAYS ? WIDE_WINDOW_DAYS : null;
}

// ---- one result ----

/** A job's skills split by the panel's: the ones the visitor has, and the ones they lack. */
export function skillFit(
  jobSkills: string[] | null | undefined,
  have: string[],
): { matched: string[]; missing: string[] } {
  const held = new Set(have.map((s) => s.toLowerCase()));
  const all = jobSkills ?? [];
  return {
    matched: all.filter((s) => held.has(s.toLowerCase())),
    missing: all.filter((s) => !held.has(s.toLowerCase())),
  };
}
