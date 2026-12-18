import { describe, expect, it } from 'vitest';
import {
  ATS_PAGES,
  ATS_STARTERS,
  atsCta,
  atsFaq,
  atsFigures,
  atsHeading,
  atsLead,
  atsLimits,
  atsPage,
  atsPagePath,
  atsQuery,
  atsSiteRows,
  atsSteps,
  atsTitle,
  type AtsFigures,
  type AtsPage,
} from './atsPages';
import { CATEGORY_VALUES, SENIORITY_VALUES, WORK_MODE_VALUES } from './generated/contracts';
import { faqPageJsonLd } from './seo';
import type { SourceEntry } from './types';

const greenhouseEntry: SourceEntry = {
  source: 'greenhouse',
  kind: 'ats',
  adapter: true,
  jobs: { open: 238_214, browsable: 165_971, measured_at: '2026-12-17T19:30:45Z' },
  health: {
    status: 'operational',
    total_boards: 9_429,
    healthy_boards: 8_940,
    cooled_boards: 489,
    last_run: '2026-12-18T12:02:11Z',
    last_success: '2026-12-18T12:02:11Z',
    ingested_total: 228_566,
  },
};

function page(source: string): AtsPage {
  const found = atsPage(source);
  if (!found) throw new Error(`${source} has no page`);
  return found;
}

const greenhouse = page('greenhouse');
const measured = atsFigures(greenhouseEntry);
// Neither the snapshot nor the crawl record could be read.
const blind = atsFigures(null);

/** Every sentence a page prints from the copy, for checks over all of it. */
function allCopy(ats: AtsPage, f: AtsFigures): string {
  return [
    atsHeading(ats, f),
    atsLead(ats, f),
    atsCta(ats, f),
    ...atsSteps(ats, f).flatMap((s) => [s.title, s.body]),
    ...atsLimits(ats, f),
    ...atsSiteRows(ats, f).flatMap((r) => [r.label, r.google, r.freehire]),
    ...atsFaq(ats, f, 'freehire.me').flatMap((q) => [q.question, q.answer]),
  ].join('\n');
}

describe('ATS_PAGES', () => {
  it('gives each platform one page, at its source facet value', () => {
    expect(ATS_PAGES.map((p) => p.source)).toEqual([
      'greenhouse',
      'lever',
      'ashby',
      'workday',
      'workable',
      'smartrecruiters',
    ]);
    for (const ats of ATS_PAGES) {
      expect(atsPage(ats.source)).toBe(ats);
      expect(atsPagePath(ats.source)).toBe(`/sources/${ats.source}`);
      expect(ats.hosts.length).toBeGreaterThan(0);
    }
  });

  it('has no page for a source it does not cover', () => {
    expect(atsPage('adzuna')).toBeUndefined();
  });
});

describe('atsFigures', () => {
  it('reads the de-duplicated count, the boards and both times from the /sources entry', () => {
    expect(measured).toEqual({
      jobs: 165_971,
      boards: 9_429,
      paused: 489,
      countedAt: '2026-12-17T19:30:45Z',
      lastRead: '2026-12-18T12:02:11Z',
    });
  });

  it('keeps an unmeasured count null, never zero', () => {
    const unmeasured = atsFigures({
      ...greenhouseEntry,
      jobs: { open: 10, browsable: null, measured_at: '2026-12-17T19:30:45Z' },
    });
    expect(unmeasured.jobs).toBeNull();
    // The snapshot is dated, but there is no count on the page for the date to describe.
    expect(unmeasured.countedAt).toBeNull();
    expect(blind).toEqual({ jobs: null, boards: null, paused: null, countedAt: null, lastRead: null });
  });
});

