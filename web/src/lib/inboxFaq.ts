// Inbox landing FAQ — the single source for both the visible section
// (InboxLandingView.svelte) and the FAQPage JSON-LD (routes/features/inbox).
// Google requires the schema's answers to match the on-page text, so they share
// this. Answers are written answer-first and stay honest to what the mail stack
// actually does (internal/mailclassify, internal/maillink).

import type { FaqItem } from './seo';

export const INBOX_FAQ: FaqItem[] = [
  {
    question: 'How does freehire get my job emails?',
    answer:
      'Claim a freehire address, then forward recruiter mail to it or apply with it. Or connect Gmail read-only, and freehire syncs job-related mail. Both feed one inbox.',
  },
  {
    question: 'Does freehire read all of my email?',
    answer:
      'No. The freehire address gets only what you forward or employers send to it. The Gmail connection is read-only and syncs mail from senders who write about your applications. You can disconnect Gmail or release the address at any time.',
  },
  {
    question: 'How does an email get attached to the right application?',
    answer:
      'By the mail thread, or the company name in the sender name or subject. A certain match is linked automatically. Otherwise you confirm a suggestion. The AI classifier can propose a match but never links one.',
  },
  {
    question: 'What statuses can an email be tagged with?',
    answer:
      'Acknowledgement, screening, interview invitation, assessment, offer, rejection, information request and unfinished application (started, never submitted). Anything else is marked "other".',
  },
  {
    question: 'What if an email is attached to the wrong application?',
    answer:
      'Unlink it from the message and pick the right one. For a job you never recorded, one action creates and links the application, dated by the email.',
  },
  {
    question: 'Will it move cards on my tracking board by itself?',
    answer:
      'Only forward, and only for a linked email it is confident about: applied, screening, responded, interview, offer. Applications marked rejected, accepted or withdrawn are never touched, and a rejection email never moves a card.',
  },
];
