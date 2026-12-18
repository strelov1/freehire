// The per-platform pages under /sources: one for each applicant tracking system whose job
// boards people otherwise search by hand, one Google `site:` query per board host. Each page
// says what freehire reads from that platform and opens the search pinned to it
// (/jobs?source=<key>).
//
// No figure is written here (docs/agents/public-figures.md). The job and board counts and the
// time of the last read come from the platform's entry in the snapshot /sources renders, and
// every sentence that carries one has a wording for when it could not be read.
//
// The hosts are the ones freehire recognises as the platform's boards
// (internal/ingest/atsboard); `feed` names what its adapter reads (internal/ingest/sources).

import type { Pathname } from './pathname';
import type { FaqItem } from './seo';
import type { SourceEntry } from './types';

export type AtsPage = {
  /** The source key: the `source` search facet value and the page's slug. */
  source: string;
  /** The platform's name, spelled the way it spells it. */
  name: string;
  /** What one employer's listing on the platform is called, plural. */
  boards: string;
  /** One of them, with its article: "a Greenhouse job board", "an Ashby job board". */
  aBoard: string;
  /** The hosts its boards are published on, the ones a `site:` search names. */
  hosts: string[];
  /** How each board is read; completes "We read …". */
  feed: string;
  /** A limit of this platform alone, listed with the shared ones. */
  limit?: string;
  /** Where the 48-hour close misses postings on this platform; completes "closed after 48
   *  hours unseen, …". Its `limit` says what happens to them instead. */
  closeException?: string;
};

/** The platforms with a page, in the order the pages list each other. */
export const ATS_PAGES: AtsPage[] = [
  {
    source: 'greenhouse',
    name: 'Greenhouse',
    boards: 'job boards',
    aBoard: 'a Greenhouse job board',
    // boards.greenhouse.io now redirects to job-boards.greenhouse.io, and links to both are
    // around, so a site: search has to name the two.
    hosts: ['job-boards.greenhouse.io', 'boards.greenhouse.io'],
    feed: "each board through Greenhouse's public job board API",
  },
  {
    source: 'lever',
    name: 'Lever',
    boards: 'job boards',
    aBoard: 'a Lever job board',
    hosts: ['jobs.lever.co', 'jobs.eu.lever.co'],
    feed: "each board through Lever's public postings API",
  },
  {
    source: 'ashby',
    name: 'Ashby',
    boards: 'job boards',
    aBoard: 'an Ashby job board',
    hosts: ['jobs.ashbyhq.com'],
    feed: "each board through Ashby's public job posting API",
  },
  {
    source: 'workday',
    name: 'Workday',
    boards: 'career sites',
    aBoard: 'a Workday career site',
    hosts: ['myworkdayjobs.com'],
    feed: 'each career site through the job list its own pages load',
  },
  {
    source: 'workable',
    name: 'Workable',
    boards: 'job boards',
    aBoard: 'a Workable job board',
    hosts: ['apply.workable.com'],
    feed: "each board through Workable's public jobs feed",
  },
  {
    source: 'smartrecruiters',
    name: 'SmartRecruiters',
    boards: 'job boards',
    aBoard: 'a SmartRecruiters job board',
    hosts: ['jobs.smartrecruiters.com', 'careers.smartrecruiters.com'],
    feed: "each board through SmartRecruiters' public posting API",
    // SmartRecruiters answers an emptied board the way it answers a company it does not know,
    // so an empty listing is not taken as proof and closes nothing (emptyBoardListing,
    // internal/ingest/sources/AGENT-REFERENCE-CLOSING.md); search withholds the postings once
    // they go unseen for 14 days.
    limit:
      'When a company takes every posting off its board, those postings drop out of search after 14 days unseen instead of being closed after 48 hours.',
    closeException: 'unless the board is left empty',
  },
];

export function atsPage(source: string): AtsPage | undefined {
  return ATS_PAGES.find((ats) => ats.source === source);
}

/** A platform's pathname. Resolve it where it becomes a link. */
export function atsPagePath(source: string): Pathname {
  return `/sources/${source}`;
}

/** The figures a page states, from the platform's /sources entry. Null where the snapshot
 *  could not say; the copy words around a null instead of printing a zero, which would
 *  state that the platform has nothing. */
export type AtsFigures = {
  /** Open jobs as /jobs?source=<key> counts them, duplicates removed: the /sources figure. */
  jobs: number | null;
  /** Active boards in the catalogue that have been crawled. */
  boards: number | null;
  /** Of those, the boards paused after failed reads. */
  paused: number | null;
  /** When the job count was taken; null with the count, since it dates nothing without it. */
  countedAt: string | null;
  /** When one of the platform's boards was last read successfully. */
  lastRead: string | null;
};

