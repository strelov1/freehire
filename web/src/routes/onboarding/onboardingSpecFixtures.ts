// Fixtures shared by the /onboarding page specs (page.spec.ts, page.saving.spec.ts):
// a parsed CV, the top matches, and the steps that give the page a CV or a phrase.
import { fireEvent, screen } from '@testing-library/svelte';

import type { Job, OnboardingDictionaryParse, OnboardingParse } from '#lib/types.js';

export const parse: OnboardingParse = {
  structured_available: true,
  first_name: 'Ana',
  headline: 'Backend engineer',
  country: 'br',
  total_years: 9,
  companies: ['Nubank', 'Stone'],
  skills: ['go', 'kubernetes'],
  categories: ['backend'],
  seniority: 'senior',
  report: {
    overall: 64,
    potential: 88,
    reviewed: false,
    strong_keywords: [],
    recommended_keywords: [],
    categories: [
      {
        id: 'impact',
        label: 'Impact',
        score: 5,
        max: 20,
        items: [{ points: 0, text: 'Quantify results', status: 'fail' }],
      },
    ],
  },
};

/** The dictionary half of `parse`, as the quick read answers it. */
export const dictionaryRead: OnboardingDictionaryParse = {
  skills: parse.skills,
  categories: parse.categories,
  seniority: parse.seniority,
  report: parse.report,
};

export const job = (n: number, company = 'Acme') =>
  ({
    public_slug: `job-${n}`,
    title: `Platform Engineer ${n}`,
    company,
    work_mode: 'remote',
    countries: ['br'],
    skills: ['go', 'kubernetes'],
  }) as unknown as Job;

// Seven top matches at five employers, out of 526 the search found.
const COMPANIES = ['Magnit Tech', 'Placements24', 'Magnit Tech', 'Acme', 'Globex', 'Initech', 'Umbrella'];
export const topMatches = COMPANIES.map((c, i) => ({ job: job(i + 1, c), match_percent: 92 - i }));

const pdf = () => new File(['%PDF'], 'cv.pdf', { type: 'application/pdf' });

export async function dropCv() {
  const input = document.querySelector('input[type=file]') as HTMLInputElement;
  await fireEvent.change(input, { target: { files: [pdf()] } });
}

/** Type into the start field and submit it. */
export async function submitText(text: string) {
  await fireEvent.input(screen.getByLabelText('Paste your CV, or describe the job you want'), {
    target: { value: text },
  });
  await fireEvent.click(screen.getByRole('button', { name: /Show jobs/ }));
}

/** Wait for the first results (526 found by the default mock). */
export async function results() {
  await screen.findByRole('heading', { name: '526 open jobs fit you' });
}
