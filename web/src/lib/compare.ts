// The comparison pages, /compare and /compare/<slug>: what freehire and five other job
// search tools offer, and where each claim about another company comes from.
//
// Every fact about another product is a snapshot taken on CHECKED from that company's own
// pages, or from a third party named in its `sources` when the company does not publish
// it. A value nobody publishes is marked `unknown` and worded as such; it is never
// guessed. freehire's own price, auto-apply allowance and catalogue size are NOT written
// here: they come from the live plan matrix and catalogue snapshot (`OurFacts`), so these
// pages can never quote a price checkout does not charge.
//
// Each rival's entry is its own module under compare/. When a rival changes its product,
// edit its entry, re-read every source it cites and move CHECKED. The tests hold each
// claim to a source.

import { CATALOG_FALLBACK, compactFigure } from './catalogFigures';
import { aiapply } from './compare/aiapply';
import { hiringCafe } from './compare/hiringCafe';
import { jobright } from './compare/jobright';
import { simpleapply } from './compare/simpleapply';
import { simplify } from './compare/simplify';
import { formatMinorUnits } from './money';
import type { Pathname } from './pathname';
import type { FaqItem } from './seo';
import type { CatalogScale, PlansMatrix } from './types';

/** The day every claim about the other products was last read on its source. */
export const CHECKED = '2026-12-15';

/** CHECKED as prose ("15 December 2026"), formatted in UTC so the server and the browser
 *  print the same day. */
export function checkedLabel(iso: string = CHECKED): string {
  return new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' }).format(
    new Date(`${iso}T00:00:00Z`),
  );
}

/** How a feature is available: without paying, on a paid plan, not at all, or not stated
 *  anywhere we could read. */
export type Mark = 'free' | 'paid' | 'no' | 'unknown';

export const MARKS: { mark: Mark; label: string; meaning: string }[] = [
  { mark: 'free', label: 'Free', meaning: 'available without paying' },
  { mark: 'paid', label: 'Paid', meaning: 'needs a paid plan' },
  { mark: 'no', label: 'No', meaning: 'not offered' },
  { mark: 'unknown', label: 'Not found', meaning: 'not stated on the pages we read' },
];

export const MARK_LABEL: Record<Mark, string> = Object.fromEntries(MARKS.map((m) => [m.mark, m.label])) as Record<
  Mark,
  string
>;

export const ROW_KEYS = [
  'price-shown',
  'cheapest',
  'free-plan',
  'jobs',
  'alerts',
  'tracker',
  'tailoring',
  'autofill',
  'auto-apply',
  'interview',
  'agents',
  'ghost',
  'open-source',
] as const;
export type RowKey = (typeof ROW_KEYS)[number];

export const ROW_LABEL: Record<RowKey, string> = {
  'price-shown': 'Price shown before sign-up',
  cheapest: 'Cheapest paid plan',
  'free-plan': 'Free plan',
  jobs: 'Where the jobs come from',
  alerts: 'Job alerts',
  tracker: 'Application tracker',
  tailoring: 'CV tailoring',
  autofill: 'Fills application forms',
  'auto-apply': 'Applies for you',
  interview: 'Interview help',
  agents: 'Works in ChatGPT and Claude',
  ghost: 'Fake and ghost listings',
  'open-source': 'Open source',
};

/** The rows the /compare hub shows for all six products at once; each comparison page
 *  shows every row. Filling a form and applying sit side by side because together they
 *  answer who presses Submit. */
export const HUB_ROWS: RowKey[] = [
  'price-shown',
  'cheapest',
  'free-plan',
  'jobs',
  'autofill',
  'auto-apply',
  'agents',
  'open-source',
];

/** One cell of a comparison table. `sources` are keys into the rival's `sources`;
 *  `href` links freehire's own cells to the page that explains them: a pathname on this
 *  site (resolved where it is rendered) or, for the code, its repository. */
export type Cell = { text: string; mark?: Mark; sources?: string[]; href?: Pathname | `https://${string}` };

/** A page a claim rests on. The site cites it by `title` alone and never links to it:
 *  these are other companies' pages, or pages about them. */
