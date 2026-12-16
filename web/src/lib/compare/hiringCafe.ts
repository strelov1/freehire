import type { Rival } from '../compare';

export const hiringCafe: Rival = {
  slug: 'hiring-cafe',
  name: 'Hiring Cafe',
  summary: "A free search engine over employers' career pages that filters companies by funding, size and age.",
  description:
    "Hiring Cafe and freehire are both free job search engines built on employers' own career pages. Compare what each costs, where its jobs come from, its alerts, auto-apply and access from AI agents.",
  verdict: (t) => ({
    short: "Both are free search engines over employers' own career pages. Choose by what you want after the search.",
    rival:
      "Pick Hiring Cafe if search is all you need. It filters jobs by the employer's funding and founding year, which freehire does not, and it has no paid plan.",
    freehire: `Pick freehire if you want more after the search: alerts by Telegram and push as well as email, warnings on postings that look like ghost jobs, an inbox that files employer replies, and an optional ${t.pro} that tailors your CV and applies on supported forms. freehire lists jobs at ${t.companies} companies, read from ${t.atsPlatforms} applicant-tracking systems and other job sources. Hiring Cafe's counter showed 115,829 companies.`,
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
    tailoring: { mark: 'no', text: 'None found' },
    autofill: { mark: 'no', text: 'None found' },
    'auto-apply': { mark: 'no', text: "No; you apply on the employer's site", sources: ['scoutify', 'mcp'] },
    interview: { mark: 'no', text: 'None found' },
    agents: { mark: 'free', text: 'Yes, an MCP server for Claude and other clients', sources: ['mcp'] },
    ghost: { mark: 'free', text: 'Says it removes recruiting-agency and fake postings', sources: ['scoutify'] },
    'open-source': { mark: 'no', text: 'No' },
  },
  costs: [{ label: 'Hiring Cafe', prices: [], free: true, sources: ['resumeup'] }],
  differences: (t) => [
    {
      title: 'What happens after you find a job',
      body: `Hiring Cafe sends you to the employer's site and lets you mark the job applied. freehire does the same for free. Its ${t.pro} can also tailor your CV to the posting and, on supported forms, fill in and submit the application. It does that only for jobs you queue, with a CV you approved.`,
    },
    {
      title: 'Alerts',
      body: 'Hiring Cafe emails a daily digest of your saved searches. freehire sends a daily digest by email, Telegram or push for free, and instant alerts on Pro.',
    },
    {
      title: 'Ghost jobs',
      body: "Hiring Cafe says it removes agency and fake postings. freehire keeps the posting and marks it as a likely ghost job when it has been up for months, was reposted, is missing from the company's own careers page, or people who applied heard nothing back. The warning lists the facts behind it.",
    },
    {
      title: 'Open code and data',
      body: 'freehire is open source under the MIT licence, and anyone can read its catalogue for free through an API, an MCP server and a CLI. Hiring Cafe runs an MCP server too; its code is not public.',
    },
  ],
  rivalBetter: [
    {
      title: 'Company filters',
      body: "Hiring Cafe filters jobs by the employer's funding, size and founding year, and by shift and travel. freehire's company directory filters by size and stage, but nothing on freehire filters by funding or founding year.",
    },
    {
      title: 'A bigger community',
      body: 'Hiring Cafe has an active subreddit, r/hiringcafe, and the reviews we read point to its large following. freehire is younger and smaller.',
    },
    {
      title: 'Nothing to buy',
      body: 'Hiring Cafe has no paid plan for job seekers, so it never asks you to upgrade.',
    },
  ],
  together:
    "Use Hiring Cafe to explore companies with its filters, and freehire to keep alerts running and to track what you apply to. Both link to the employer's own application form, so it does not matter which one you apply from.",
  faq: (t) => [
    {
      question: 'Is Hiring Cafe free?',
      answer: `Yes, for job seekers. Its homepage shows no price, and reviews that checked its pricing in late 2026 found no paid tier. freehire's search, alerts and tracker are free as well; its ${t.pro} adds the AI tools.`,
    },
    {
      question: 'What is a good alternative to Hiring Cafe?',
      answer: `freehire is the closest. It is another free search engine built on employers' own career pages, with jobs at ${t.companies} companies, Telegram and push alerts, ghost-job warnings and open-source code. The search is free on both, so pick by the extras.`,
    },
    {
      question: 'Does Hiring Cafe apply to jobs for me?',
      answer:
        "No. It links to the employer's application, and its Talent Agent recommends jobs rather than applying to them. freehire's Pro can fill in and submit applications on supported forms for jobs you queue.",
    },
    {
      question: 'Can I use Hiring Cafe from Claude or ChatGPT?',
      answer:
        "Yes. Hiring Cafe and freehire both publish an MCP server for searching jobs, and you can add either one to Claude, ChatGPT or another MCP client. Hiring Cafe's server is read-only. freehire's can also track jobs and apply for you on Pro.",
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
