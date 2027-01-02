// The job-search filter vocabulary, for the docs. The bulk of the facet rows are
// DERIVED from the live FACETS registry (web/src/lib/facets.ts) — itself driven
// by the generated contracts mirrored from the Go StringFacets map — so a facet
// the SPA renders documents itself. A few StringFacets keys the SPA does not
// surface (company_size, education_level, salary_period) are added by hand so the
// docs cover the FULL API vocabulary, not just the SPA subset. The numeric/boolean
// filters and recipes are hand-written; they live in query_filter.go with no
// generated counterpart.
//
// Note on modifiers: query_filter.go applies repeat-OR, `_mode=and`, and
// `_exclude` UNIFORMLY to every string facet, so the docs state that once in
// FILTER_MODIFIERS rather than per row (the per-facet AND/OR toggle in facets.ts
// is a SPA UI choice, not an API limit).

import { FACETS } from '../facets';
import { COMPANY_FACETS } from '../directoryFacets';

/** One documented filter parameter. */
export interface FilterRow {
  param: string;
  label: string;
  /** Human summary of the accepted values. */
  values: string;
  /** A scalar filter's type; a facet (repeatable strings) leaves it out. */
  type?: 'boolean' | 'integer';
  /** A closed vocabulary's values: anything else matches nothing and is reported in `meta.ignored_values`. */
  options?: string[];
}

// A facet with no static option list is an open vocabulary (skills, countries,
// company_slug): its values come from the live distribution, so we point readers
// at /jobs/facets instead of enumerating them.
const OPEN_VOCAB = 'Open vocabulary. Call /jobs/facets for live values';

function valuesOf(options?: { value: string }[]): string {
  if (!options || options.length === 0) return OPEN_VOCAB;
  return options.map((o) => o.value).join(', ');
}

// StringFacets keys the SPA registry (facets.ts) does not render, kept in sync by
// hand. Values mirror the Go vocabularies (internal/dict/vocab).
const apiOnly = (param: string, label: string, options: string[]): FilterRow => ({
  param,
  label,
  values: options.join(', '),
  options,
});
const API_ONLY_FACETS: FilterRow[] = [
  apiOnly('company_size', 'Company size', ['1-10', '11-50', '51-200', '201-500', '501-1000', '1000+']),
  apiOnly('education_level', 'Education level', ['none', 'bachelor', 'master', 'phd']),
  apiOnly('salary_period', 'Salary period', ['year', 'month', 'day', 'hour']),
  apiOnly('is_tech', 'Technical role', ['tech', 'non_tech']),
];

// Facets whose SPA option list is a sample, not the vocabulary: the API takes any value
// (closedFacets in internal/search/search/query_values.go leaves them out).
const OPEN_WITH_OPTIONS = new Set(['collections', 'salary_currency']);

// A facet whose value list needs saying more than enumerating. Keyed by param, this
// replaces the derived `values` text for that row only — the row itself still comes
// from the FACETS registry, so the facet cannot be documented twice or go missing.
const VALUES_OVERRIDE: Record<string, string> = {
  cities:
    'Open vocabulary. Call /jobs/facets for live values. Dictionary aliases such as München and Köln resolve to canonical city names',
  // The one-sided vocabulary. An integrator who reads `role_type_exclude` as a
  // positive individual-contributor filter is building on a claim the catalogue
  // cannot support, so the caveat has to ride with the row rather than be inferred.
  role_type:
    'people_manager — the title names a people-management role. No value means no management marker was found, NOT that the job is individual-contributor, so role_type_exclude means "no marker", not "IC"',
  // The picker's grid runs to next year, so a sample of it would change every 1 January.
  yc_batch: 'Season and year as YC labels them (Winter, Spring, Summer or Fall), e.g. Winter 2012',
};