describe('the copy', () => {
  it('opens with the counts, grouped the same way on the server and in the browser', () => {
    expect(atsHeading(greenhouse, measured)).toBe('Search Greenhouse jobs across 9,429 company job boards');
    expect(atsLead(greenhouse, measured)).toBe(
      '165,971 open jobs from 9,429 Greenhouse job boards, in one search with filters for role, seniority, location, remote work and salary.',
    );
    expect(atsCta(greenhouse, measured)).toBe('Search 165,971 Greenhouse jobs');
    expect(atsLimits(greenhouse, measured)[1]).toMatch(/^489 of those job boards are paused/);
    expect(atsLimits(greenhouse, { ...measured, paused: 1 })[1]).toMatch(/^1 of those job boards is paused/);
  });

  it('keeps the board count out of the title, so the title stays put as boards are added', () => {
    expect(atsTitle(greenhouse)).toBe('Search Greenhouse jobs across company job boards');
    expect(atsTitle(page('workday'))).toBe('Search Workday jobs across company career sites');
    for (const ats of ATS_PAGES) expect(atsTitle(ats)).not.toMatch(/\d/);
  });

  it('words around a figure it could not read instead of printing it', () => {
    expect(atsHeading(greenhouse, blind)).toBe('Search Greenhouse jobs across company job boards');
    expect(atsCta(greenhouse, blind)).toBe('Search Greenhouse jobs');
    for (const ats of ATS_PAGES) {
      expect(allCopy(ats, blind)).not.toMatch(/\b0\b|null|undefined|NaN/);
    }
  });

  it('puts the article the name needs before one board', () => {
    for (const ats of ATS_PAGES) {
      expect(ats.aBoard).toMatch(new RegExp(`^an? ${ats.name} ${ats.boards.slice(0, -1)}$`));
      expect(ats.aBoard.startsWith('an ')).toBe(/^[AEIOU]/.test(ats.name));
    }
  });

  it('adds a limit only the platform has to its own page', () => {
    const emptied = (ats: AtsPage) => atsLimits(ats, measured).some((l) => l.includes('every posting off its board'));
    expect(emptied(page('smartrecruiters'))).toBe(true);
    expect(ATS_PAGES.filter(emptied).map((ats) => ats.source)).toEqual(['smartrecruiters']);
  });

  it('qualifies every 48-hour close on the platform whose emptied boards stay open', () => {
    expect(ATS_PAGES.filter((ats) => ats.closeException).map((ats) => ats.source)).toEqual(['smartrecruiters']);
    const sr = page('smartrecruiters');
    // The step, the comparison row and the FAQ answer; the limit says what happens instead.
    const claims = allCopy(sr, measured)
      .split('\n')
      .filter((line) => line.includes('48 hours') && line !== sr.limit);
    expect(claims).toHaveLength(3);
    for (const claim of claims) expect(claim).toContain('48 hours unseen, unless the board is left empty');
  });

  it('calls the boards what the platform calls them', () => {
    expect(atsHeading(page('workday'), blind)).toBe('Search Workday jobs across company career sites');
    expect(atsLimits(page('workday'), measured)[1]).toMatch(/^489 of those career sites are paused/);
  });

  it('builds the platform search, narrowed by the filters it is given', () => {
    expect(atsQuery(greenhouse)).toBe('source=greenhouse');
    expect(atsQuery(greenhouse, { work_mode: 'remote' })).toBe('source=greenhouse&work_mode=remote');
  });

  it('offers only filter values the search knows', () => {
    const known: Record<string, readonly string[]> = {
      work_mode: WORK_MODE_VALUES,
      category: CATEGORY_VALUES,
      seniority: SENIORITY_VALUES,
      visa_sponsorship: ['true'],
    };
    for (const { filters } of ATS_STARTERS) {
      for (const [param, value] of Object.entries(filters)) {
        if (param === 'open_within_days') expect(Number(value)).toBeGreaterThan(0);
        else expect(known[param], `${param}=${value}`).toContain(value);
      }
    }
  });
});

describe('atsFaq', () => {
  const faq = atsFaq(greenhouse, measured, 'freehire.me');

  it('asks each question once and answers every one', () => {
    expect(new Set(faq.map((q) => q.question)).size).toBe(faq.length);
    for (const { question, answer } of faq) expect(answer.trim(), question).not.toBe('');
  });

  // The page renders the same items into its FAQPage payload, so the structured data
  // cannot say what the visible answers do not.
  it('feeds the FAQPage payload', () => {
    const jsonLd = faqPageJsonLd(faq) as { mainEntity: { name: string }[] };
    expect(jsonLd.mainEntity.map((e) => e.name)).toEqual(faq.map((q) => q.question));
  });

  it('points at the search, a pairing with another platform and the API, on this host', () => {
    const answers = faq.map((q) => q.answer).join('\n');
    expect(answers).toContain('freehire.me/jobs?source=greenhouse.');
    expect(answers).toContain('freehire.me/jobs?source=greenhouse,lever.');
    expect(answers).toContain('freehire.me/api/v1/jobs/search?source=greenhouse');
    expect(atsFaq(page('lever'), blind, 'freehire.me')[4]?.answer).toContain('source=lever,greenhouse');
  });

  it('only says the time of the last read is on the page when the page shows it', () => {
    const fresh = faq.find((q) => q.question.startsWith('How up to date'))?.answer;
    const unknown = atsFaq(greenhouse, blind, 'freehire.me').find((q) =>
      q.question.startsWith('How up to date'),
    )?.answer;
    expect(fresh).toContain('the top of this page says when it last read one');
    expect(unknown).not.toContain('top of this page');
  });
});
