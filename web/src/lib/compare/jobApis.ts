// /compare/job-apis: freehire's job API beside five others. The same rules as the job
// search comparisons (#lib/compare): every claim about another company was read on
// CHECKED on a page it cites, a value nobody publishes is `unknown`, and freehire's own
// price and catalogue size come from the live plan matrix and catalogue snapshot.

import { money, numberSources, type Cell, type Footnotes, type OurText, type Source } from '../compare';
import type { FaqItem } from '../seo';
import type { PlansMatrix } from '../types';

export const JOB_APIS_SLUG = 'job-apis';

/** The day every claim about the other APIs was last read on its source. */
export const JOB_APIS_CHECKED = '2026-12-31';

export const API_ROWS = ['free', 'price', 'sources', 'fresh', 'display', 'link', 'agents'] as const;
export type ApiRow = (typeof API_ROWS)[number];

export const API_ROW_LABEL: Record<ApiRow, string> = {
  free: 'Free access',
  price: 'Paid from',
  sources: 'Where the jobs come from',
  fresh: 'How often it updates',
  display: 'Show jobs on your own site',
  link: 'Link to the original posting',
  agents: 'MCP server for AI agents',
};

export type JobApi = {
  id: string;
  name: string;
  cells: Record<ApiRow, Cell>;
  sources: Record<string, Source>;
};

const own = (title: string, url: string, note: string): Source => ({ title, url, note, firstParty: true });

const notFound = (...sources: string[]): Cell => ({ mark: 'unknown', text: 'Not found', sources });

