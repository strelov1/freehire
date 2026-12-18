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
      'freehire is a free, open-source tech job aggregator. It pulls tech job postings straight from company career boards — Greenhouse, Lever, Ashby, Teamtailor and more — removes duplicates, and tags each role with its stack, seniority, salary and location, so you search jobs, not job boards.',
  },
  {
    question: 'Is freehire free to use?',
    // No price here: /pricing reads it from the plans the backend sells, and a number
    // written into this answer would go stale the first time that price moved.
    answer:
      'Finding and tracking jobs is free: search with every filter, daily job alerts and the application tracking board. The code is open source under the MIT license. Pro is a paid plan that adds tools for applying, such as CV tailoring, cover letters, recruiter contacts and a browser extension that fills in applications. Current prices are on the pricing page. There are no sponsored listings and no résumé harvesting.',
  },
  {
    question: 'Where do the job listings come from?',
    answer:
      'Listings come directly from companies’ public applicant tracking systems (ATS), such as Greenhouse, Lever, Ashby, Teamtailor and SuccessFactors. Every posting is normalized to one schema and deduplicated, so the same role never appears twice across boards.',
  },
  {
    question: 'How is freehire different from other job boards?',
    answer:
      'Unlike traditional job boards, freehire sources jobs directly from company career pages instead of paid listings. There are no sponsored posts, and because it is open source, anyone can add a new company or ATS source.',
  },
  {
    question: 'Can I use freehire from the command line or with AI agents?',
    answer:
      'Yes. freehire offers a CLI and an HTTP API, so a script or an AI agent can search, open and track jobs over the same interface — no browser needed. Create an API key and add --json for machine-readable output.',
  },
  {
    question: 'How do I get notified about new jobs?',
    answer:
      'Save a search — your stack, seniority, region and salary — and subscribe to it. When a matching job is added, freehire sends it to you on Telegram as a tidy digest, so the openings come to you.',
  },
  {
    question: 'Is freehire related to freehire.org?',
    answer:
      'No, the two are not affiliated. freehire.org is a platform where employers look for engineers, run by Freehire Inc., a nonprofit. freehire (freehire.me) is an open-source search engine for tech jobs, run by ILYA STRELOV TECNOLOGIA DA INFORMACAO LTDA in Florianópolis, Brazil.',
  },
];
