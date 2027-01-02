import type { Certification } from './api-types';

// The certifications section's vocabulary and URL shape: the /certifications list and one
// certification's page.

export const CERTIFICATION_CATEGORIES = [
  { value: 'cloud', label: 'Cloud' },
  { value: 'security', label: 'Security' },
  { value: 'devops', label: 'DevOps' },
  { value: 'data', label: 'Data & AI' },
  { value: 'networking', label: 'Networking' },
  { value: 'project_management', label: 'Project management' },
  { value: 'agile', label: 'Agile' },
  { value: 'finance', label: 'Finance' },
  { value: 'safety', label: 'Safety' },
  { value: 'other', label: 'Other' },
] as const;

export const CERTIFICATION_LEVELS = [
  { value: 'foundational', label: 'Foundational' },
  { value: 'associate', label: 'Associate' },
  { value: 'professional', label: 'Professional' },
  { value: 'expert', label: 'Expert' },
] as const;

export type CertificationFilters = {
  q: string;
  issuer: string;
  category: string;
  level: string;
  sort: 'demand' | 'name';
};

export function certificationFiltersFromParams(params: URLSearchParams): CertificationFilters {
  const known = (key: string, values: readonly { value: string }[]) => {
    const v = params.get(key) ?? '';
    return values.some((o) => o.value === v) ? v : '';
  };
  return {
    q: (params.get('q') ?? '').trim(),
    issuer: params.get('issuer') ?? '',
    category: known('category', CERTIFICATION_CATEGORIES),
    level: known('level', CERTIFICATION_LEVELS),
    sort: params.get('sort') === 'name' ? 'name' : 'demand',
  };
}

/** The filters as the list's query, without defaults. The API reads the same names. */
export function certificationFiltersToParams(f: CertificationFilters): URLSearchParams {
  const params = new URLSearchParams();
  for (const key of ['q', 'issuer', 'category', 'level'] as const) {
    if (f[key]) params.set(key, f[key]);
  }
  if (f.sort === 'name') params.set('sort', 'name');
  return params;
}

/** The /jobs query that opens what a certification's `job_count` counted. */
export function certificationJobsQuery(phrase: string): string {
  return new URLSearchParams({ q: `"${phrase}"` }).toString();
}

export function certificationJobsLabel(count: number | null): string | null {
  if (count === null) return null;
  return `${count.toLocaleString('en-US')} open ${count === 1 ? 'job' : 'jobs'}`;
}

function certificationCategoryLabel(category: string): string {
  return CERTIFICATION_CATEGORIES.find((c) => c.value === category)?.label ?? category;
}

/** The line under a certification's name: issuer, level when it has one, category. */
export function certificationMeta(c: Pick<Certification, 'issuer' | 'level' | 'category'>): string {
  const level = CERTIFICATION_LEVELS.find((l) => l.value === c.level)?.label;
  return [c.issuer, level, certificationCategoryLabel(c.category)].filter(Boolean).join(' · ');
}

/** The listed issuer an URL value names, whatever its case: the API ignores case, and the
 *  list's select has to show the same choice. '' when no issuer is listed under it. */
export function certificationIssuerName(issuers: readonly { name: string }[], typed: string): string {
  return issuers.find((i) => i.name.toLowerCase() === typed.toLowerCase())?.name ?? '';
}
