import type { Rival } from '../compare';

export const hiringCafe: Rival = {
  slug: 'hiring-cafe',
  name: 'Hiring Cafe',
  summary: "A free search over employers' career pages with company filters by funding, size and age.",
  description:
    "Hiring Cafe and freehire are free job search engines built on employers' career pages. Compare cost, job sources, alerts, auto-apply and AI agent access.",
  verdict: (t) => ({
    short: "Both search employers' own career pages for free. Choose by what you want after the search.",
    rival:
      "Pick Hiring Cafe if you only need search. It has no paid plan and filters by the employer's funding and founding year, which freehire does not.",
    freehire: `Pick freehire if you want Telegram, push and email alerts, ghost-job warnings, an inbox for employer replies and an optional ${t.pro} that tailors your CV and applies on supported forms. freehire lists jobs at ${t.companies} companies from ${t.atsPlatforms} applicant-tracking systems and other sources. Hiring Cafe's counter showed 115,829 companies.`,
  }),
  cells: {
    'price-shown': { text: 'Free; no paid plan for job seekers found', sources: ['resumeup', 'dreamwork'] },
    cheapest: { text: 'None, it is free', sources: ['resumeup'] },
    'free-plan': {
      mark: 'free',
      text: 'Everything: search, filters, saved searches, tracker, Talent Agent',
      sources: ['site', 'scoutify'],
    },
    jobs: { text: "Employers' career pages; 115,829 companies on its counter", sources: ['dreamwork'] },
    alerts: { mark: 'free', text: 'Daily email digest for saved searches', sources: ['scoutify'] },
    tracker: { mark: 'free', text: 'Save jobs and mark them applied', sources: ['resumeup'] },
    tailoring: { mark: 'unknown', text: 'Not found' },
    autofill: { mark: 'unknown', text: 'Not found' },
    'auto-apply': { mark: 'no', text: "No; you apply on the employer's site", sources: ['scoutify', 'mcp'] },
    interview: { mark: 'unknown', text: 'Not found' },
    agents: { mark: 'free', text: 'Yes, an MCP server for Claude and other clients', sources: ['mcp'] },
    ghost: { mark: 'free', text: 'Says it removes recruiting-agency and fake postings', sources: ['scoutify'] },
    'open-source': { mark: 'no', text: 'No' },
  },
  costs: [{ label: 'Hiring Cafe', prices: [], free: true, sources: ['resumeup'] }],
  differences: (t) => [
    {
      title: 'What happens after you find a job',
      body: `Hiring Cafe sends you to the employer's site and lets you mark the job applied. freehire does the same for free. For jobs you queue, its ${t.pro} can also tailor your CV and, on supported forms, fill in and submit the application.`,
    },
    {
      title: 'Alerts',
      body: 'Hiring Cafe emails a daily digest of saved searches. freehire sends a free daily digest by email, Telegram or push, and instant alerts on Pro.',
    },
    {
      title: 'Ghost jobs',
      body: "Hiring Cafe says it removes agency and fake postings. freehire keeps a posting and marks it a likely ghost job if it has been up for months, was reposted, is missing from the company's careers page or applicants heard nothing back. The warning lists the facts.",
    },
    {
      title: 'Open code and data',
      body: 'freehire is MIT-licensed open source. Anyone can read its catalogue for free through an API, an MCP server and a CLI. Hiring Cafe runs an MCP server too, but its code is not public.',
    },
  ],
  rivalBetter: [
    {
      title: 'Company filters',
      body: "Hiring Cafe filters jobs by the employer's funding, size and founding year, and by shift and travel. freehire's company directory filters by size and stage, but nothing on freehire filters by funding or founding year.",
    },
    {
      title: 'A bigger community',
      body: 'Hiring Cafe has an active subreddit, r/hiringcafe, and reviews point to its large following. freehire is younger and smaller.',
    },
    {
      title: 'Nothing to buy',
      body: 'Hiring Cafe has no paid plan for job seekers and never asks you to upgrade.',
    },
  ],
  together:
    "Explore companies with Hiring Cafe's filters. Use freehire for alerts and tracking. Both link to the employer's own application form.",
  faq: (t) => [
    {
      question: 'Is Hiring Cafe free?',
      answer: `Yes, for job seekers. Its homepage shows no price, and reviews from late 2026 found no paid tier. freehire's search, alerts and tracker are also free. Its ${t.pro} adds the AI tools.`,
    },
    {
      question: 'What is a good alternative to Hiring Cafe?',
      answer: `freehire is the closest. It also searches employers' career pages for free, with jobs at ${t.companies} companies, Telegram and push alerts, ghost-job warnings and open-source code.`,
    },
    {
      question: 'Does Hiring Cafe apply to jobs for me?',
      answer:
        "No. It links to the employer's application, and its Talent Agent only recommends jobs. freehire's Pro can fill in and submit applications on supported forms for jobs you queue.",
    },
    {
      question: 'Can I use Hiring Cafe from Claude or ChatGPT?',
      answer:
        "Yes. Hiring Cafe and freehire both publish an MCP server you can add to Claude, ChatGPT or another MCP client. Hiring Cafe's is read-only. freehire's can also track jobs, and apply for you on Pro.",
    },
  ],
  sources: {
    site: {
      title: 'Hiring Cafe homepage',
      url: 'https://hiringcafe.com/',
      firstParty: true,
      note: 'Read on 15 December 2026: search, a tracker, the Talent Agent and over twenty filters, including company stage and funding, size and founding year; no price anywhere on the page.',
    },
    mcp: {
      title: 'Hiring Cafe: Claude connector documentation',
      url: 'https://hiringcafe.com/documentation/hiringcafe-claude-connector',
      firstParty: true,
      note: 'An MCP server, offered as a Claude connector. Searching needs no account; every tool is read-only and cannot submit an application.',
    },
    scoutify: {
      title: 'Scoutify: HiringCafe review',
      url: 'https://scoutify.com/blog/hiringcafe-review/',
      firstParty: false,
      note: 'Updated 29 September 2026: free for job seekers; saved searches send a weekday daily email digest; the Talent Agent recommends jobs and does not apply; Hiring Cafe says it removes recruiting-agency and fake postings. Scoutify sells a competing product.',
    },
    dreamwork: {
      title: 'Dreamwork: Hiring Cafe review',
      url: 'https://www.dreamworkhq.com/blog/hiring-cafe-review',
      firstParty: false,
      note: 'Updated 20 November 2026: the homepage counter read 3,684,281 live jobs across 115,829 companies; free, with no premium tier.',
    },
    resumeup: {
      title: 'ResumeUp: HiringCafe review',
      url: 'https://resumeup.ai/blog/hiringcafe-review',
      firstParty: false,
      note: 'Prices checked 2 December 2026: free for job seekers, with a free tracker for saving jobs and marking applications. ResumeUp sells a competing product.',
    },
  },
};
