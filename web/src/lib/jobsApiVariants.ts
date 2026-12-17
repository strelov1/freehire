// The /jobs-api hero re-worded for the paid-search ad group a visitor clicked. Each group's
// ad promises one thing — no publisher programme, no partner approval, no scraper per ATS —
// and the page has to say that back first. Picked by `?v=` on the ad's final URL; the
// canonical stays /jobs-api, so to a crawler the variants are one page.
//
// No figure is written here: a public number comes from the loader's snapshot or is not
// said (docs/agents/public-figures.md).

import type { ProviderKind } from './types';

/** The request the hero's live demo starts on. */
export type JobsApiPlaygroundPreset = { q: string; country: string; sourceType?: ProviderKind; source?: string };

export type JobsApiVariant = {
  headline: string;
  lead: string;
  playground: JobsApiPlaygroundPreset;
  /** Sources the strip shows first, whatever their rank — the platforms the ad named. */
  pinnedSources?: readonly string[];
};

const VARIANTS = {
  indeed: {
    headline: 'Looking for an Indeed API alternative?',
    lead: 'Open job postings read from employers’ own applicant-tracking systems, de-duplicated and structured, behind one REST API. No publisher programme to join and no per-job fees — try it without a key.',
    playground: { q: 'nurse', country: 'us' },
  },
  linkedin: {
    headline: 'A jobs API without a partner programme.',
    lead: 'Sign up, create a key and search millions of open postings by title, skills, place, work mode and salary. No approval to wait for, no sales call, one flat monthly price.',
    playground: { q: 'product manager', country: 'us' },
  },
  ats: {
    headline: 'Workday, Greenhouse, Lever and the rest. One jobs API.',
    lead: 'Stop maintaining a scraper per applicant-tracking system. We read the boards, de-duplicate the postings, close the ones that disappear and serve them all in one schema.',
    playground: { q: 'engineer', country: 'us', sourceType: 'ats', source: 'workday' },
    pinnedSources: ['workday', 'greenhouse', 'lever', 'icims', 'smartrecruiters', 'ashby'],
  },
  google: {
    headline: 'A job search API, no results scraping.',
    lead: 'Structured postings from employers’ own applicant-tracking systems instead of parsing a search engine’s job results — every filter a results page has, as a query parameter.',
    playground: { q: 'data engineer', country: 'us' },
  },
  glassdoor: {
    headline: 'Job listings, not reviews.',
    lead: 'Millions of open postings with title, skills, work mode and the salary range when the employer states it, behind one API and under a licence to show them in your product.',
    playground: { q: 'software engineer', country: 'us' },
  },
} satisfies Record<string, JobsApiVariant>;

/** Every source some variant pins, so the loader can measure them even below the top. */
export const PINNED_SOURCES: readonly string[] = [
  ...new Set(Object.values(VARIANTS).flatMap((v: JobsApiVariant) => v.pinnedSources ?? [])),
];

/** The variant `?v=` names, or null for the plain page (no value, or one we do not know). */
export function jobsApiVariant(v: string | null): JobsApiVariant | null {
  return v !== null && Object.prototype.hasOwnProperty.call(VARIANTS, v) ? VARIANTS[v as keyof typeof VARIANTS] : null;
}
