// FAQ for the /jobs-api landing — the single source for both the visible section
// (JobsApiLandingView.svelte) and the FAQPage JSON-LD, which Google drops when the two
// disagree. Answers state what the product does today; what is coming is said to be coming.

import type { FaqItem } from './seo';

export const JOBS_API_FAQ: FaqItem[] = [
  {
    question: 'Can I use the freehire API in a commercial product?',
    answer:
      'Yes, with an API plan. It lets you store postings and show them in your product, such as a job board, recruiting tool or agent you sell. Without a plan, use is personal and non-commercial. You may never resell the raw data as its own dataset or feed.',
  },
  {
    question: 'Can I use freehire instead of the Indeed or LinkedIn job APIs?',
    answer:
      'Yes. Job boards tend to keep their job APIs for approved partners, and freehire needs no approval. The read API answers without a key, and a plan takes a free account and a card. Postings come from employers’ own applicant-tracking systems, so you get their listing and apply link, not a board’s copy. Filters for title, skills, place, work mode and salary use one schema.',
  },
  {
    question: 'Do I pay per job, per record or per request?',
    answer:
      'None of those. A plan has a flat monthly price. Every request returns full postings, up to 100 per page, and the bill does not change with how much you read.',
  },
  {
    question: 'What is the difference between the API and Data plans?',
    answer:
      'Both have the same fields, filters, company data and commercial-use licence. Data adds a daily bulk file of the whole open catalogue (gzip JSON Lines), listed at GET /api/v1/catalogue/snapshots.',
  },
  {
    question: 'Which plan fits research or skills analytics?',
    answer:
      'The API plan has the fields, filters and licence for research and skills analytics. If something is missing, write to hello@freehire.me. We add features on request.',
  },
  {
    question: 'Can I keep historical postings and train models on them?',
    answer:
      'Yes, with a plan. You may keep postings as history, analyse changes in skills, salaries and demand, and build, train and evaluate statistical or machine-learning models, including in commercial products. You may not pass raw postings on as their own dataset or feed.',
  },
  {
    question: 'Is there a free tier?',
    answer:
      'Yes. The read API answers without a key for personal and non-commercial use. Build against it for free and take a plan when you go live.',
  },
  {
    question: 'What are the rate limits, and do I need an account?',
    answer:
      "Per 60 seconds: no key, 300 requests per IP (agent search has its own 300); a Free account's key, 300 (Pro 800); API plan, 1,200; Data plan, 6,000 on Data endpoints and 1,200 elsewhere. Search and agent search share the account budget. Every tier returns up to 100 results per page. Commercial use and paid limits need an API or Data plan on a free freehire account.",
  },
  {
    question: 'How do I authenticate?',
    answer:
      'Create a full-access key on your API keys page and send it as an Authorization: Bearer header. Signed-in MCP and CLI connections can also use OAuth.',
  },
  {
    question: 'How fresh is the data, and do closed jobs disappear?',
    answer:
      "Postings are re-read on each source's crawl schedule, with no fixed interval promised. One that a complete crawl stops listing is closed, not deleted, after 48 hours unseen by default. Some sources wait up to 35 days, when they keep postings up that long. Search returns open postings only, but a posting fetched by its slug still answers after it closes, with its closed_at. To stay in sync, follow the change feed (GET /jobs/changes) or subscribe a change webhook (POST /me/change-webhooks) for postings that open, close and reopen.",
  },
  {
    question: 'Can I cancel?',
    answer: 'Yes, any time, from the billing portal. The plan runs to the end of the paid period.',
  },
  {
    question: 'What happens to the data I stored when my plan ends?',
    answer:
      'We delete nothing on your side. Stop showing the postings in your product. You may keep stored data for internal analysis. Aggregated figures, trends, indicators and models you trained stay yours, and you may use them commercially if they do not reproduce the postings.',
  },
];