// A note appended to a facet's value list rather than replacing it. `management` is no
// longer a category, but an integration built before its retirement still sends it, and
// the filter answers it rather than matching nothing (search.retiredCategory).
const VALUES_NOTE: Record<string, string> = {
  clearance_levels:
    '. none = no detected clearance requirement (same as requires_clearance=false); other = a non-US scheme (UK SC/DV, AU NV1, NATO) or a clearance with no level; interim comes beside a level, not instead of one',
  category: '. The retired value management is still accepted and answered as role_type=people_manager',
  perks: '. Matched from the description. A posting without a perk does not mention it, but may still offer it',
  equity: '. not_stated means none was read, not that the job offers no equity',
  engagement:
    ". Employee or own business, in each market's own term (UK IR35, US W-2/1099/C2C, Polish B2B and umowy, Brazilian CLT/PJ, Russian ТК/ГПХ/самозанятость/ИП, German, Dutch, French, Spanish and Argentine freelance statuses), as stated in the title, description or source contract-type field. A posting offering several carries each; one that does not say carries none. Separate from employment_type",
};

// Values the API still accepts but the SPA no longer offers (see VALUES_NOTE).
const RETIRED_VALUES: Record<string, string[]> = { category: ['management'] };

/** Every string facet: the SPA-derived rows plus the API-only ones. */
export const FILTER_FACETS: FilterRow[] = [
  ...FACETS.map((f) => ({
    param: f.param,
    label: f.label,
    values: (VALUES_OVERRIDE[f.param] ?? valuesOf(f.options)) + (VALUES_NOTE[f.param] ?? ''),
    options:
      f.options?.length && !OPEN_WITH_OPTIONS.has(f.param)
        ? [...f.options.map((o) => o.value), ...(RETIRED_VALUES[f.param] ?? [])]
        : undefined,
  })),
  ...API_ONLY_FACETS,
];

/** Non-facet filters: numeric ranges and the boolean visa flag. These live in
 *  query_filter.go outside StringFacets, so they are documented by hand. */
