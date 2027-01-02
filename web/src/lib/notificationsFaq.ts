// Notifications landing FAQ — the single source for both the visible section
// (NotificationsLandingView.svelte) and the FAQPage JSON-LD (routes/features/notifications).
// Google requires the schema's answers to match the on-page text, so they share this.

import type { FaqItem } from './seo';

export const NOTIFICATIONS_FAQ: FaqItem[] = [
  {
    question: 'How fast does a job alert arrive?',
    answer:
      'Free accounts get one daily digest at a time you set. Pro can also choose Instant, sent on the next match run (every few minutes, outside quiet hours), or a batch every 1 to 23 hours. Alerts go to email, Telegram or push.',
  },
  {
    question: 'What besides new jobs sends a notification?',
    answer:
      "Your tracking board. It nudges you about a saved job after 3 days without applying, a stalled application after 21, 18, 15, 12 or 5 days of silence depending on stage, and an interview as soon as it's scheduled.",
  },
  {
    question: 'Can I go quiet for part of the day?',
    answer:
      'Yes. During quiet hours, reminders, nudges and faster-than-daily alerts wait. The daily digest still arrives at your chosen time.',
  },
  {
    question: 'Which channels are supported?',
    answer: 'Email, Telegram and push to the freehire mobile app, in any combination.',
  },
  {
    question: 'Where do I change any of this?',
    answer: 'On one settings page: channels, alert frequency and quiet hours.',
  },
];
