// FAQ for the /jobs-api landing — the single source for both the visible section
// (JobsApiLandingView.svelte) and the FAQPage JSON-LD, which Google drops when the two
// disagree. Answers state what the product does today; what is coming is said to be coming.

import type { FaqItem } from './seo';

export const JOBS_API_FAQ: FaqItem[] = [
  {
    question: 'Can I use the freehire API in a commercial product?',
    answer:
      'Yes, with an API plan. A plan licenses you to store the postings you read and show them in your own product — a job board, a recruiting tool, an agent you sell. Without a plan the API is for personal and non-commercial use. Either way you may not resell the raw data as a dataset or feed of its own.',
  },
  {
    question: 'Can I use freehire instead of the Indeed or LinkedIn job APIs?',
    answer:
      'Yes. Job boards tend to keep their job APIs for approved partners; freehire needs no approval. The read API answers without a key, and a plan takes a free account and a card. The postings are read from employers’ own applicant-tracking systems, so you get the employer’s own listing and apply link rather than a board’s copy of it, with the same filters — title, skills, place, work mode, salary — in one schema.',
  },
  {
    question: 'Do I pay per job, per record or per request?',
    answer:
      'None of those. A plan has a flat monthly price, and every request returns full postings — up to 100 per page — so the size of the catalogue you read does not change the bill.',
  },
  {
    question: 'What is the difference between the API and Data plans?',
    answer:
      'Both carry the same fields, filters, company data and commercial-use licence. The Data plan adds a daily bulk file of the whole open catalogue (gzip JSON Lines), listed at GET /api/v1/catalogue/snapshots.',
  },
  {
    question: 'Which plan fits research or skills analytics?',
    answer:
      'The API plan includes the fields, filters and licence needed for research and skills analytics. If your project needs something it does not offer, write to hello@freehire.me — we add features on request.',
  },
  {
    question: 'Can I keep historical postings and train models on them?',
    answer:
      'Yes, with a plan. You may keep the postings you read as a history, analyse how skills, salaries and demand change over time, and use the data to build, train and evaluate statistical or machine-learning models, including in a commercial product. What you may not do is hand the raw postings on as a dataset or feed of their own.',
  },
  {
    question: 'Is there a free tier?',
    answer:
      'Yes: the read API answers without a key for personal and non-commercial use. It is the same API, so you can build against it for free and switch to a plan when you go live.',
  },
  {
    question: 'What are the rate limits, and do I need an account?',
    answer:
      "Per 60 seconds: no key, 300 requests per IP (agent search has its own 300); a Free account's key, 300 (Pro 800, Ultra 1,000); API plan, 1,200; Data plan, 6,000 on its own Data endpoints and 1,200 elsewhere. Search and agent search share the account budget. Every tier returns up to 100 results per page. Commercial use and the paid limits need an API or Data plan on a free freehire account.",
  },
  {
    question: 'How do I authenticate?',
    answer:
      'Create a full-access key on your API keys page and send it as an Authorization: Bearer header. Signed-in MCP and CLI connections can also authenticate through OAuth.',
  },
  {
    question: 'How fresh is the data, and do closed jobs disappear?',
    answer:
      "Each posting is re-read on its source's crawl schedule (no fixed interval is promised), and a posting a complete crawl stops listing is closed after 48 hours unseen by default (some sources wait longer, up to 35 days, when the source itself keeps postings up that long), not deleted. Search returns open postings only; a single posting fetched by its slug still answers after it closes, carrying its closed_at. To stay in sync, follow the change feed (GET /jobs/changes) or subscribe a change webhook (POST /me/change-webhooks) for postings that open, close and reopen.",
  },
  {
    question: 'Can I cancel?',
    answer: 'Any time, from the billing portal. The plan stays until the end of the period you paid for.',
  },
  {
    question: 'What happens to the data I stored when my plan ends?',
    answer:
      'We delete nothing on your side. Stop showing the postings in your product; you may keep what you stored for your own internal analysis. What you derived from the data — aggregated figures, trends, indicators and the models you trained — stays yours, and you may keep using it commercially as long as it does not reproduce the postings themselves.',
  },
];
