// Interview-buddies landing FAQ — the single source for both the visible section
// (BuddiesLandingView.svelte) and the FAQPage JSON-LD (routes/features/interview-buddies).
// Google requires the schema's answers to match the on-page text, so they share this.
// Every answer restates internal/engage/buddy/AGENTS.md and the interview-buddies spec;
// nothing here may promise more than those do.

import type { FaqItem } from './seo';

export const BUDDIES_FAQ: FaqItem[] = [
  {
    question: 'Will my employer or a recruiter see this?',
    answer:
      'Not as you. Only signed-in network members see buddy pages, not search engines or the public Talent Network catalogue. Anyone with an account can join, recruiters included, but everyone appears under a random handle, separate from your Talent Network handle and username.',
  },
  {
    question: 'Why would anyone help someone applying for the same job?',
    answer:
      "You rarely compete for the same seat. People apply to different openings, levels and timelines, and companies often hire more than one. Most sharing happens after your interview, when you have nothing to lose. You get others' notes on their loops in return. You choose who to talk to and what to share.",
  },
  {
    question: 'What exactly do other members see about me?',
    answer:
      'Your handle, role titles as you wrote them, category, seniority, skills and country. The feed shows the day you applied to a company and reached interview or offer. Never your name, email, other CV content, rejections, withdrawals or the offer you accepted. If a role title names your employer, edit it before joining.',
  },
  {
    question: 'Can I keep one application out of the feed?',
    answer: 'Yes. Each tracked application has a switch to hide it, and privately pasted postings never appear.',
  },
  {
    question: "What if someone messages me in a way I don't like?",
    answer:
      'Block them. The conversation ends for good and you disappear from each other across the network. You can also report it to our moderators. Declining an invitation is silent.',
  },
  {
    question: 'Does it cost anything?',
    answer: 'No. It is free for every signed-in account.',
  },
  {
    question: 'What happens if I leave?',
    answer:
      'You disappear from every list and feed, and your conversations close. If you return, you keep your handle and old conversations can reopen.',
  },
  {
    question: 'Will I know when someone writes to me?',
    answer:
      'Yes, by email (unless activity emails are off), Telegram if linked, and in the app. The notice never includes the message text.',
  },
];
