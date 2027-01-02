// Recruiter-contacts landing FAQ: the single source for the visible section
// (RecruiterContactsLandingView.svelte) and the FAQPage JSON-LD (routes/features/recruiter-contacts),
// which Google requires to match the page. Honest to internal/api/handler/recruiter_contacts.go:
// a lookup with nothing found is not counted, and the data source is never named.

import type { FaqItem } from './seo';

export const RECRUITER_CONTACTS_FAQ: FaqItem[] = [
  {
    question: 'Where do the contacts come from?',
    answer:
      'Public professional sources: work addresses that company staff have used openly. We show only people with a recruiting or hiring title and deliverable-looking addresses, marked Verified or Likely.',
  },
  {
    question: 'What if nobody is found?',
    answer:
      'The lookup does not count toward your daily limit. Small companies often have no public recruiter address, so try their careers page or a referral.',
  },
  {
    question: 'Can I send the same email to all of them?',
    answer:
      'Please don’t. Write to one person about this job, in your own words. The draft button builds a starting point from your CV and the vacancy. Edit it and send from your own mail.',
  },
  {
    question: 'How many companies can I look up?',
    answer:
      'Pro includes a daily number of lookups, and your plan page shows how many are left. Reopening a looked-up job is free.',
  },
  {
    question: 'I recruit at a company and do not want to be listed.',
    answer: 'Email us from your work address. We will remove it and never show or send it again.',
  },
];
