// /open FAQ — the single source for both the visible section (routes/open) and the
// FAQPage JSON-LD. Google requires the schema's answers to match the on-page text,
// so they share this. Answers are written answer-first, kept to two or three
// sentences, and describe the actual load path in routes/open/+page.server.ts, not a
// promise about it. Keep the count even: the section renders in a two-column grid,
// and an odd item leaves a half-width cell hanging.

import type { FaqItem } from './seo';

export const OPEN_FAQ: FaqItem[] = [
  {
    question: 'Where do these numbers come from?',
    answer:
      "From freehire's public API at request time, plus the GitHub REST API for repository stats. Each number links to its endpoint.",
  },
  {
    question: 'How fresh are they?',
    answer:
      'Catalogue scale, daily movement, member growth and engagement are read live, cached about a minute on the server and five in your browser. Repository stats refresh hourly, since unauthenticated GitHub calls are capped at 60 per hour. Distribution breakdowns use a daily rollup and lag up to a day.',
  },
  {
    question: 'Do the engagement counts expose anyone?',
    answer:
      'No. Each is one total, and the queries select no user id, email or row. "Inboxes connected" counts live Gmail grants plus claimed freehire addresses, never messages.',
  },
  {
    question: 'Can I query the same data myself?',
    answer:
      'Yes. Job search, company data and facets need no account. Saving and tracking need a key. Every endpoint is documented in a published OpenAPI schema.',
  },
  {
    question: 'What counts as an open job?',
    answer:
      'A crawled posting not yet detected as closed. When a vacancy leaves its source board, it is marked closed, not deleted, and counted in the "removed" bars above. The count is not de-duplicated: a role on several boards counts once per posting, so it exceeds the unique jobs you can browse.',
  },
  {
    question: 'Why publish all of this?',
    answer:
      'So you can check our claims. Figures quoted elsewhere on the site, or by an AI assistant citing freehire, should match this live page.',
  },
];
