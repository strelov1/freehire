import { describe, it, expect } from 'vitest';
import {
  BOARD_COLUMNS,
  CLOSED_OUTCOMES,
  boardRefFor,
  columnOf,
  matchesQuery,
  matchesStage,
  needsAttention,
  sortBoardItems,
  daysUntilDeadline,
} from './board';
import { STAGE_GROUPS } from './generated/contracts';
import { must } from './utils';
import type { MyJob } from './types';

// columnOf reads only `stage` and `applied_at`; a minimal cast fixture suffices.
function job(fields: Partial<MyJob>): MyJob {
  return { stage: null, applied_at: null, saved_at: null, ...fields } as MyJob;
}

// An application with its posting still in the catalogue: the employer and role the
// user reads come from `job`, while `company_slug`/`role_title` carry the copies the
// application recorded when it was made.
function listed(company: string, title: string): MyJob {
  return {
    company_slug: company.toLowerCase().replace(/\s+/g, '-'),
    role_title: title,
    job: { company, title },
  } as MyJob;
}

// An application whose posting was deleted. There is no `job` to read, so the
// employer survives only as the slug the application copied.
function pruned(companySlug: string, title: string): MyJob {
  return { company_slug: companySlug, role_title: title, job: null } as MyJob;
}

describe('needsAttention', () => {
  it('is true for pending_review and blocked', () => {
    expect(needsAttention(job({ auto_apply_status: 'pending_review' }))).toBe(true);
    expect(needsAttention(job({ auto_apply_status: 'blocked' }))).toBe(true);
  });

  it('is false for every other status', () => {
    for (const status of ['tailoring', 'approved', 'declined', 'failed'] as const) {
      expect(needsAttention(job({ auto_apply_status: status }))).toBe(false);
    }
  });

  it('is false when there is no live attempt at all', () => {
    expect(needsAttention(job({ auto_apply_status: undefined }))).toBe(false);
  });
});

describe('BOARD_COLUMNS', () => {
  // The first column is the inbox: jobs saved but not yet given a stage. It is a board
  // column only — no stage group carries it, because "no stage" is not a stage.
  it('leads with the no-stage inbox, then the stage groups in order', () => {
    expect(BOARD_COLUMNS.map((c) => c.id)).toEqual([
      'unstaged',
      'preparing',
      'applied',
      'interview',
      'offer',
      'closed',
    ]);
  });
});

describe('columnOf', () => {
  it('maps a precise stage to its column', () => {
    expect(columnOf(job({ stage: 'interview' }))).toBe('interview');
    expect(columnOf(job({ stage: 'offer' }))).toBe('offer');
    expect(columnOf(job({ stage: 'screening' }))).toBe('applied');
    expect(columnOf(job({ stage: 'rejected' }))).toBe('closed');
  });

  it('maps an applied-without-stage row to applied', () => {
    expect(columnOf(job({ applied_at: '2026-07-12T00:00:00Z' }))).toBe('applied');
  });

  // A bookmark is a board card, but not one the candidate has started on: it waits in
  // the no-stage inbox until they give it a stage. Lumping it into Preparing hid the
  // applications actually being prepared among everything ever saved.
  it('maps a saved-only row to the no-stage inbox', () => {
    expect(columnOf(job({ saved_at: '2026-07-12T00:00:00Z' }))).toBe('unstaged');
  });

  // Nothing is left to start on once the posting stops accepting applications.
  it('files a saved-only row whose vacancy closed under Closed', () => {
    const closed = { closed_at: '2026-07-20T00:00:00Z' } as MyJob['job'];
    expect(columnOf(job({ saved_at: '2026-07-12T00:00:00Z', job: closed }))).toBe('closed');
  });

  it('keeps an explicit stage ahead of the saved mark', () => {
    expect(columnOf(job({ saved_at: '2026-07-12T00:00:00Z', stage: 'interview' }))).toBe('interview');
  });

  it('returns null for a row that is neither saved nor tracked', () => {
    expect(columnOf(job({}))).toBeNull();
  });
});

describe('matchesStage', () => {
  it('keeps everything when no stage filter is set', () => {
    expect(matchesStage(job({ stage: 'offer' }), '')).toBe(true);
    expect(matchesStage(job({ saved_at: '2026-07-12T00:00:00Z' }), '')).toBe(true);
  });

  it('keeps only the rows in the chosen column', () => {
    expect(matchesStage(job({ stage: 'screening' }), 'applied')).toBe(true);
    expect(matchesStage(job({ stage: 'interview' }), 'applied')).toBe(false);
    expect(matchesStage(job({ saved_at: '2026-07-12T00:00:00Z' }), 'unstaged')).toBe(true);
    expect(matchesStage(job({ stage: 'preparing' }), 'unstaged')).toBe(false);
  });

  // A shared link may carry a value this build does not know (a retired column, a typo).
  // Narrowing to nothing would read as "you have no applications"; keeping everything
  // reads as the filter being off, which is what it effectively is.
  it('ignores an unknown stage value', () => {
    expect(matchesStage(job({ stage: 'offer' }), 'nonsense')).toBe(true);
  });
});

