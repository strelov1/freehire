import type { Rival } from '../compare';
import { SIMPLIFY_AUTO_APPLY_TOOLS } from './simplify';

export const aiapply: Rival = {
  slug: 'aiapply',
  name: 'AIApply',
  summary: 'An AI kit for resumes, cover letters and interviews, with auto-apply credits.',
  description:
    'AIApply and freehire both write tailored applications and both can apply for you. Compare their prices, what is free, auto-apply, interview help and what each does better.',
  verdict: (t) => ({
    short: 'AIApply is the bigger AI writing and interview kit; freehire starts from a free job search.',
    rival:
      'Pick AIApply if you want a live interview copilot and auto-apply credits that never expire. Its Interview Buddy suggests answers during Zoom, Meet and Teams calls, and its free plan writes cover letters and scans resumes.',
    freehire: `Pick freehire if you want the job search itself free, with ${t.jobs} jobs, alerts and a tracker, and one price for the AI: ${t.pro}. AIApply charges $29 a month for Pro and sells auto-apply separately. freehire applies only to jobs you queue and never guesses an answer only you can give.`,
  }),
  cells: {
    'price-shown': { text: 'No, its pricing link opens the homepage', sources: ['home'] },
    cheapest: {
      text: 'Pro: $29 a month, or $12 a month billed yearly; auto-apply credits cost extra',
      sources: ['vsTeal', 'home'],
    },
    'free-plan': { mark: 'free', text: 'Cover letters, the resume scanner, the job board', sources: ['vsTeal'] },
    jobs: { text: 'A job board in the app; sources not stated', sources: ['vsTeal'] },
    alerts: { mark: 'unknown', text: 'Not found' },
    tracker: { mark: 'paid', text: 'Basic tracking on the paid plan', sources: ['vsTeal'] },
    tailoring: { mark: 'paid', text: 'Resume builder and tailoring on Pro', sources: ['home'] },
    autofill: { mark: 'unknown', text: 'Not found' },
    'auto-apply': {
      mark: 'paid',
      text: 'Credits, one per application, that never expire; it finds, tailors and submits',
      sources: ['autoApply', 'home'],
    },
    interview: {
      mark: 'paid',
      text: 'Interview Buddy, a live copilot for Zoom, Meet and Teams; mock interviews',
      sources: ['vsTeal'],
    },
    agents: { mark: 'unknown', text: 'Not found' },
    ghost: { mark: 'unknown', text: 'Not found' },
    'open-source': { mark: 'no', text: 'No' },
  },
  costs: [
    {
      label: 'AIApply Pro',
      prices: [
        { interval: 'month', cents: 2900 },
        { interval: 'year', cents: 14400 },
      ],
      sources: ['vsTeal'],
    },
    {
      label: 'AIApply with auto-apply, 100 applications a month (reported)',
      prices: [{ interval: 'month', cents: 4900 }],
      sources: ['simplify'],
    },
  ],
  differences: (t) => [
    {
      title: 'What is free',
      body: `AIApply's free plan is for writing: cover letters, a resume scanner and its job board. freehire's free plan is for the search: ${t.jobs} jobs, saved-search alerts by email, Telegram or push, a tracker, an inbox for employer replies and ghost-job warnings. freehire keeps all AI writing on Pro.`,
    },
    {
      title: 'How auto-apply is paid for',
      body: `AIApply sells auto-apply as credits, one per application, that never expire; Simplify reported plans from $49 a month for 100 applications. freehire includes auto-apply in ${t.pro}, ${t.autoApply}.`,
    },
    {
      title: 'Who checks the application',
      body: 'AIApply says you can review drafts before it sends them. freehire sends an application on its own when it knows every required answer, and stops to ask you when it does not. A setting makes it wait for your approval on every application.',
    },
    {
      title: 'Interviews',
      body: 'AIApply has a live interview copilot; freehire does not. freehire offers free practice questions drawn from the posting, and AI interview practice on Pro.',
    },
  ],
  rivalBetter: [
    {
      title: 'Live interview help',
      body: 'Interview Buddy suggests answers on your screen during real Zoom, Meet and Teams interviews. freehire only helps you rehearse beforehand.',
    },
    {
      title: 'Free cover letters',
      body: "AIApply's free plan writes unlimited cover letters; on freehire they need Pro.",
    },
    {
      title: 'Credits that never expire',
      body: "You buy applications in packs, and they keep until you use them, with no daily cap. freehire's auto-apply has a daily allowance.",
    },
    {
      title: 'A student discount',
      body: 'AIApply gives 40% off with a verified student email.',
    },
  ],
  together: 'You can find and track jobs on freehire and keep AIApply for its live interview copilot.',
  faq: (t) => [
    {
      question: 'Is AIApply free?',
      answer:
        'Partly. Its free plan includes unlimited cover letters, a resume scanner and its job board. Pro costs $29 a month, or $12 a month billed yearly, and AIApply sells auto-apply credits separately. It does not show prices on a public pricing page.',
    },
    {
      question: 'How much does AIApply auto-apply cost?',
      answer:
        'AIApply sells it as credits, one per application, in packs such as 100 or 250, priced after you sign up. Simplify reported $49 a month for up to 100 applications on 23 November 2026.',
    },
    {
      question: 'What is a free alternative to AIApply?',
      answer: `For finding and tracking jobs, freehire is free. Search, alerts, the tracker and the inbox cost nothing. Its AI tools for tailoring, cover letters, autofill and auto-apply are in Pro, which is ${t.proPrices}.`,
    },
    {
      question: 'Does freehire have a live interview assistant like Interview Buddy?',
      answer:
        'No. freehire gives free practice questions drawn from the posting and AI interview practice on Pro, both before the interview.',
    },
  ],
  sources: {
    vsTeal: {
      title: 'AIApply vs Teal, by AIApply',
      url: 'https://aiapply.co/compare/aiapply-vs-teal',
      firstParty: true,
      note: 'Pro is $29 a month, or $12 a month billed yearly; the free plan has unlimited cover letters, the resume scanner and job board access; basic tracking on the paid plan; Interview Buddy listens to live calls and suggests answers; 40% off for students.',
    },
    home: {
      title: 'AIApply homepage FAQ',
      url: 'https://aiapply.co/',
      firstParty: true,
      note: 'The Premium subscription covers the resume builder, cover letters and interview tools; auto-apply credits are sold separately in packs, for example 100 or 250, and you can review drafts before they are sent. Its pricing link opens this page (15 December 2026).',
    },
    autoApply: {
      title: 'AIApply Auto Apply',
      url: 'https://aiapply.co/auto-apply',
      firstParty: true,
      note: 'Each credit is one application; credits never expire.',
    },
    simplify: {
      title: 'Simplify: the best AI auto apply tools',
      url: SIMPLIFY_AUTO_APPLY_TOOLS,
      firstParty: false,
      note: "On 23 November 2026 AIApply's plans were $49 a month for up to 100 applications, $99 a month for 250 and $199 every three months for 750, and it asked for a plan before showing jobs. Simplify makes a competing product.",
    },
  },
};
