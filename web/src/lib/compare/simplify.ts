import type { Rival } from '../compare';

// Each competitor publishes at most one of these pages, so they repeat in two entries.
export const SIMPLIFY_JOB_SEARCH_TOOLS = 'https://simplify.jobs/blog/best-ai-job-search-tools-2027';
export const SIMPLIFY_AUTO_APPLY_TOOLS = 'https://simplify.jobs/blog/best-ai-auto-apply-tools-2026';

export const simplify: Rival = {
  slug: 'simplify',
  name: 'Simplify',
  summary: 'A free autofill extension and tracker, with paid auto-apply (Autopilot).',
  description:
    'Simplify and freehire both index company career pages and both work in ChatGPT and Claude. Compare their prices, free plans, autofill, auto-apply and what each does better.',
  verdict: (t) => ({
    short: 'Simplify is the stronger free form-filler; freehire is the cheaper all-in-one search.',
    rival:
      'Pick Simplify if you want free autofill. Its Copilot extension fills forms on 100+ job sites at no cost, and Autopilot on Simplify+ sends up to 100 applications a week for jobs you pick.',
    freehire: `Pick freehire if you want the paid tools for less: ${t.pro}, against $39.99 a month for Simplify+. It also has alerts by Telegram and push, ghost-job warnings and open-source code. Its auto-apply takes only the jobs you queue and never guesses a required answer.`,
  }),
  cells: {
    'price-shown': { text: 'No, its Simplify+ page asks you to sign in', sources: ['plus'] },
    cheapest: { text: 'Simplify+: $19.99 a week, $39.99 a month', sources: ['pricing'] },
    'free-plan': { mark: 'free', text: 'Job search, matches, Copilot autofill, the tracker', sources: ['home'] },
    jobs: { text: 'Openings indexed from company career pages', sources: ['home'] },
    alerts: { mark: 'unknown', text: 'Recommendations from your preferences; channels not stated', sources: ['home'] },
    tracker: { mark: 'free', text: 'Yes; it adds jobs as you apply', sources: ['home'] },
    tailoring: { mark: 'paid', text: 'On Simplify+', sources: ['pricing'] },
    autofill: { mark: 'free', text: 'Copilot extension on 100+ job sites; you press Submit', sources: ['copilot'] },
    'auto-apply': {
      mark: 'paid',
      text: 'Autopilot on Simplify+: 100 credits a week, for jobs you pick, no review step',
      sources: ['autopilot', 'pricing'],
    },
    interview: { mark: 'no', text: 'No interview practice, by its own account', sources: ['pricing'] },
    agents: { mark: 'free', text: 'ChatGPT, Claude and Codex, free with daily limits', sources: ['pricing'] },
    ghost: { mark: 'unknown', text: 'Not found' },
    'open-source': { mark: 'no', text: 'No' },
  },
  costs: [
    {
      label: 'Simplify+',
      prices: [
        { interval: 'week', cents: 1999 },
        { interval: 'month', cents: 3999 },
        { interval: 'quarter', cents: 8999 },
      ],
      sources: ['pricing'],
    },
  ],
  differences: (t) => [
    {
      title: 'Who presses Submit',
      body: "Simplify's free Copilot fills the form and you submit it; Autopilot submits without a review step. freehire's extension also fills the form and stops before Submit, but for free it fills only standard fields such as name, email and phone; its AI agent, which fills the rest, is part of Pro. freehire's auto-apply submits only the jobs you queue, and only when it knows every required answer. Otherwise it asks you. A setting makes it wait for your approval on every application.",
    },
    {
      title: 'Price',
      body: `Simplify+ is $19.99 a week, $39.99 a month or $89.99 every three months. freehire Pro is ${t.proPrices}, and it includes CV tailoring, cover letters, the extension's AI agent that fills forms, and auto-apply.`,
    },
    {
      title: 'How many applications',
      body: `Autopilot comes with 100 credits a week. freehire's auto-apply works on Greenhouse, Lever, Ashby and other supported forms. It runs on Pro, ${t.autoApply}.`,
    },
    {
      title: 'Alerts and ghost jobs',
      body: 'freehire sends saved-search alerts by email, Telegram or push and marks postings that look like ghost jobs. Simplify recommends jobs from your preferences; we found neither alert channels nor ghost-job warnings on its pages.',
    },
  ],
  rivalBetter: [
    {
      title: 'Free autofill',
      body: "Copilot fills application forms on 100+ job sites without a paid plan. freehire's extension fills only standard fields such as name, email and phone for free; its AI agent, which fills the rest of the form, needs Pro.",
    },
    {
      title: 'More auto-apply volume',
      body: 'Simplify+ gives you 100 Autopilot credits a week, plus 5 more for each day you go through half of your matches.',
    },
    {
      title: 'A bigger, older product',
      body: 'Simplify says over 2 million job seekers use it and that they have sent 200 million applications with Copilot.',
    },
  ],
  together:
    "If you already use Simplify's free Copilot, freehire can find the jobs, keep alerts running and track the search while Copilot fills the forms. Both read company career pages, so the jobs overlap.",
  faq: (t) => [
    {
      question: 'Is Simplify free?',
      answer:
        "Partly. Job search, matches, the Copilot autofill extension and the tracker are free. AI tailoring, cover letters and Autopilot need Simplify+, at $19.99 a week, $39.99 a month or $89.99 every three months, by Simplify's own figures.",
    },
    {
      question: 'What is a cheaper alternative to Simplify+?',
      answer: `freehire Pro, which is ${t.proPrices}. It adds CV tailoring, cover letters, the extension's AI agent that fills forms, and auto-apply on supported forms, and freehire's search, alerts and tracker are free.`,
    },
    {
      question: 'Does Simplify Autopilot submit applications without asking?',
      answer:
        "Yes, for the jobs you send it. Simplify says Autopilot submits without a review step and keeps a copy of everything it sent. freehire's auto-apply also submits on its own, but only for jobs you queued and only when it knows every required answer. Otherwise it stops to ask, and a setting makes it wait for your approval every time.",
    },
    {
      question: 'Does Simplify work with LinkedIn Easy Apply?',
      answer:
        'Autopilot does not. Simplify says it does not apply through LinkedIn Easy Apply or Indeed, but Copilot can fill those forms for you to submit. freehire does not automate LinkedIn Easy Apply either.',
    },
  ],
  sources: {
    home: {
      title: 'Simplify homepage FAQ',
      url: 'https://simplify.jobs/',
      firstParty: true,
      note: 'Job search, matches, Copilot autofill and the tracker are free; openings are indexed from company career pages and recommended from your preferences.',
    },
    copilot: {
      title: 'Simplify Copilot',
      url: 'https://simplify.jobs/copilot',
      firstParty: true,
      note: 'Free autofill on 100+ job sites, including Workday, Greenhouse and Lever; you review and submit. Over 2 million candidates and 200 million applications.',
    },
    pricing: {
      title: 'Simplify: the best AI job search tools',
      url: SIMPLIFY_JOB_SEARCH_TOOLS,
      firstParty: true,
      note: 'Simplify+ is $19.99 a week, $39.99 a month or $89.99 every three months on the web, with 100 Autopilot credits a week and 5 more a day for reviewing matches; ChatGPT, Claude and Codex are free with daily limits; no interview practice.',
    },
    autopilot: {
      title: 'Simplify: the best AI auto apply tools',
      url: SIMPLIFY_AUTO_APPLY_TOOLS,
      firstParty: true,
      note: 'Autopilot applies on Workday, Greenhouse, Ashby, Workable, Recruitee and Rippling, for jobs you pick, without a review step; not on LinkedIn Easy Apply or Indeed.',
    },
    plus: {
      title: 'Simplify+ page',
      url: 'https://simplify.jobs/plus',
      firstParty: true,
      note: 'Sends a signed-out visitor to the sign-in page (15 December 2026).',
    },
  },
};