export function atsFigures(entry: SourceEntry | null): AtsFigures {
  const jobs = entry?.jobs?.browsable ?? null;
  return {
    jobs,
    boards: entry?.health?.total_boards ?? null,
    paused: entry?.health?.cooled_boards ?? null,
    // The snapshot keeps its time when the search index could not be measured.
    countedAt: jobs == null ? null : (entry?.jobs?.measured_at ?? null),
    lastRead: entry?.health?.last_success ?? null,
  };
}

/** Grouped the en-US way on the server and in the browser alike, so hydration prints the
 *  same digits the crawler read. */
function count(n: number): string {
  return n.toLocaleString('en-US');
}

/** "9,429 Greenhouse job boards", or the platform's boards without a number. */
function boardsPhrase(ats: AtsPage, f: AtsFigures): string {
  return f.boards == null ? `${ats.name} ${ats.boards}` : `${count(f.boards)} ${ats.name} ${ats.boards}`;
}

/** The 48-hour close, with the platform's exception to it where it has one. */
function closedAfter48h(ats: AtsPage): string {
  return ats.closeException ? `closed after 48 hours unseen, ${ats.closeException}` : 'closed after 48 hours unseen';
}

/** The page's heading: the search in the words people use for it. */
export function atsHeading(ats: AtsPage, f: AtsFigures): string {
  const boards = f.boards == null ? `company ${ats.boards}` : `${count(f.boards)} company ${ats.boards}`;
  return `Search ${ats.name} jobs across ${boards}`;
}

/** The page's title: the heading without the board count, so the title stays put while the
 *  catalogue grows. */
export function atsTitle(ats: AtsPage): string {
  return atsHeading(ats, atsFigures(null));
}

/** The sentence the page opens with: how much one search covers. */
export function atsLead(ats: AtsPage, f: AtsFigures): string {
  const jobs = f.jobs == null ? 'Open jobs' : `${count(f.jobs)} open jobs`;
  return `${jobs} from ${boardsPhrase(ats, f)}, in one search with filters for role, seniority, location, remote work and salary.`;
}

export function atsDescription(ats: AtsPage, f: AtsFigures): string {
  return `${atsLead(ats, f)} Free, no account needed.`;
}

/** The call to action's label: the search the page is about. */
export function atsCta(ats: AtsPage, f: AtsFigures): string {
  return f.jobs ? `Search ${count(f.jobs)} ${ats.name} jobs` : `Search ${ats.name} jobs`;
}

/** The /jobs query string for the platform, narrowed by any further filters. */
export function atsQuery(ats: AtsPage, filters: Record<string, string> = {}): string {
  return new URLSearchParams({ source: ats.source, ...filters }).toString();
}

/** Starting points: the platform's search with one more filter. Each value is a filter the
 *  search reads, so the link opens it as a filter the reader can remove. */
export const ATS_STARTERS: { label: string; filters: Record<string, string> }[] = [
  { label: 'Remote', filters: { work_mode: 'remote' } },
  { label: 'Software engineering', filters: { category: 'software_engineering' } },
  { label: 'Data engineering', filters: { category: 'data_engineering' } },
  { label: 'Senior', filters: { seniority: 'senior' } },
  { label: 'Visa sponsorship', filters: { visa_sponsorship: 'true' } },
  { label: 'Added in the last 7 days', filters: { open_within_days: '7' } },
];

/** The keywords people type after `site:`, and the closest search here. */
export const SITE_EXAMPLE = {
  terms: '"software engineer" remote',
  filters: { q: 'software engineer', work_mode: 'remote' },
};

export function atsSteps(ats: AtsPage, f: AtsFigures): { title: string; body: string }[] {
  const listed = f.boards == null ? '' : `, ${count(f.boards)} of them today,`;
  return [
    {
      title: 'A catalogue of boards',
      body: `We keep a list of ${ats.name} ${ats.boards}${listed} and add new ones as we find them or as people send them in.`,
    },
    {
      title: 'Read at the source',
      body: `We read ${ats.feed}. Nothing comes from a search engine or a site that reposts jobs.`,
    },
    {
      title: 'Tagged and merged',
      body: 'Each posting is tagged with its role, seniority, location and skills. A job we find in more than one place is merged into one listing.',
    },
    {
      title: 'Kept current',
      body: `A posting that leaves its board is ${closedAfter48h(ats)}. Every job links to the original posting, where you apply.`,
    },
  ];
}