export type Source = {
  /** A name, not an address: "Jobright pricing page", not "jobright.ai/pricing". */
  title: string;
  /** Where to re-read the page when CHECKED moves. Not rendered. */
  url: string;
  /** What the page says that the comparison relies on, and when it said it. */
  note: string;
  /** The company's own page, as opposed to a review or a competitor's check. */
  firstParty: boolean;
};

type Interval = 'week' | 'month' | 'quarter' | 'year';
export type PricePoint = { interval: Interval; cents: number };

/** A plan whose cost over a search the cost table adds up. */
type CostLine = {
  label: string;
  prices: PricePoint[];
  /** A product with nothing to pay for. */
  free?: boolean;
  sources: string[];
};

/** freehire's figures as the copy uses them, every one already in words. */
export type OurText = {
  /** "Pro ($9 a month)", or "Pro" when the plans could not be read. */
  pro: string;
  /** "$3 a week or $9 a month", or "listed on its pricing page"; it reads after "is". */
  proPrices: string;
  /** "10 applications a day", "with no fixed daily cap" or "with a daily allowance"; it reads
   *  after a comma: "On Pro, 10 applications a day". */
  autoApply: string;
  /** "9.1M+" open jobs. */
  jobs: string;
  /** "1.1M+" companies. */
  companies: string;
  /** "188" applicant-tracking systems. */
  atsPlatforms: string;
};

export type Rival = {
  slug: string;
  name: string;
  /** One line for the hub's card. */
  summary: string;
  /** The page's meta description. */
  description: string;
  verdict: (t: OurText) => { short: string; rival: string; freehire: string };
  cells: Record<RowKey, Cell>;
  costs: CostLine[];
  /** Said under the cost table, typically why a line is missing. */
  costNote?: string;
  differences: (t: OurText) => { title: string; body: string }[];
  rivalBetter: { title: string; body: string }[];
  together: string;
  faq: (t: OurText) => FaqItem[];
  sources: Record<string, Source>;
};

/** The compared products, in the order the hub's table lists them. */
export const RIVALS: Rival[] = [hiringCafe, simplify, jobright, aiapply, simpleapply];

export function rivalBySlug(slug: string): Rival | undefined {
  return RIVALS.find((r) => r.slug === slug);
}

/** The hub's short version: which product fits which need, each linking to its page. */
export const HUB_PICKS: { need: string; pick: string; slug?: string }[] = [
  { need: "A free search over employers' own career pages", pick: 'Hiring Cafe or freehire', slug: 'hiring-cafe' },
  { need: 'Free form-filling in your browser', pick: "Simplify's Copilot", slug: 'simplify' },
  { need: 'A US job search with insider connections', pick: 'Jobright', slug: 'jobright' },
  { need: 'Help during a live interview', pick: "AIApply's Interview Buddy", slug: 'aiapply' },
  { need: 'An agent that applies on its own, in volume', pick: 'SimpleApply or AIApply', slug: 'simpleapply' },
  {
    need: 'A free search with alerts and ghost-job warnings, a public price and open code',
    pick: 'freehire',
  },
];

export function hubFaq(t: OurText): FaqItem[] {
  return [
    {
      question: 'Which job search tools show their price before you sign up?',
      answer:
        'Of these six, only freehire puts its paid plan on a public pricing page, and Hiring Cafe is free. Simplify, Jobright, AIApply and SimpleApply keep prices behind sign-up; the figures here come from their own blogs and comparison pages, or from the third parties we name.',
    },
    {
      question: 'What is the best free job search engine?',
      answer: `For a search over employers' own career pages, Hiring Cafe and freehire are both free. freehire lists jobs at ${t.companies} companies and adds Telegram and push alerts and ghost-job warnings; Hiring Cafe filters by the employer's funding and founding year and has a larger community.`,
    },
    {
      question: 'Which of these tools apply to jobs for you?',
      answer: `Five of them do: Simplify (Autopilot, on Simplify+), Jobright (its agent, on Turbo), AIApply (credits), SimpleApply (premium) and freehire (Pro, ${t.autoApply}). Hiring Cafe does not. They differ in who picks the jobs and what waits for your approval; each comparison page has the details.`,
    },
    {
      question: 'Which ones work with ChatGPT or Claude?',
      answer:
        'freehire and Hiring Cafe run MCP servers, and Simplify connects to ChatGPT, Claude and Codex with daily limits. We found no connector for Jobright, AIApply or SimpleApply.',
    },
    {
      question: 'How were these facts checked?',
      answer: `We read each company's own pages on ${checkedLabel()}. When a company does not publish something, usually a price, we say so and name the third party that reported it, with the date. If something is wrong or out of date, tell us through the support page and we will fix it.`,
    },
  ];
}

