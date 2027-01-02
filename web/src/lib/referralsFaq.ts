// Referrals landing FAQ — the single source for both the visible section
// (ReferralsLandingView.svelte) and the FAQPage JSON-LD (routes/features/referrals).
// Google requires the schema's answers to match the on-page text, so they share
// this. Answers stay honest to what the product does (internal/referral).

import type { FaqItem } from './seo';

export const REFERRALS_FAQ: FaqItem[] = [
  {
    question: 'What does it cost?',
    answer: 'Nothing. Referrals are free.',
  },
  {
    question: 'Will the referrer see my name?',
    answer:
      'No. Referrers see only the CV, note and contact you attach. They reach out only if they take your request forward.',
  },
  {
    question: 'How do I know a referrer actually works there?',
    answer:
      'Referrers upload proof of employment. A moderator reviews it before the company shows as referral-available.',
  },
  {
    question: 'I work somewhere great. Can I help people in?',
    answer:
      'Yes. Offer to refer from your account and upload proof once. Approved requests for your company then reach you, and you stay anonymous.',
  },
];