export const JOB_APIS: JobApi[] = [
  {
    id: 'fantastic-jobs',
    name: 'Fantastic.jobs',
    cells: {
      free: { mark: 'paid', text: '14-day trial with 500 jobs, no card', sources: ['api'] },
      price: { text: '$45 a month for 5,000 jobs; $250 for 100,000', sources: ['api'] },
      sources: {
        text: '320,000+ career sites on 106 applicant-tracking systems, plus LinkedIn, Wellfound and Y Combinator',
        sources: ['api'],
      },
      fresh: { text: 'Hourly', sources: ['api'] },
      display: { mark: 'paid', text: 'Yes, on every plan; no reselling the raw data', sources: ['terms'] },
      link: { mark: 'paid', text: 'Yes', sources: ['terms'] },
      agents: { mark: 'paid', text: 'Through Apify, billed there', sources: ['apify'] },
    },
    sources: {
      api: own(
        'Fantastic.jobs API page',
        'https://fantastic.jobs/api',
        'Lists the trial, the monthly plans by job count, the sources and the hourly refresh.',
      ),
      terms: own(
        'Fantastic.jobs API terms',
        'https://developer.fantastic.jobs/terms',
        'Section 9 allows showing postings and their original links on a public job board, and forbids reselling the raw data.',
      ),
      apify: own(
        'Fantastic.jobs MCP server on Apify',
        'https://apify.com/fantastic-jobs/career-site-job-listing-api/api/mcp',
        'An MCP endpoint for its career-site jobs actor, priced on Apify rather than on the plans above.',
      ),
    },
  },
  {
    id: 'theirstack',
    name: 'TheirStack',
    cells: {
      free: { mark: 'free', text: '350 jobs a month to test with, no card', sources: ['pricing', 'terms'] },
      price: { text: '$19 a month for 1,500 credits; one job costs one credit', sources: ['pricing'] },
      sources: { text: '388,000 websites: career pages, job boards and ATS platforms', sources: ['api'] },
      fresh: { text: 'Sources checked as often as every 10 minutes', sources: ['api'] },
      display: { mark: 'paid', text: 'Yes, on a paid plan; free-plan data is for testing only', sources: ['terms'] },
      link: { text: "Yes; the employer's own page when the job comes from one", sources: ['api'] },
      agents: { mark: 'free', text: 'Yes', sources: ['pricing'] },
    },
    sources: {
      pricing: own(
        'TheirStack pricing page',
        'https://theirstack.com/en/pricing',
        'Lists the free monthly credits, the $19 plan, what a job costs and MCP access.',
      ),
      api: own(
        'TheirStack job posting API page',
        'https://theirstack.com/en/job-posting-api',
        'Describes the sources, how often they are checked and the original URL on career-page jobs.',
      ),
      terms: own(
        'TheirStack terms and conditions',
        'https://theirstack.com/en/docs/legal/terms-and-conditions',
        'Allows paying users to show job postings on open pages; data from the free plan may only be used to evaluate.',
      ),
    },
  },
  {
    id: 'techmap',
    name: 'Techmap',
    cells: {
      free: { mark: 'free', text: '1,000 job postings a month; more is billed', sources: ['pricing', 'api'] },
      price: { text: '$29 a month for 30,000 jobs, or $1 per 1,000 pay-per-use on AWS', sources: ['api'] },
      sources: {
        text: '350+ sources in 250 countries: career pages, job boards, aggregators and employment offices',
        sources: ['api'],
      },
      fresh: { text: 'Each source at least twice a day', sources: ['faq'] },
      display: { mark: 'free', text: 'Yes, on job portals; no reselling the raw postings', sources: ['faq'] },
      link: { text: 'Yes; can be limited to postings linked to the hiring company', sources: ['overview', 'faq'] },
      agents: { mark: 'free', text: 'Yes', sources: ['api'] },
    },
    sources: {
      pricing: own(
        'Techmap pricing page',
        'https://jobdatafeeds.com/pricing',
        'Lists the free 1,000 postings a month.',
      ),
      api: own(
        'Techmap job posting API page',
        'https://jobdatafeeds.com/job-api',
        'Describes the plans, overage billing, the sources, the countries and the MCP server.',
      ),
      overview: own(
        'Techmap job API overview',
        'https://jobdatafeeds.com/job-api-overview',
        'Lists the fields of a posting, among them the link where it was found.',
      ),
      faq: own(
        'Techmap FAQ',
        'https://jobdatafeeds.com/faq',
        'Says postings may be shown on job portals but not resold, how often sources are read and how to keep direct postings only.',
      ),
    },
  },
  {
    id: 'coresignal',
    name: 'Coresignal',
    cells: {
      free: { mark: 'paid', text: '7-day trial with 2,000 credits', sources: ['pricing'] },
      price: { text: '$49 a month for 2,500 credits; one job record costs one credit', sources: ['pricing'] },
      sources: { text: 'Job boards, company websites and ATS, merged into one record', sources: ['jobs'] },
      fresh: { text: 'Daily', sources: ['jobs'] },
      display: notFound('pricing', 'jobs'),
      link: { mark: 'paid', text: "Yes: the source page, and the employer's when known", sources: ['fields'] },
      agents: { mark: 'paid', text: 'Yes', sources: ['mcp'] },
    },
    sources: {
      pricing: own(
        'Coresignal pricing page',
        'https://coresignal.com/pricing/',
        'Lists the trial, the monthly credit plans and what a job record costs.',
      ),
      jobs: own(
        'Coresignal job postings data page',
        'https://coresignal.com/alternative-data/job-postings-data/',
        'Describes the sources, deduplication and daily delivery.',
      ),
      fields: own(
        'Coresignal jobs data dictionary',
        'https://docs.coresignal.com/jobs-data/data-dictionary',
        'Lists the URL of the job post in its source and the external company URL.',
      ),
      mcp: own(
        'Coresignal MCP documentation',
        'https://docs.coresignal.com/integrations/coresignal-mcp',
        'Describes the server that connects its company, employee and job data to AI tools.',
      ),
    },
  },
  {
    id: 'adzuna',
    name: 'Adzuna',
    cells: {
      free: { mark: 'free', text: 'A free key, meant for evaluating the API', sources: ['terms'] },
      price: { mark: 'unknown', text: 'Plans are shown only in your account', sources: ['terms'] },
      sources: { text: "Adzuna's database of job ads, per country", sources: ['overview'] },
      fresh: notFound('overview'),
      display: {
        mark: 'free',
        text: 'Yes on a free public site, with Adzuna branding; a licence for logins, paywalls or full descriptions',
        sources: ['terms'],
      },
      link: { mark: 'no', text: 'Listings carry links to Adzuna', sources: ['terms'] },
      agents: notFound('overview'),
    },
    sources: {
      overview: own(
        'Adzuna API overview',
        'https://developer.adzuna.com/overview',
        'Describes the search endpoints and the data returned.',
      ),
      terms: own(
        'Adzuna API terms of service',
        'https://developer.adzuna.com/docs/terms_of_service',
        'Says what the free key covers, when a commercial licence is needed and how listings must be labelled and linked.',
      ),
    },
  },
];

/** Free feeds of remote jobs only. Too narrow for the table, and often all a small
 *  project needs. */