/** freehire's live figures, as the server load reads them. Null fields were not readable
 *  and are worded around, never shown as zero. */
export type OurFacts = {
  /** Pro prices on sale; empty when the plan matrix could not be read. */
  pro: PricePoint[];
  currency: string;
  /** Pro's daily auto-apply allowance; `unlimited` makes the number a fair-use guard. */
  autoApply: { limit: number; unlimited: boolean } | null;
  jobs: number | null;
  companies: number | null;
  atsPlatforms: number | null;
};

const INTERVALS: Interval[] = ['week', 'month', 'quarter', 'year'];

export function ourFacts(plans: PlansMatrix | null, scale: CatalogScale | null): OurFacts {
  const proPrices = plans?.prices.filter((p) => p.tier === 'pro') ?? [];
  // Every amount the copy quotes and the cost table adds up is in one currency, the first
  // price's. A price in another currency is left out rather than shown under a symbol
  // checkout would not charge in.
  const currency = proPrices[0]?.currency ?? 'usd';
  const sameCurrency = proPrices.filter((p) => p.currency === currency);
  // One price per interval, the first one sold, the way /pricing picks them.
  const pro = INTERVALS.flatMap((interval) => {
    const price = sameCurrency.find((p) => p.interval === interval);
    return price ? [{ interval, cents: price.amount_cents }] : [];
  });
  const autoApply = plans?.features.find((f) => f.feature === 'auto-apply')?.pro ?? null;
  return {
    pro,
    currency,
    autoApply: autoApply && (autoApply.unlimited || autoApply.limit > 0) ? autoApply : null,
    // Zero is "not measured", the same rule the landing page's stats strip follows.
    jobs: scale?.unique_open_jobs || null,
    // A degraded snapshot zeroes the figures that exist only in the database.
    companies: scale?.exact ? scale.companies : null,
    atsPlatforms: scale?.exact ? scale.ats_platforms : null,
  };
}

/** An amount in whole units when it has no cents ("$9"), with them when it does. */
export function money(cents: number, currency = 'usd'): string {
  return formatMinorUnits(cents, currency, 'en', { trimWhole: true });
}

const PER: Record<Interval, string> = {
  week: 'a week',
  month: 'a month',
  quarter: 'every three months',
  year: 'a year',
};

function autoApplyText(allowance: OurFacts['autoApply']): string {
  if (!allowance) return 'with a daily allowance';
  if (allowance.unlimited) return 'with no fixed daily cap';
  return `${allowance.limit} applications a day`;
}

export function ourText(o: OurFacts): OurText {
  const price = (interval: Interval) => o.pro.find((p) => p.interval === interval);
  const month = price('month');
  const week = price('week');
  const said = [week, month].filter((p): p is PricePoint => p !== undefined);
  return {
    pro: month ? `Pro (${money(month.cents, o.currency)} a month)` : 'Pro',
    proPrices:
      said.length > 0
        ? said.map((p) => `${money(p.cents, o.currency)} ${PER[p.interval]}`).join(' or ')
        : 'listed on its pricing page',
    autoApply: autoApplyText(o.autoApply),
    jobs: compactFigure(o.jobs, CATALOG_FALLBACK.jobs),
    companies: compactFigure(o.companies, CATALOG_FALLBACK.companies),
    atsPlatforms: o.atsPlatforms == null ? CATALOG_FALLBACK.atsPlatforms : String(o.atsPlatforms),
  };
}

/** freehire's own column. Its claims link to the page that explains each one; the price
 *  and the allowance come from the live plan matrix. */
