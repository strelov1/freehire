import type { Rival } from '../compare';
import { SIMPLIFY_JOB_SEARCH_TOOLS } from './simplify';

export const jobright: Rival = {
  slug: 'jobright',
  name: 'Jobright',
  summary: 'AI job matching for the US, with insider connections and an agent on its paid plan.',
  description:
    'Jobright and freehire both match jobs to your CV and both can apply for you. Compare their prices, coverage outside the US, alerts, auto-apply and what each does better.',
  verdict: (t) => ({
    short: 'Jobright is built for the US job market. freehire works for a search in any country.',
    rival:
      'Pick Jobright if you are job hunting in the United States. It scores jobs against your resume, suggests alumni and hiring managers to contact and filters for H1B sponsors. Its paid Turbo plan runs an agent that applies for you.',
    freehire: `Pick freehire if you search outside the US or want the price up front: ${t.pro}, shown before you sign up, against Turbo's reported $39.99 a month. You also get alerts by Telegram and push, ghost-job warnings, and an open-source tool your AI assistant can use over MCP.`,
  }),
  cells: {
    'price-shown': { text: 'No, its pricing page returns 404', sources: ['pricing404'] },
    cheapest: { text: 'Turbo: $17.99 a week, $39.99 a month, as reported', sources: ['simplify'] },
    'free-plan': {
      mark: 'free',
      text: 'Every feature, some with daily limits (4 autofills and 2 tailored resumes a day, reported)',
      sources: ['home', 'simplify'],
    },
    jobs: { text: '8,000,000+ jobs from company career sites and job platforms; mainly the US', sources: ['home'] },
    alerts: { mark: 'free', text: '"Early alerts" on matches; channels not stated', sources: ['home'] },
    tracker: { mark: 'unknown', text: 'Not found' },
    tailoring: { mark: 'free', text: 'Free with a daily limit; unlimited on Turbo', sources: ['home'] },
    autofill: { mark: 'free', text: 'Extension, free with a daily limit', sources: ['home', 'simplify'] },
    'auto-apply': {
      mark: 'paid',
      text: 'AI Agent on Turbo, as reported; access varies by plan',
      sources: ['compare', 'simplify'],
    },
    interview: { mark: 'free', text: 'Orion, an AI career copilot, helps you prepare', sources: ['home'] },
    agents: { mark: 'unknown', text: 'Not found' },
    ghost: { mark: 'free', text: 'Says it screens out fake listings', sources: ['home'] },
    'open-source': { mark: 'no', text: 'No' },
  },
  costs: [
    {
      label: 'Jobright Turbo (reported)',
      prices: [
        { interval: 'week', cents: 1799 },
        { interval: 'month', cents: 3999 },
        { interval: 'quarter', cents: 8999 },
      ],
      sources: ['simplify'],
    },
  ],
  differences: (t) => [
    {
      title: 'Where you are looking',
      body: 'Jobright says its service is mainly for the United States, with H1B and remote filters. freehire indexes employers worldwide and filters by country, region and remote policy.',
    },
    {
      title: 'A price you can see',
      body: `Jobright has no public pricing page; Simplify reported Turbo at $17.99 a week or $39.99 a month. freehire shows its prices before you sign up. Pro is ${t.proPrices}.`,
    },
    {
      title: 'Who applies',
      body: "Jobright's agent applies on its Turbo plan. freehire's auto-apply, on Pro, takes only the jobs you queue, waits for you to approve the tailored CV, and asks you instead of guessing when a required answer is missing.",
    },
    {
      title: 'Your AI assistant',
      body: "Claude, ChatGPT and other agents can use freehire's search and tracker over MCP for free. We found no such connector on Jobright's pages.",
    },
  ],
  rivalBetter: [
    {
      title: 'Insider connections',
      body: 'Jobright suggests alumni and hiring managers to reach out to at each company. freehire shows recruiter contacts on Pro, but not your alumni network.',
    },
    {
      title: 'Built for US job seekers',
      body: 'Jobright has H1B sponsor filters and a US-focused catalogue that it puts at 8,000,000+ jobs.',
    },
    {
      title: 'More free AI',
      body: "Jobright's free plan includes some autofill and resume tailoring every day; freehire keeps all of its AI on Pro.",
    },
  ],
  together:
    'If you are in the US, use Jobright for its matches and connections and freehire for alerts, ghost-job warnings and the tracker. Elsewhere freehire is the better fit, since Jobright says it mainly serves the United States.',
  faq: (t) => [
    {
      question: 'Is Jobright free?',
      answer:
        'Its free plan covers every feature with daily limits. Simplify reported 4 autofills and 2 tailored resumes a day in November 2026. Unlimited use needs Turbo, which Simplify saw at $17.99 a week, $39.99 a month or $89.99 every three months. Jobright publishes no prices on a public page.',
    },
    {
      question: 'Does Jobright work outside the US?',
      answer:
        'Jobright says its primary service is currently within the United States, with H1B and remote job options. freehire indexes employers worldwide and filters by country and region.',
    },
    {
      question: 'What is a Jobright alternative with a visible price?',
      answer: `freehire shows its price before you sign up. Its search, alerts and tracker are free, and Pro is ${t.proPrices}, with CV tailoring, cover letters, form autofill and auto-apply.`,
    },
    {
      question: 'Does Jobright apply to jobs for me?',
      answer:
        "On its paid Turbo plan, Jobright's AI Agent can; Jobright says access varies by plan. freehire Pro applies on supported forms for jobs you queue, after you approve the tailored CV.",
    },
  ],
  sources: {
    home: {
      title: 'Jobright homepage and FAQ',
      url: 'https://jobright.ai/',
      firstParty: true,
      note: '8,000,000+ jobs and 400,000+ new today; listings from the career sites of hundreds of thousands of companies plus major job platforms; service mainly in the United States; every feature free, some with daily limits, and a paid option for unlimited use; says it removes fake listings.',
    },
    pricing404: {
      title: 'Jobright pricing page',
      url: 'https://jobright.ai/pricing',
      firstParty: true,
      note: 'Returns 404 Not Found (15 December 2026).',
    },
    compare: {
      title: 'Jobright vs Simplify, by Jobright',
      url: 'https://jobright.ai/compare/simplify',
      firstParty: true,
      note: 'Autofill and Agent tools; access varies by plan.',
    },
    simplify: {
      title: 'Simplify: the best AI job search tools',
      url: SIMPLIFY_JOB_SEARCH_TOOLS,
      firstParty: false,
      note: 'Checked in November 2026: Turbo, shown in the app, costs $17.99 a week, $39.99 a month or $89.99 every three months, and its AI Agent applies for you; the free plan has 4 autofills and 2 custom resumes a day. Simplify makes a competing product.',
    },
  },
};
