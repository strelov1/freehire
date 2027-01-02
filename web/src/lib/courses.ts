// The courses section (/courses): its vocabulary, the URL filter model, and the
// formatting and structured data the list and detail pages share. Pure and `$app`-free,
// so all of it is unit-tested without a DOM.

import type { Course } from './api-types';

/** Must equal the backend's courseSitemapChunk: one sitemap file of course pages. */
export const COURSE_SITEMAP_CHUNK = 40000;

export const COURSE_SOURCES = {
  coursera: 'Coursera',
  'mit-learn': 'MIT Learn',
  'microsoft-learn': 'Microsoft Learn',
} as const satisfies Record<string, string>;

export const COURSE_LEVELS = {
  beginner: 'Beginner',
  intermediate: 'Intermediate',
  advanced: 'Advanced',
} as const satisfies Record<string, string>;

/** The languages the list offers to filter by: the ones with a catalogue to speak of.
 *  Any other code still works in the URL. */
export const COURSE_LANGUAGES = ['en', 'es', 'fr', 'pt', 'ar', 'de', 'zh', 'ja', 'ko', 'ru'] as const;

// An unknown value renders as itself: a new source shows up readable before this file
// learns its name.
export const courseSourceLabel = (source: string): string =>
  (COURSE_SOURCES as Record<string, string>)[source] ?? source;
export const courseLevelLabel = (level: string): string => (COURSE_LEVELS as Record<string, string>)[level] ?? level;

const languageNames = new Intl.DisplayNames(['en'], { type: 'language' });

export const languageLabel = (code: string): string => (code ? (languageNames.of(code) ?? code) : '');

/** The filters a list URL carries, under the API's own param names. Facets are arrays
 *  because the API ORs repeated values. */
export interface CourseFilters {
  q: string;
  source: string[];
  level: string[];
  language: string[];
  provider: string[];
  skill: string[];
  certification: string[];
}

export type CourseFacet = Exclude<keyof CourseFilters, 'q'>;

const LIST_FACETS: Record<Exclude<CourseFacet, 'provider'>, (v: string) => boolean> = {
  source: (v) => v in COURSE_SOURCES,
  level: (v) => v in COURSE_LEVELS,
  language: (v) => /^[a-z]{2}$/.test(v),
  skill: () => true,
  certification: () => true,
};

/** What reading needs, which the page's read-only address params give too. */
type ReadonlyParams = Pick<URLSearchParams, 'get' | 'getAll'>;

function values(params: ReadonlyParams, key: Exclude<CourseFacet, 'provider'>): string[] {
  const parts = params.getAll(key).flatMap((raw) => raw.split(','));
  return [...new Set(parts.map((p) => p.trim().toLowerCase()).filter((v) => v && LIST_FACETS[key](v)))];
}

/** Read the filters from a list URL, dropping what the API would not understand: these
 *  URLs are hand-edited and crawled. */
export function courseFiltersFromParams(params: ReadonlyParams): CourseFilters {
  return {
    q: (params.get('q') ?? '').trim(),
    source: values(params, 'source'),
    level: values(params, 'level'),
    language: values(params, 'language'),
    // Not split on commas: an organisation's name may hold one.
    provider: [...new Set(params.getAll('provider').filter(Boolean))],
    skill: values(params, 'skill'),
    certification: values(params, 'certification'),
  };
}

const FACET_ORDER = ['source', 'level', 'language', 'provider', 'skill', 'certification'] as const;

/** The filters as query params, in one fixed order, empty ones omitted. */
export function courseFiltersToParams(filters: CourseFilters): URLSearchParams {
  const params = new URLSearchParams();
  if (filters.q) params.set('q', filters.q);
  for (const key of FACET_ORDER) for (const value of filters[key]) params.append(key, value);
  return params;
}

/** Canonical and robots for the list: a filtered view is canonical to itself but kept
 *  out of the index, as is an empty one. */
export function courseListSeo(
  origin: string,
  filters: CourseFilters,
  pageNumber: number,
  total: number,
): { canonical: string; robots?: string } {
  const params = courseFiltersToParams(filters);
  const filtered = params.size > 0;
  if (pageNumber > 1) params.set('page', String(pageNumber));
  const qs = params.toString();
  return {
    canonical: `${origin}/courses${qs ? `?${qs}` : ''}`,
    robots: filtered || total === 0 ? 'noindex, follow' : undefined,
  };
}

/** Study time in words, or null when the source states none. */
export function formatDuration(hours: number | null): string | null {
  if (!hours) return null;
  if (hours < 1) return `${Math.round(hours * 60)} min`;
  const words = hours.toLocaleString('en-US', { maximumFractionDigits: 1 });
  return `${words} ${words === '1' ? 'hour' : 'hours'}`;
}

export const priceLabel = (free: boolean | null): string | null => (free === null ? null : free ? 'Free' : 'Paid');

/** schema.org Course for one course page, holding only what the source said. */
export function courseJsonLd(course: Course): Record<string, unknown> {
  const ld: Record<string, unknown> = {
    '@context': 'https://schema.org',
    '@type': 'Course',
    name: course.title,
    url: course.url,
  };
  if (course.summary) ld.description = course.summary;
  if (course.provider) ld.provider = { '@type': 'Organization', name: course.provider };
  if (course.language) ld.inLanguage = course.language;
  if (course.is_free !== null) ld.isAccessibleForFree = course.is_free;
  if (course.level) ld.educationalLevel = courseLevelLabel(course.level);
  if (course.image_url) ld.image = course.image_url;
  return ld;
}
