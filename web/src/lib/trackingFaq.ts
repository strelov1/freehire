// Application-tracking landing FAQ — the single source for both the visible section
// (TrackingLandingView.svelte) and the FAQPage JSON-LD (routes/features/tracking).
// Google requires the schema's answers to match the on-page text, so they share this.

import type { FaqItem } from './seo';

export const TRACKING_FAQ: FaqItem[] = [
  {
    question: 'How does a job end up on my board?',
    answer:
      'Save or apply to it from the job page, search or the browser extension. Nothing is added without one of those two.',
  },
  {
    question: 'What are the stages?',
    answer:
      'Preparing, Applied, Interview and Offer, the four board columns. Settled applications, accepted or not, move to Closed, off the active board.',
  },
  {
    question: 'Does it notice when an employer goes quiet?',
    answer: 'Yes. After a while without an answer, the card shows the days since last contact.',
  },
  {
    question: 'Can a reply move the card for me?',
    answer:
      'Yes. With mail connected to the freehire inbox, a recruiter reply is tagged, attached to its application and moves the card to the next stage. You step in only when it guesses wrong.',
  },
  {
    question: 'Is the board the only view?',
    answer: 'No. There is also a List, a Pipeline funnel and a Calendar for dated items such as interviews.',
  },
  {
    question: 'Can I track from the terminal?',
    answer:
      'Yes. With one API key, the freehire CLI updates the same board: `save` and `apply` add a job, `stage` moves it, and `note` adds a private note.',
  },
];
