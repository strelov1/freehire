// How-it-works landing FAQ — the single source for both the visible section
// (HowItWorksLandingView.svelte) and the FAQPage JSON-LD (routes/how-it-works). Answers
// are written from docs/architecture.md and the root AGENTS.md.
import type { FaqItem } from './seo';

export const PIPELINE_FAQ: FaqItem[] = [
  {
    question: 'How fresh is a posting when I see it?',
    answer:
      'Each source has its own schedule, several times a day for most boards. A posting typically clears ingest, tagging and dedup the day it goes up.',
  },
  {
    question: 'Why do some postings have more detail than others?',
    answer: 'Detail depends on how much the source wrote. Enrichment reads the full text and invents nothing.',
  },
  {
    question: 'If a job is on three boards, which one do I see?',
    answer:
      "One listing. The employer's own ATS or careers page wins over an aggregator's copy, and the listing says where it is hosted.",
  },
  {
    question: 'Does deduplication ever merge two different jobs by mistake?',
    answer:
      'It clusters on role and company, not title text alone, so two openings with the same title at one company stay separate. Periodic re-clustering merges pairs that were wrongly split.',
  },
  {
    question: 'Can search show a job that was already deleted?',
    answer:
      'No. The index is rebuilt from the current catalogue and swapped in whole, never patched, so results match that rebuild.',
  },
];
