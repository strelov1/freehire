import type { Rival } from '../compare';

export const simpleapply: Rival = {
  slug: 'simpleapply',
  name: 'SimpleApply',
  summary: 'A done-for-you AI agent that applies across 20+ application systems.',
  description:
    'SimpleApply and freehire can both apply to jobs for you. Compare cost, control and the application systems they cover.',
  verdict: (t) => ({
    short: "SimpleApply's agent picks jobs and applies to them; freehire applies only to the jobs you pick.",
    rival:
      'Pick SimpleApply if you want an agent to find jobs and apply across Workday, Greenhouse, Lever, iCIMS, Ashby and 20+ other systems, with a human resume review and a strictly conditional money-back guarantee.',
    freehire: `Pick freehire if you want to see the price before sign-up and choose every job yourself. ${t.pro} is on the pricing page, while SimpleApply publishes no prices. Search, alerts and tracker need no subscription.`,
  }),
  cells: {
    'price-shown': { text: 'No, its pricing page returns 404', sources: ['pricing404'] },
    cheapest: { text: 'Not published; about $50 a month, as reported', sources: ['applyall'] },
    'free-plan': { mark: 'unknown', text: 'Not stated' },
    jobs: { text: 'Its AI finds matches for you; sources not stated', sources: ['home'] },
    alerts: { mark: 'unknown', text: 'Not found' },
    tracker: { mark: 'unknown', text: 'Yes; plan not stated', sources: ['home'] },
    tailoring: {
      mark: 'paid',
      text: 'Resume optimisation, and a human resume review on premium',
      sources: ['vsSimplify', 'refund'],
    },
    autofill: { mark: 'unknown', text: 'Not found' },
    'auto-apply': {
      mark: 'paid',
      text: 'On Workday, iCIMS and 20+ other systems; it can apply on its own once you enable it',
      sources: ['ats', 'home', 'refund'],
    },
    interview: { mark: 'unknown', text: 'Not found' },
    agents: { mark: 'unknown', text: 'Not found' },
    ghost: { mark: 'unknown', text: 'Not found' },
    'open-source': { mark: 'no', text: 'No' },
  },
  costs: [],
  costNote:
    'SimpleApply publishes no prices, so we cannot add up its cost. ApplyAll reported about $50 a month in August 2026.',
  differences: (t) => [
    {
      title: 'How much it decides for you',
      body: "SimpleApply's agent can find matches and apply on its own once enabled. freehire applies only to jobs you queue and asks when a required answer is missing. A setting makes it wait for your approval every time.",
    },
    {
      title: 'Where it can apply',
      body: `SimpleApply lists Workday, Greenhouse, Lever, iCIMS, Ashby and 20+ other systems. freehire's auto-apply covers fewer: Greenhouse, Lever, Ashby and a few more. It runs on Pro, ${t.autoApply}.`,
    },
    {
      title: 'Price',
      body: `SimpleApply publishes no price. ApplyAll reported about $50 a month. freehire Pro is ${t.proPrices}. Search, alerts and tracker are free.`,
    },
    {
      title: 'Guarantees',
      body: 'SimpleApply refunds you if you meet its conditions and get no interview request in the first 30 days. freehire does not guarantee interviews.',
    },
  ],
  rivalBetter: [
    {
      title: 'More application systems',
      body: "SimpleApply covers Workday and iCIMS. freehire's auto-apply does not.",
    },
    {
      title: 'People in the loop',
      body: 'Its premium plan includes a human resume review and a job-search feedback meeting.',
    },
    {
      title: 'A guarantee',
      body: 'SimpleApply refunds you if you meet its conditions and get no interview request in your first month.',
    },
  ],
  together: "Use SimpleApply's agent for volume. Use freehire, with alerts and a tracker, for jobs you pick yourself.",
  faq: (t) => [
    {
      question: 'How much does SimpleApply cost?',
      answer: `SimpleApply publishes no prices, and its pricing page shows a 404. ApplyAll, which discloses a commercial relationship with SimpleApply, reported about $50 a month in August 2026. freehire Pro is ${t.proPrices}, shown before sign-up.`,
    },
    {
      question: 'Does SimpleApply give refunds?',
      answer:
        'Generally not, but there is a money-back guarantee. To qualify, you need a resume review and a feedback meeting booked within 10 days, Auto Apply on for the whole first month (or your first 300 applications on credits) and no interview request in that time.',
    },
    {
      question: 'Which application systems does SimpleApply cover?',
      answer:
        "It lists Workday, Greenhouse, Lever, iCIMS, Ashby and 20+ other systems. freehire's auto-apply covers Greenhouse, Lever, Ashby and a few more.",
    },
    {
      question: 'Can SimpleApply apply without me choosing each job?',
      answer:
        'Yes. Its agent finds matches and applies automatically once enabled. freehire never applies to a job you did not queue.',
    },
  ],
  sources: {
    home: {
      title: 'SimpleApply homepage',
      url: 'https://simpleapply.ai/',
      firstParty: true,
      note: 'Its AI finds job matches and can apply automatically once enabled; you track the applications; no prices.',
    },
    pricing404: {
      title: 'SimpleApply pricing page',
      url: 'https://simpleapply.ai/pricing',
      firstParty: true,
      note: 'Shows "404 Page Not Found" (15 December 2026).',
    },
    ats: {
      title: 'SimpleApply: personal AI agent vs auto apply vs job board',
      url: 'https://simpleapply.ai/blog/personal-ai-agent-vs-auto-apply-vs-job-board',
      firstParty: true,
      note: 'Applies on Workday, Greenhouse, Lever, iCIMS, Ashby and 20+ other application systems.',
    },
    vsSimplify: {
      title: 'Simple Apply vs Simplify, by SimpleApply',
      url: 'https://simpleapply.ai/blog/simple-apply-vs-simplify',
      firstParty: true,
      note: 'ATS-friendly resume optimisation, an ATS resume checker and human resume reviews.',
    },
    refund: {
      title: 'SimpleApply refund policy',
      url: 'https://simpleapply.ai/refund-policy',
      firstParty: true,
      note: 'No refunds in general. The money-back guarantee needs a resume review and a booked feedback meeting within 10 days of going premium, Auto Apply on for the whole first 30 days (or the first 300 applications on credits), and no interview request in that time.',
    },
    applyall: {
      title: 'ApplyAll: the best auto-apply services',
      url: 'https://applyall.com/guides/best-auto-apply-services',
      firstParty: false,
      note: 'Reported about $50 a month in August 2026. ApplyAll discloses a commercial relationship with SimpleApply.',
    },
  },
};