export const REMOTE_FEEDS: Source[] = [
  own(
    'Jobicy jobs API page',
    'https://jobicy.com/jobs-rss-feed',
    'No key needed: remote jobs published in the last 7 days, with credit and a link back to Jobicy.',
  ),
  own(
    'Remotive API readme',
    'https://github.com/remotive-com/remote-jobs-api',
    'No key needed: remote jobs, delayed 24 hours, fetched at most about 4 times a day, with a link back and Remotive named; not to be sent on to Google Jobs or LinkedIn, or put behind a sign-up.',
  ),
];

export function apiFootnotes(api: JobApi): Footnotes {
  return numberSources(
    API_ROWS.map((row) => api.cells[row].sources),
    api.sources,
  );
}

/** freehire's live monthly price for the API and Data plans, in words. */
export type ApiPrices = { api: string | null; data: string | null };

export function apiPrices(plans: PlansMatrix | null): ApiPrices {
  const monthly = (tier: string): string | null => {
    const price = plans?.prices.find((p) => p.tier === tier && p.interval === 'month');
    return price ? money(price.amount_cents, price.currency) : null;
  };
  return { api: monthly('api'), data: monthly('data') };
}

export function freehireApiCells(prices: ApiPrices, t: OurText): Record<ApiRow, Cell> {
  return {
    free: {
      mark: 'free',
      text: 'No key or account: 300 requests a minute, personal and non-commercial use',
      href: '/docs/api',
    },
    price: {
      text: prices.api
        ? `${prices.api} a month, flat: not charged per job`
        : 'A flat monthly plan: see the pricing page',
      href: '/pricing',
    },
    sources: {
      text: `Jobs at ${t.companies} companies, read from ${t.atsPlatforms} applicant-tracking systems and other job sources`,
      href: '/sources',
    },
    fresh: { text: "On each source's own schedule; no fixed interval", href: '/status' },
    display: { mark: 'paid', text: 'Yes, on an API plan; no reselling the raw data', href: '/terms' },
    link: {
      mark: 'paid',
      text: 'Yes, from the /data endpoints on paid plans; other reads get a freehire redirect',
      href: '/docs/api',
    },
    agents: { mark: 'free', text: 'Yes, plus a CLI', href: '/mcp' },
  };
}

/** Where another API is the better choice. Said on the page, above the table's fine print. */
export const OTHERS_BETTER: { need: string; pick: string }[] = [
  { need: 'New jobs within the hour', pick: 'Fantastic.jobs' },
  { need: 'Jobs on your own free job site without paying', pick: 'Adzuna or Techmap' },
  { need: 'Which technologies a company uses, next to its jobs', pick: 'TheirStack' },
  { need: 'History back to 2020 as files', pick: 'Techmap or Coresignal' },
  { need: 'Employee and company data beside job postings', pick: 'Coresignal' },
  { need: 'Salary statistics by country and category', pick: 'Adzuna' },
  { need: 'Remote jobs only, free, with a link back', pick: 'Jobicy or Remotive' },
];

export function jobApisFaq(prices: ApiPrices, t: OurText): FaqItem[] {
  const plan = prices.api ? `the ${prices.api} a month API plan` : 'an API plan';
  return [
    {
      question: 'Is there a free job postings API for building a job board?',
      answer: `For a prototype, yes: freehire answers without a key, TheirStack gives 350 jobs a month and Techmap 1,000. Publishing is another matter: Adzuna allows a free public job site with its branding and links, Techmap's FAQ allows job portals, TheirStack needs a paid plan, freehire needs ${plan}, and Jobicy and Remotive ask for credit and a link back.`,
    },
    {
      question: 'Which APIs return jobs from company career sites?',
      answer: `freehire reads ${t.atsPlatforms} applicant-tracking systems besides other sources, Fantastic.jobs covers 106, and TheirStack, Techmap and Coresignal read career pages alongside job boards.`,
    },
    {
      question: 'Where can I get a live feed of software jobs with salaries?',
      answer:
        'Any of these APIs returns salary when the posting states it, and many postings do not. freehire filters by salary and publishes a change feed of opened and closed jobs; TheirStack can push new matches to a webhook.',
    },
    {
      question: 'How were these facts checked?',
      answer:
        "We read each company's own pricing, documentation and terms. Where a page did not say something, the table says Not found. If something is wrong or out of date, tell us through the support page and we will fix it.",
    },
  ];
}
