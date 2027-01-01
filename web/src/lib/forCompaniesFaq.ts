// /for-companies FAQ — the single source for both the visible section
// (ForCompaniesView.svelte) and the FAQPage JSON-LD. Google requires the schema's
// answers to match the on-page text, so they share this. Answers restate the ingest
// mechanics the page already describes (scheduled crawl, normalize + dedup,
// stale-sweep close) rather than adding new promises.

import type { FaqItem } from './seo';

export const FOR_COMPANIES_FAQ: FaqItem[] = [
  {
    question: 'What does it cost to list our board?',
    answer: 'Listing is free: no listing fee and no paywall. The one paid option is a slot labelled “Sponsored”.',
  },
  {
    question: 'Which ATS platforms can we self-add?',
    answer:
      'Greenhouse, Lever, Ashby, Workable, Recruitee, SmartRecruiters, Personio, BambooHR, Workday, Teamtailor and Rippling. On these, listing your company takes one line in the source file.',
  },
  {
    question: 'Our ATS is not on that list — can we still be indexed?',
    answer:
      'Yes. The crawler covers far more providers than the self-serve list, and you can contribute an adapter for another. Open an issue or pull request on the repository.',
  },
  {
    question: 'How quickly do new roles appear?',
    answer: 'We poll your board roughly once a day. A new role reaches search within a few hours of that crawl.',
  },
  {
    question: 'What happens when we take a role down?',
    answer: 'It closes automatically. Once it leaves your board, freehire marks it closed and removes it from search.',
  },
  {
    question: 'Do we have to maintain a second copy of our jobs?',
    answer: 'No. freehire reads your ATS board: what you publish there gets listed, and what you remove gets closed.',
  },
];