export function freehireCells(o: OurFacts, t: OurText = ourText(o)): Record<RowKey, Cell> {
  const pricing = '/pricing';
  return {
    'price-shown': { text: 'Yes, on the pricing page', href: pricing },
    cheapest: { text: o.pro.length > 0 ? `Pro: ${t.proPrices}` : 'Pro: see the pricing page', href: pricing },
    'free-plan': {
      mark: 'free',
      text: 'Search, alerts, tracker, inbox, ghost-job warnings, agent access',
      href: pricing,
    },
    jobs: {
      text: `Jobs at ${t.companies} companies, read from ${t.atsPlatforms} applicant-tracking systems and other job sources`,
      href: '/sources',
    },
    alerts: {
      mark: 'free',
      text: 'Daily by email, Telegram or push; instant on Pro',
      href: '/features/notifications',
    },
    tracker: {
      mark: 'free',
      text: 'A board, plus an inbox that files employer replies',
      href: '/features/tracking',
    },
    tailoring: {
      mark: 'paid',
      text: 'On Pro; uses only facts from your own CV and profile',
      href: '/features/tailor',
    },
    autofill: {
      mark: 'free',
      text: 'Free Chrome and Firefox extension fills standard fields; its AI agent fills the rest on Pro; you press Submit',
      href: '/features/extension',
    },
    'auto-apply': {
      mark: 'paid',
      text: `On Pro, ${t.autoApply}: only jobs you queue; asks you when a required answer is missing`,
      // Background auto-apply is a Pro perk, described on the pricing page; the extension's
      // page is about filling forms, which stops before Submit.
      href: pricing,
    },
    interview: {
      mark: 'free',
      text: 'Free practice questions from the posting; AI interview practice on Pro',
      href: '/tools/interview-prep',
    },
    agents: { mark: 'free', text: 'MCP server for Claude, ChatGPT and others, plus a CLI', href: '/mcp' },
    ghost: {
      mark: 'free',
      text: 'Every posting checked; a warning, with the reasons, when one looks stale or reposted',
      href: '/features/ghost-jobs',
    },
    'open-source': { mark: 'free', text: 'Yes, MIT licence', href: 'https://github.com/strelov1/freehire' },
  };
}

/** The search lengths the cost table adds up, in weeks. */
export const COST_WEEKS = [4, 8, 12] as const;

const PERIOD_DAYS: Record<Interval, number> = { week: 7, month: 30, quarter: 90, year: 365 };

/** What keeping the cheapest plan for a search of `weeks` costs, renewing one billing
 *  period as often as the search needs it: a four-week search fits one month, twelve
 *  weeks fit one three-month term. Null when there is no price to add up. */
export function searchCost(prices: PricePoint[], weeks: number): number | null {
  if (prices.length === 0) return null;
  const days = weeks * 7;
  return Math.min(...prices.map((p) => Math.ceil(days / PERIOD_DAYS[p.interval]) * p.cents));
}

/** A rival's sources numbered in the order its table first cites them, so the footnote
 *  numbers rise down the page. A listed source nothing cites still gets a number rather
 *  than vanishing from the list (the tests keep that from happening). */
export function footnotes(rival: Rival): Footnotes {
  return numberSources(
    [...ROW_KEYS.map((key) => rival.cells[key].sources), ...rival.costs.map((line) => line.sources)],
    rival.sources,
  );
}

export type Footnotes = { numbers: Record<string, number>; list: { n: number; source: Source }[] };

/** Numbers sources in the order `cited` first names them, then any left over. */
export function numberSources(cited: (string[] | undefined)[], sources: Record<string, Source>): Footnotes {
  const order: string[] = [];
  for (const key of [...cited.flatMap((keys) => keys ?? []), ...Object.keys(sources)]) {
    if (key in sources && !order.includes(key)) order.push(key);
  }
  return {
    numbers: Object.fromEntries(order.map((key, i) => [key, i + 1])),
    list: order.flatMap((key, i) => {
      const source = sources[key];
      return source ? [{ n: i + 1, source }] : [];
    }),
  };
}

/** The JSON-LD trail and the visible breadcrumbs share these names. */
export const COMPARE_TITLE = 'Compare';

/** The hub's pathname, or one comparison page's. Resolve it where it becomes a link. */
export function comparePath(slug?: string): Pathname {
  return slug ? `/compare/${slug}` : '/compare';
}
