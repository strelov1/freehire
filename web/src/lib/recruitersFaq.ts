// The visible FAQ and its FAQPage JSON-LD share these answers.

import type { FaqItem } from './seo';

export const RECRUITERS_FAQ: FaqItem[] = [
  {
    question: 'What does it cost to post a job?',
    answer: 'Nothing. Posting a tech vacancy and submitting an existing job link are free.',
  },
  {
    question: 'Do I need a company account?',
    answer:
      'To publish and manage vacancies, sign in and verify your company with a work email. Submitting a job link needs only a freehire account.',
  },
  {
    question: 'Can we keep using our current ATS?',
    answer:
      'Yes. Your vacancy can send candidates to your ATS or careers page. Or choose on-site applications to review them and email candidates in freehire.',
  },
  {
    question: 'What happens when I submit an existing job link?',
    answer: 'A moderator checks it before it appears. Follow the review under “My submissions” in your account.',
  },
  {
    question: 'Can freehire list our whole careers board?',
    answer:
      'Yes, if you use a supported ATS such as Greenhouse, Lever, Ashby or Workable. freehire crawls your board and closes roles you take down.',
  },
];
