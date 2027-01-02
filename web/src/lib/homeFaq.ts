// The site's FAQ content — the single source for both the visible section
// (HomeClosing.svelte) and the FAQPage JSON-LD. Google requires the schema's answers to
// match the on-page text, so they share this. Both now render on /about, which is
// where HomeView moved when the homepage became the job feed; the schema has to
// follow the visible copy, so it must not be emitted from a page that no longer
// shows it. Answers are written answer-first and stay honest to what the product does.

import type { FaqItem } from './seo';

export const HOME_FAQ: FaqItem[] = [
  {
    question: 'What is freehire?',
    answer:
      'freehire is a free, open-source tech job aggregator. It reads company career boards (Greenhouse, Lever, Ashby, Teamtailor and more), removes duplicates and tags each job with stack, seniority, salary and location.',
  },
  {
    question: 'Is freehire free to use?',
    // No price here: /pricing reads it from the plans the backend sells, and a number
    // written into this answer would go stale the first time that price moved.
    answer:
      'Finding and tracking jobs is free, including every filter, daily job alerts and the tracking board. The code is open source (MIT). Paid Pro adds CV tailoring, cover letters, recruiter contacts and an extension that fills in applications. See the pricing page. Sponsored jobs are labelled, and there is no résumé harvesting.',
  },
  {
    question: 'Where do the job listings come from?',
    answer:
      'Mostly from companies’ public applicant tracking systems (ATS), such as Greenhouse, Lever, Ashby, Teamtailor and SuccessFactors. Some come from job boards and aggregators. Every posting is normalized to one schema, and matching copies of a role are merged.',
  },
  {
    question: 'How is freehire different from other job boards?',
    answer:
      'Unlike traditional job boards, freehire takes most jobs from company career pages. Employers can pay for a few slots, always labelled “Sponsored”. Anyone can add a company or ATS source to the open-source code.',
  },
  {
    question: 'Can I use freehire from the command line or with AI agents?',
    answer:
      'Yes. Use the CLI or HTTP API to search, open and track jobs. Create an API key and add --json for JSON output.',
  },
  {
    question: 'How do I get notified about new jobs?',
    answer:
      'Save a search (stack, seniority, region, salary) and subscribe. freehire sends new matches to you on Telegram as a digest.',
  },
  {
    question: 'Is freehire related to freehire.org?',
    answer:
      'No. freehire.org is a platform where employers look for engineers, run by the nonprofit Freehire Inc. freehire (freehire.me) is an open-source tech job search engine run by ILYA STRELOV TECNOLOGIA DA INFORMACAO LTDA in Florianópolis, Brazil.',
  },
];