describe('matchesQuery', () => {
  const stripe = listed('Stripe', 'Senior Go Engineer');
  const vercel = listed('Vercel', 'Platform Engineer');

  it('keeps every application when the query is empty or blank', () => {
    expect(matchesQuery(stripe, '')).toBe(true);
    expect(matchesQuery(stripe, '   ')).toBe(true);
  });

  it('matches the employer, ignoring case', () => {
    expect(matchesQuery(stripe, 'stripe')).toBe(true);
    expect(matchesQuery(stripe, 'STRIPE')).toBe(true);
    expect(matchesQuery(vercel, 'stripe')).toBe(false);
  });

  it('matches the role', () => {
    expect(matchesQuery(stripe, 'engineer')).toBe(true);
    expect(matchesQuery(stripe, 'designer')).toBe(false);
  });

  it('matches a partial word, so a search narrows as it is typed', () => {
    expect(matchesQuery(stripe, 'stri')).toBe(true);
    expect(matchesQuery(stripe, 'engin')).toBe(true);
  });

  // The discriminating case for the predicate's shape. A plain substring test over
  // "Stripe Senior Go Engineer" answers false here, because the words are not
  // adjacent in that order — and a candidate typing what they remember does not
  // recall the word order.
  it('requires every word of the query, in any order and across both fields', () => {
    expect(matchesQuery(stripe, 'senior go')).toBe(true);
    expect(matchesQuery(stripe, 'go senior')).toBe(true);
    expect(matchesQuery(stripe, 'stripe engineer')).toBe(true);
    expect(matchesQuery(stripe, 'stripe designer')).toBe(false);
  });

  // The posting is gone, so `job` is null and the employer is known only as the slug
  // the application copied. Reading through `job` would throw here, and skipping the
  // row would hide exactly the applications that are hardest to find another way.
  it('searches a posting-less application by the slug and title it recorded', () => {
    const orphan = pruned('acme-corp', 'Backend Engineer');
    expect(matchesQuery(orphan, 'acme')).toBe(true);
    expect(matchesQuery(orphan, 'backend')).toBe(true);
    expect(matchesQuery(orphan, 'stripe')).toBe(false);
  });

  // A slug is written with dashes and the user types spaces. Whichever way the
  // predicate resolves this, it must not depend on the user guessing the punctuation.
  it('does not make the user type the slug punctuation', () => {
    expect(matchesQuery(pruned('acme-corp', 'Backend Engineer'), 'acme corp')).toBe(true);
  });
});

describe('boardRefFor', () => {
  it('addresses a posting-backed application by its posting slug', () => {
    expect(boardRefFor({ job_slug: 'senior-go-engineer-derq-1a2b', application_id: 42 })).toBe(
      'senior-go-engineer-derq-1a2b',
    );
  });

  // The bare id matches no row the listing mints, so the drawer would never open.
  it('prefixes an application whose posting was pruned, never serving the bare id', () => {
    expect(boardRefFor({ application_id: 42 })).toBe('a42');
  });

  it('addresses nothing when the event names no application', () => {
    expect(boardRefFor({})).toBeNull();
  });
});

// The outcomes offered when a card is dropped into Closed must BE the closed group, not a
// second list that happens to agree with it today. A hand-written copy is exactly how a new
// settled stage becomes unreachable from the board while every type check still passes: the
// generated-stage check binds Stage to STAGE_GROUPS, and says nothing about a literal array.
describe('CLOSED_OUTCOMES', () => {
  it('is the generated closed group', () => {
    const closed = must(STAGE_GROUPS.find((g) => g.id === 'closed'));
    expect([...CLOSED_OUTCOMES]).toEqual([...closed.stages]);
  });
});

describe('sortBoardItems', () => {
  it('orders actual deadlines first and keeps missing dates last', () => {
    const rows = [
      job({ id: 'missing', job: null }),
      job({
        id: 'later',
        job: { public_slug: 'later', title: '', company: '', closed_at: undefined, application_deadline: '2026-11-10' },
      }),
      job({
        id: 'earlier',
        job: {
          public_slug: 'earlier',
          title: '',
          company: '',
          closed_at: undefined,
          application_deadline: '2026-11-01',
        },
      }),
    ];
    expect(sortBoardItems(rows, 'deadline').map((i) => i.id)).toEqual(['earlier', 'later', 'missing']);
    expect(rows[0]?.id).toBe('missing');
  });

  it('sorts dates as instants and keeps unknown dates last', () => {
    const rows = [
      job({ id: 'unknown' }),
      job({ id: 'new', added_to_board_at: '2026-10-02T00:00:00Z' }),
      job({ id: 'old', added_to_board_at: '2026-10-02T01:00:00+02:00' }),
    ];
    expect(sortBoardItems(rows, 'added').map((i) => i.id)).toEqual(['new', 'old', 'unknown']);
  });
});

describe('daysUntilDeadline', () => {
  it('counts inclusive UTC calendar days, regardless of the local timezone', () => {
    const now = new Date('2026-10-31T23:30:00-03:00');
    expect(daysUntilDeadline('2026-11-03', now)).toBe(2);
    expect(daysUntilDeadline('2026-11-02', now)).toBe(1);
    expect(daysUntilDeadline('2026-11-01', now)).toBe(0);
    expect(daysUntilDeadline('2026-10-31', now)).toBe(-1);
  });
});
