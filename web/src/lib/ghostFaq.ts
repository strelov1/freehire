// Ghost-jobs landing FAQ — the single source for both the visible section
// (GhostLandingView.svelte) and the FAQPage JSON-LD (routes/features/ghost-jobs).
// Google drops the rich result when the schema and the page disagree, so they share
// this array. Answers are written from the code (internal/ghost, internal/jobreality,
// internal/ghostreport), answer-first, and never claim more than the system observes.

import type { FaqItem } from './seo';

export const GHOST_FAQ: FaqItem[] = [
  {
    question: 'What is a ghost job?',
    answer:
      "A posting nobody is working to fill. It stays up to collect CVs, to suggest growth, or because nobody took it down. Studies put the share at 18–27% of listings. Greenhouse, which sees its customers' pipelines, reported 18–22% per quarter, and 70% of its employers had listed one.",
  },
  {
    question: 'Does freehire say a company is lying?',
    answer:
      'No. It sees how a posting behaves and what happened to applicants, never intent. The strongest verdict is that a posting may be inactive, shown with the facts behind it. You can check "open 240 days, found only on an aggregator".',
  },
  {
    question: 'How many signals does it take before I see anything?',
    answer:
      'Two. One signal alone is weak and shows nothing, since a hard senior role can stay open for months and our board coverage has gaps. You see how many fired out of how many were checked.',
  },
  {
    question: 'Why does it sometimes say "no data" instead of a verdict?',
    answer:
      'It tells you why the warning is not stronger. Two structural flags with no applicant data differ from several user reports, and empty rows show which you have.',
  },
  {
    question: 'Do you use my applications to flag jobs for other people?',
    answer:
      'Only as an anonymous count, with no notes, dates or identity. The count appears once at least two people have contributed, so it cannot point at one applicant. Below that, the response does not contain it.',
  },
  {
    question: 'An unanswered application means the job is fake, then?',
    answer:
      'No, so it takes two people and a second signal. Recruiters go quiet for ordinary reasons. Silence counts only if your mailbox is connected, so we would have seen a reply.',
  },
  {
    question: 'I applied and never heard back. How do I report it?',
    answer:
      'Open the job, choose Report and pick "No response". Enter when you applied, which separates real silence from impatience. You can withdraw the report if the employer answers.',
  },
  {
    question: 'Does a flagged job get hidden or pushed down?',
    answer:
      'Neither. It keeps its place in search and every list. The mark tells you before you spend an hour applying, and disappears when the posting closes.',
  },
];