/** What one search here leaves out, said on the page rather than discovered by a reader. */
export function atsLimits(ats: AtsPage, f: AtsFigures): string[] {
  const read = f.boards == null ? `the ${ats.name} ${ats.boards} in our catalogue` : boardsPhrase(ats, f);
  const paused = f.paused
    ? `${count(f.paused)} of those ${ats.boards} ${f.paused === 1 ? 'is' : 'are'} paused after failed reads right now. `
    : '';
  return [
    `We read ${read}, not every company that uses ${ats.name}. A board we have not found yet is not in the search.`,
    `${paused}A board that keeps failing is paused and retried daily, and its jobs stay in search for up to 14 days without a successful read.`,
    ...(ats.limit ? [ats.limit] : []),
    'A posting that comes without a description stays out of search.',
  ];
}

/** The page's comparison with a Google `site:` search, row by row. The Google column says
 *  how a web search works in general; nothing in it is a measurement. */
export function atsSiteRows(ats: AtsPage, f: AtsFigures): { label: string; google: string; freehire: string }[] {
  return [
    {
      label: 'What it searches',
      google: `Pages under ${ats.hosts.join(' and ')} that Google has indexed, as they were when it last crawled them`,
      freehire: `${f.boards == null ? `The ${ats.name} ${ats.boards} in our catalogue` : boardsPhrase(ats, f)}, read directly`,
    },
    {
      label: 'Filters',
      google: 'Keywords and a date range',
      freehire: 'Role, seniority, skills, country and city, remote or hybrid, salary, visa sponsorship, company',
    },
    {
      label: 'Jobs taken down',
      google: 'Can stay in results until Google crawls the page again',
      freehire: ats.closeException
        ? `Closed after 48 hours unseen, ${ats.closeException}`
        : 'Closed after 48 hours unseen on the board',
    },
    {
      label: 'One job in two places',
      google: 'Each address is its own result',
      freehire: 'Merged into one listing when we match them',
    },
    {
      label: 'Several platforms at once',
      google: 'One site: term per host, joined with OR',
      freehire: 'Several platforms in one Source filter',
    },
    {
      label: 'New jobs',
      google: 'Google Alerts can watch a query',
      freehire: 'A saved search sends new matches by email, Telegram or push',
    },
  ];
}

/** The page's questions, visible and in its FAQPage data alike. `host` is this site's: the
 *  answers spell out addresses a reader can type. */
export function atsFaq(ats: AtsPage, f: AtsFigures, host: string): FaqItem[] {
  const other = ATS_PAGES.find((p) => p.source !== ats.source) ?? ats;
  const covered = f.boards == null ? `the ${ats.name} ${ats.boards} in its catalogue` : boardsPhrase(ats, f);
  const lastRead = f.lastRead ? ', and the top of this page says when it last read one' : '';
  return [
    {
      question: `How do I search all ${ats.name} ${ats.boards} at once?`,
      answer: `Use freehire's job search with ${ats.name} as the source: ${host}/jobs?source=${ats.source}. It covers ${covered} and filters by role, seniority, location, remote work and salary. Searching is free and needs no account.`,
    },
    {
      question: `How is this different from a site:${ats.hosts[0]} search on Google?`,
      answer: `Google returns the ${ats.name} pages it has indexed, as they were when it last crawled them. freehire reads the boards directly, closes jobs that leave their board, merges duplicates and adds filters for role, seniority, location and salary. Google can still find ${ats.aBoard} freehire has not added yet.`,
    },
    {
      question: `Does freehire include every company that uses ${ats.name}?`,
      answer: `No. It reads ${covered}. If a company is missing, paste a link to one of its jobs on your contributions page, and freehire adds the board and reads its openings.`,
    },
    {
      question: `How up to date are the ${ats.name} jobs?`,
      answer: `freehire reads ${ats.name} boards on a schedule${lastRead}. A job that leaves its board is ${closedAfter48h(ats)}, and a job its board has not shown for 14 days drops out of search.`,
    },
    {
      question: `Can I search ${ats.name} and ${other.name} jobs together?`,
      answer: `Yes. Pick both in the Source filter, or open ${host}/jobs?source=${ats.source},${other.source}. The filter takes several platforms at once.`,
    },
    {
      question: `Can I get alerts for new ${ats.name} jobs?`,
      answer:
        'Yes. Save the search and new matches arrive in a daily digest by email, Telegram or push; paid plans can send them sooner. Saved searches need a free account.',
    },
    {
      question: `Can I get ${ats.name} jobs as data?`,
      answer: `Yes. ${host}/api/v1/jobs/search?source=${ats.source} returns the same search as JSON and answers without a key. Plans for using it in a product are on ${host}/jobs-api.`,
    },
  ];
}
