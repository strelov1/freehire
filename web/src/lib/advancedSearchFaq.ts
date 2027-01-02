// Advanced-search landing FAQ — the single source for both the visible section
// (AdvancedSearchLandingView.svelte) and the FAQPage JSON-LD
// (routes/features/advanced-search). Answers stay honest to the real facet
// registry (web/src/lib/facets.ts) and the saved-search/notify pipeline
// (internal/notify) rather than describing an idealized version of either.

import type { FaqItem } from './seo';

export const ADVANCED_SEARCH_FAQ: FaqItem[] = [
  {
    question: 'How many filters are there?',
    answer:
      'Twenty: role, specialization, seniority, skills, AI specialization, region, country, city, work format, relocation, company type, company, industry, employment type, salary currency, English level, posting freshness, language, source, and curated collections such as remote-worldwide roles or YC companies. The CLI’s `facets` command lists them.',
  },
  {
    question: 'Can I exclude a value instead of just not selecting it?',
    answer:
      'Yes, for nineteen of the twenty; curated collections cannot be excluded. Click a pill once to include it, again to exclude it, a third time to clear it. Excluding rules out a company, source or stack without narrowing anything else.',
  },
  {
    question: 'What happens when I save a search?',
    answer:
      'It appears under Saved searches & alerts on your profile. Turn on Telegram, email or push, and freehire sends new matches in a daily digest, or instantly on Pro.',
  },
  {
    question: 'Do the same filters work outside the browser?',
    answer:
      'Yes. The public API and CLI use the filter panel’s parameter names, such as role, regions, skills and company_type. `freehire facets` prints the live values.',
  },
];
