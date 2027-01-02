// CV-tailoring landing FAQ — the single source for both the visible section
// (TailorLandingView.svelte) and the FAQPage JSON-LD (routes/features/tailor).
// Google requires the schema's answers to match the on-page text, so they share
// this. Written around what stops a purchase, answer-first, and honest to what the
// product does (internal/candidate/cvedit, internal/candidate/experience).

import type { FaqItem } from './seo';

export const TAILOR_FAQ: FaqItem[] = [
  {
    question: 'Will a recruiter be able to tell an AI wrote it?',
    answer:
      "The words start as yours. The agent reorders and rephrases what you did in the vacancy's terms, one edit at a time. You can see, change or undo each edit.",
  },
  {
    question: "Can it put things on my CV that aren't true?",
    answer:
      "No. It first splits the job's requirements into what your history covers and what it doesn't. It brings the first forward and asks you about the rest. Anything a model inferred cannot enter a CV until you confirm it. The code enforces this, not a prompt.",
  },
  {
    question: 'What happens to my original CV?',
    answer: 'Nothing. Tailoring copies it into a new CV for one vacancy, so your base CV is never edited.',
  },
  {
    question: 'Will an ATS read the PDF?',
    answer:
      'Yes. The PDF is single-column real text, with no tables, side columns or text in images. Templates change the typography, never the content.',
  },
  {
    question: 'How much does it cost, and how do I cancel?',
    answer:
      'Tailoring is part of Pro, with cover letters, the AI assistant and auto-apply. Pro is billed monthly or yearly. Cancel any time from your plan page, and it stays on until the paid period ends. Email us within 14 days for a refund.',
  },
  {
    question: 'What happens to my data?',
    answer:
      'Your CV is used only for the features you run on it. The tailoring agent never receives its contact block (name, email, phone, links). The code is open source, so you can check this.',
  },
  {
    question: 'Can I drive it from my own agent or the terminal?',
    answer:
      'Yes. With one API key, the freehire CLI reads the analysis and CV, applies edits and renders the PDF. The same rules stop your agent from adding things you have not done.',
  },
];
