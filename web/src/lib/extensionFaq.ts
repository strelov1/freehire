// Browser-extension landing FAQ — the single source for both the visible section
// (ExtensionLandingView.svelte) and the FAQPage JSON-LD
// (routes/features/extension). Google drops the rich result when the two
// disagree, so they share this array.
//
// Answers are written answer-first and stay honest to what the extension does
// (see extension/AGENTS.md): the agent decides when to read, the filler engages
// only on a page that looks like a real application, and the walk down the form
// is the audit rather than something bolted on after it.

import type { FaqItem } from './seo';

export const EXTENSION_FAQ: FaqItem[] = [
  {
    question: 'Which browsers does it work in?',
    answer:
      'Chrome, Chromium browsers with its side panel, and Firefox, where it opens as the sidebar. Only Chrome can attach a tailored CV to the upload field, because Firefox has no `chrome.debugger`. Safari is not supported.',
  },
  {
    question: 'Do I need a freehire account?',
    answer:
      'Yes, and signing up is free. The match card scores against your CV, and Autofill answers from your profile.',
  },
  {
    question: 'Can it read pages I have not asked it about?',
    answer:
      'No. Nothing is read in the background. A page is read only when your question needs it, only while the side panel is open, and the conversation says so. The extension refuses any tab that is not http or https, checking the address before it touches the page.',
  },
  {
    question: 'Does it submit applications for me?',
    answer:
      'No. It fills the form and stops, and you press Submit. Autofill scrolls to each question and outlines it as the answer lands, so you can watch.',
  },
  {
    question: 'Which application forms does it handle?',
    answer:
      'It reads the form on the page instead of matching a list of vendors. Greenhouse, Lever, Workday, Ashby, iCIMS, SmartRecruiters, Recruitee and unknown career pages work. It handles custom dropdowns too.',
  },
  {
    question: 'Will it fill in a form that is not an application?',
    answer:
      'No. It fills only pages that look like a real application, for example with a CV upload, so newsletter boxes and job-alert signups stay empty. The question checklist can appear on other pages, but nothing is typed there.',
  },
  {
    question: 'Does it work on jobs that are not in the freehire catalogue?',
    answer:
      'Yes. Open the panel on any posting and the agent scores it against your profile. Saving the job and the full AI match analysis need a catalogue entry, so they are hidden for unknown pages.',
  },
  {
    question: 'Where does what it reads end up?',
    answer:
      'Only in your conversation on freehire. You can read it on the web and delete it. The panel then starts a fresh one.',
  },
  {
    question: 'What does it cost?',
    answer:
      'Installing is free. A free account gets the match card, saves jobs to your board and fills standard fields such as name, email and phone. Pro adds the AI agent, which reads the page, answers your questions and fills what else your profile can answer.',
  },
];
