// The CV-first onboarding flow's two public routes (internal/api/handler/onboarding_*.go).
// Neither stores anything: the parse answers with what it read, the match search with
// the jobs that fit, and the browser keeps both until an account exists.

import type { Job, Report as ATSReport } from '../generated/contracts';
import type { components } from '../generated/api.js';
import type { ListMeta } from './companies';

/** What `POST /api/v1/onboarding/cv/dictionary` read from a CV with no model: the
 *  dictionary fields and the ATS report. It answers in well under a second, so the page
 *  can show it while `POST /api/v1/onboarding/cv` is still reading the rest. */
export interface OnboardingDictionaryParse {
  /** Canonical skill tags. */
  skills: string[];
  /** Classify precedence order, primary first. */
  categories: string[];
  seniority?: string;
  report: ATSReport;
}

/** What `POST /api/v1/onboarding/cv` read from a CV: the dictionary read plus the
 *  model-read fields (name, headline, country, years, companies), which are empty when
 *  `structured_available` is false. Contact fields are never part of it, and the name is
 *  cut to the first name. */
export interface OnboardingParse extends OnboardingDictionaryParse {
  structured_available: boolean;
  first_name: string;
  headline: string;
  /** ISO 3166-1 alpha-2, lowercase; empty when the residence resolved to no country. The
   *  residence itself is never sent as text. */
  country: string;
  total_years: number;
  /** At most four, most recent first. */
  companies: string[];
}

/** What `POST /api/v1/onboarding/linkedin` read from a public LinkedIn profile: the same
 *  read as a CV's, plus the profile as CV text, which the browser keeps in place of a PDF
 *  and stores as the account's CV once there is one. */
export interface OnboardingLinkedInParse extends OnboardingParse {
  cv_text: string;
}

/** One ranked job from `POST /api/v1/onboarding/matches`: the same job view the search
 *  serves, plus how well its skills match the posted ones. */
export type OnboardingMatch = Omit<components['schemas']['OnboardingMatch'], 'job'> & { job: Job };

export interface OnboardingMatches {
  data: OnboardingMatch[];
  meta: ListMeta;
}