export const FILTER_EXTRAS: FilterRow[] = [
  { param: 'visa_sponsorship', type: 'boolean', label: 'Visa sponsorship', values: 'true, false' },
  { param: 'requires_clearance', type: 'boolean', label: 'Security clearance required', values: 'true, false' },
  {
    param: 'via_recruiter',
    type: 'boolean',
    label: 'Posting says a recruiter publishes it for a client',
    values:
      'true — the description says so; false — every unmarked posting, including recruiter posts that never say so',
  },
  {
    param: 'former_employers',
    type: 'boolean',
    label: 'Hiring again: companies you have worked at and left',
    values:
      'true — signed in only, read from your experience bank. Names that do not resolve to exactly one company are left out. Anonymous requests get it in meta.ignored_params. `/jobs/facets` never applies it, even when signed in',
  },
  {
    param: 'watchlist',
    type: 'boolean',
    label: 'Your watchlist: companies you follow',
    values:
      'true — signed in only; an empty watchlist matches nothing. Anonymous requests get it in meta.ignored_params. Saved searches keep it, so `watchlist=true` alerts you to new postings at followed companies. `/jobs/facets` never applies it',
  },
  {
    param: 'new_hiring',
    type: 'boolean',
    label: 'Just started hiring: companies that began hiring this month',
    values:
      'true — companies with nothing open for the 90 days before the last 30 that then posted. Recomputed daily; empty until the first run. Same companies as `/insights/companies?sort=new`, without its `min_open` floor. Alerts and `/jobs/facets` do not apply it',
  },
  {
    param: 'salary_min',
    type: 'integer',
    label: 'Minimum salary',
    values: 'integer — minimum salary is at least this (pair with salary_currency)',
  },
  {
    param: 'salary_max',
    type: 'integer',
    label: 'Maximum salary',
    values: 'integer — maximum salary is at most this (pair with salary_currency)',
  },
  {
    param: 'experience_years_min',
    type: 'integer',
    label: 'Minimum experience',
    values: 'integer — jobs requiring at least this many years',
  },
  {
    param: 'experience_years_max',
    type: 'integer',
    label: 'Maximum experience',
    values:
      'integer — jobs requiring at most this many years (the figure experience_years_min bounds from below). 0 means jobs stating no experience is required. Either bound excludes jobs that state no requirement, unless experience_include_unspecified is set',
  },
  {
    param: 'experience_include_unspecified',
    type: 'boolean',
    label: 'Include unstated experience',
    values:
      'true — with either experience bound, keep jobs that state no requirement (most of the catalogue). No effect without a bound',
  },
  {
    param: 'experience_only_seniority_unspecified',
    type: 'boolean',
    label: 'Experience only without a level',
    values:
      'true — apply experience bounds only to jobs with no seniority level; jobs with a level pass. With seniority and seniority_include_unspecified this means "one of these levels, or no level and within the bound". No effect without a bound',
  },
  {
    param: 'seniority_include_unspecified',
    type: 'boolean',
    label: 'Include unstated seniority',
    values:
      'true — with seniority, also keep jobs with no seniority level (most of the catalogue). No effect without an included seniority',
  },
  {
    param: 'posted_within_days',
    type: 'integer',
    label: 'Posted within',
    values:
      'integer — the SOURCE states a posting date in the last N days. Some boards restate it on every crawl, so a months-old job can match. Sources cannot rewrite open_within_days',
  },
  {
    param: 'open_within_days',
    type: 'integer',
    label: 'Open within',
    values:
      'integer — freehire first recorded the job in the last N days, whatever date its source states. Independent of posted_within_days; set both to narrow together',
  },
  {
    param: 'apply_questions_max',
    type: 'integer',
    label: 'Application questions',
    values:
      'integer ≥ 0 — the application form requires at most N questions beyond name, contact details and CV (3 = the "short form" filter). Excludes jobs with no form freehire could read',
  },
  {
    param: 'hours_per_week_min',
    type: 'integer',
    label: 'Weekly hours, from',
    values:
      'integer ≥ 0 — stated weekly hours reach at least this many. A stated range ("10-20 hours per week", "up to 30", "20+") only has to overlap yours, so hours_per_week_min=10&hours_per_week_max=20 keeps a 15-25 hour job. Decimals widen to whole hours ("37.5 hours" reads as 37-38, so hours_per_week_min=38 keeps it). Excludes jobs with no weekly figure; "part-time" alone is not a figure',
  },
  {
    param: 'hours_per_week_max',
    type: 'integer',
    label: 'Weekly hours, up to',
    values:
      'integer ≥ 0 — stated weekly hours start at or below this many (overlap, as hours_per_week_min). 30 keeps 20-hour and "up to 40 hours" jobs and drops 40-hour ones. A value below hours_per_week_min matches nothing. Excludes jobs with no weekly figure',
  },
  {
    param: 'auto_apply_available',
    type: 'boolean',
    label: 'Auto-apply can attempt it',
    values:
      'true — only postings on an ATS that freehire auto-apply can currently attempt. Not a guarantee the submission succeeds',
  },
  {
    param: 'work_mode_remote_anywhere',
    type: 'boolean',
    label: 'Remote from anywhere, other modes at home',
    values:
      'true — with `remote`, a physical work_mode and a geography facet all set, means "remote anywhere, OR hybrid/onsite within the geography". Otherwise, or with work_mode_mode=and, it changes nothing',
  },
  {
    param: 'work_mode_remote_regions',
    label: 'Remote arm: regions',
    options: FILTER_FACETS.find((f) => f.param === 'regions')?.options,
    values:
      'Region values, as regions. Bounds the remote arm of work_mode_remote_anywhere, and is read only while that is in force',
  },
  {
    param: 'work_mode_remote_countries',
    label: 'Remote arm: countries',
    values:
      'ISO 3166-1 alpha-2 codes, as countries. Bounds the remote arm of work_mode_remote_anywhere, ORed with work_mode_remote_regions. Read only while that is in force',
  },
  {
    param: 'countries_only',
    type: 'boolean',
    label: 'Hide remote jobs open to many countries',
    values:
      'true — drops postings open to more than one country unless hybrid or onsite. Worldwide remote roles listing your country among many disappear; multi-country offices stay. No effect without an included `countries` value',
  },
];

/** How the cross-facet modifiers behave — they apply to every string facet. */
export const FILTER_MODIFIERS = [
  'Pass multiple values as a comma-separated list to OR them: `skills=go,rust` matches either. Repeating the param (`skills=go&skills=rust`) also works.',
  'Add `<param>_mode=and` to require all selected values: `skills=go,rust&skills_mode=and` matches both.',
  'Add `<param>_exclude=<value>` to exclude matches: `company_type_exclude=outstaff` drops outstaff jobs.',
  'Different facets are ANDed, as are numeric and boolean filters. Geography facets are the one exception, see below.',
  'Geography is a single OR group: `regions`, `countries`, `metros` and `cities` widen each other. `regions=eu&countries=BR` means "Europe or Brazil", and `regions=eu&countries=IT` returns everything `regions=eu` alone would. To search one country, drop the region: `countries=IT`. `_mode=and` does not apply to geography.',
  'Use `regions=none` to match jobs with no resolved geography. It ORs with other regions and supports `_exclude`.',
  'Unknown params are ignored, so old links and saved searches keep working. They come back in `meta.ignored_params` (at most 10), with `did_you_mean` for a singular of a real facet. Check it, or a dropped filter looks like a broad result. `/jobs/facets`, `/market/coverage` and `/companies` report the same, adding `meta` only when there is a warning. `/companies` has its own filters, so a jobs facet sent there is ignored.',
];

/** The company listing's filters (`GET /companies`): the SPA's company facets plus the
 *  job-derived `domains`. Values OR within a filter and AND across filters; there is no
 *  `_exclude` or `_mode`. A long vocabulary is sampled, not listed. */
export const COMPANY_FILTERS: FilterRow[] = [
  ...COMPANY_FACETS,
  {
    param: 'domains',
    label: 'Job-derived domains, aggregated per company',
    options: FACETS.find((f) => f.param === 'domains')?.options,
  },
].map((f) => {
  const values = (f.options ?? []).map((o) => o.value);
  const sampled = values.length > 30 ? `e.g. ${values.slice(0, 5).join(', ')}` : valuesOf(f.options);
  return { param: f.param, label: f.label, values: VALUES_OVERRIDE[f.param] ?? sampled };
});
// API-only: the SPA's catalogue does not render it.
COMPANY_FILTERS.push({
  param: 'hq_country',
  label: 'Headquarters country',
  values: 'ISO 3166-1 alpha-2 codes, any case — company headquarters. `countries` is where its open jobs are',
});
COMPANY_FILTERS.push(
  {
    param: 'employee_count_min',
    type: 'integer',
    label: 'Minimum headcount',
    values:
      'A non-negative integer, inclusive — company headcount (`company_size` is the size band on its postings). Companies with unknown headcount never match',
  },
  {
    param: 'employee_count_max',
    type: 'integer',
    label: 'Maximum headcount',
    values: 'A non-negative integer, inclusive; combine with `employee_count_min` for a range',
  },
);

/** Worked filter recipes shown as ready-to-run examples. */
export interface Recipe {
  title: string;
  query: string;
}

export const RECIPES: Recipe[] = [
  { title: 'Senior Go, remote, in the CIS region', query: 'q=go&seniority=senior&work_mode=remote&regions=cis' },
  {
    title: 'Backend roles, freshest first, in Germany',
    query: 'category=backend&countries=DE&sort=posted_at&order=desc',
  },
  {
    title: 'One country only: a region param would widen it',
    query: 'countries=IT&employment_type=contract',
  },
  { title: 'Must use both Go and Rust', query: 'skills=go,rust&skills_mode=and' },
  { title: 'Exclude outstaff companies', query: 'company_type_exclude=outstaff' },
  {
    title: 'At least $100k, with visa sponsorship',
    query: 'salary_currency=USD&salary_min=100000&visa_sponsorship=true',
  },
  { title: 'Excluding jobs that need a security clearance', query: 'clearance_levels=none' },
  { title: 'Jobs stating Secret or Top Secret clearance', query: 'clearance_levels=secret,top_secret' },
  { title: 'Only jobs that need a security clearance', query: 'requires_clearance=true' },
];
