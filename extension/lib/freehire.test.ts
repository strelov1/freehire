import { describe, it, expect, vi, afterEach } from 'vitest';
import {
  freehireSlugFromUrl,
  isFreehireOrigin,
  resolveNotice,
  apiErrorMessage,
  partitionBlockers,
  pickTailoredCVForJob,
  runAgentAutofill,
  getJob,
  getMatch,
  getMatchAnalysis,
  saveJob,
  unsaveJob,
  markApplied,
  resolveJob,
  findJob,
  listSavedSlugs,
  signedInPath,
  allowanceRefuses,
  allowanceRemaining,
  type Blocker,
  type TailoredCV,
} from './freehire';
import { PlanRefused } from './planRefused';

describe('freehireSlugFromUrl', () => {
  it('extracts the slug from a freehire job URL', () => {
    expect(freehireSlugFromUrl('https://freehire.me/jobs/backend-engineer-stripe-abc')).toBe(
      'backend-engineer-stripe-abc',
    );
  });

  it('works on the dev host', () => {
    expect(freehireSlugFromUrl('http://localhost:5173/jobs/go-dev-acme-t35nijto')).toBe('go-dev-acme-t35nijto');
  });

  it('ignores sub-paths under a job', () => {
    expect(freehireSlugFromUrl('https://freehire.me/jobs/abc/similar')).toBeNull();
  });

  it('ignores non-job freehire pages', () => {
    expect(freehireSlugFromUrl('https://freehire.me/companies')).toBeNull();
  });

  it('ignores foreign hosts even with a /jobs/ path', () => {
    expect(freehireSlugFromUrl('https://jobright.ai/jobs/whatever')).toBeNull();
  });

  it('returns null for junk input', () => {
    expect(freehireSlugFromUrl('not a url')).toBeNull();
  });
});

describe('apiErrorMessage', () => {
  it("carries the server's own sentence, which is the whole diagnosis", () => {
    // /me/autofill/run answers 409 for three unrelated states; only this
    // sentence says which one.
    expect(apiErrorMessage('/api/v1/me/autofill/run', 409, '{"error":"the browser extension is not connected"}')).toBe(
      'the browser extension is not connected (HTTP 409)',
    );
  });

  it('distinguishes the other states behind the same status', () => {
    expect(apiErrorMessage('/api/v1/me/autofill/run', 409, '{"error":"no fillable fields on this page"}')).toBe(
      'no fillable fields on this page (HTTP 409)',
    );
  });

  it('falls back to the path when the body says nothing', () => {
    expect(apiErrorMessage('/api/v1/me/autofill-profile', 500, '')).toBe('/api/v1/me/autofill-profile → HTTP 500');
  });

  it('falls back when a proxy answers with something that is not our JSON', () => {
    expect(apiErrorMessage('/api/v1/jobs/find', 502, '<html>Bad Gateway</html>')).toBe('/api/v1/jobs/find → HTTP 502');
  });

  it('falls back when the JSON carries no error field', () => {
    expect(apiErrorMessage('/api/v1/jobs/find', 404, '{"data":null}')).toBe('/api/v1/jobs/find → HTTP 404');
  });
});

describe('resolveNotice', () => {
  it('tells the user a posting was imported', () => {
    expect(resolveNotice('imported')).toMatch(/added/i);
  });

  it('tells the user the posting was already in the catalog', () => {
    expect(resolveNotice('found')).toMatch(/already/i);
  });

  it('tells the user an unreadable page went to a maintainer', () => {
    expect(resolveNotice('queued')).toMatch(/look/i);
  });

  it('distinguishes a company freehire already follows from a new one', () => {
    // Both imported the posting, so both must confirm it landed — but only one of them can
    // promise the company's other roles will appear, and saying that of an uncrawled company
    // would be a promise we cannot keep until its board is onboarded.
    const tracked = resolveNotice('tracked');
    expect(tracked).toMatch(/added/i);
    expect(tracked).toMatch(/already/i);
    expect(tracked).not.toBe(resolveNotice('imported'));
  });

  it('stays generic for a status it does not know', () => {
    expect(resolveNotice('something-new' as never)).toBeTruthy();
  });
});

describe('partitionBlockers', () => {
  const b = (category: string, severity: Blocker['severity'], score_cap: number, met: boolean): Blocker => ({
    category,
    severity,
    score_cap,
    reason: `${category} reason`,
    action: '',
    met,
  });

  it('splits unmet from met and orders unmet hardest-first', () => {
    const { unmet, met } = partitionBlockers([
      b('location_work_mode', 'soft', 75, false),
      b('certification', 'hard', 60, false),
      b('education', 'medium', 65, true),
    ]);
    expect(unmet.map((x) => x.category)).toEqual(['certification', 'location_work_mode']);
    expect(met.map((x) => x.category)).toEqual(['education']);
  });

  it('is empty for an empty list', () => {
    expect(partitionBlockers([])).toEqual({ unmet: [], met: [] });
  });

  it('is empty when blockers is undefined, as POST /me/match-text sends (no blockers field at all)', () => {
    expect(partitionBlockers(undefined)).toEqual({ unmet: [], met: [] });
  });
});

describe('pickTailoredCVForJob', () => {
  const cv = (id: string, jobSlug: string): TailoredCV => ({
    id,
    title: `Tailored for ${jobSlug}`,
    template_id: 'classic-ats',
    created_at: '2026-09-01T00:00:00Z',
    updated_at: '2026-09-01T00:00:00Z',
    job_slug: jobSlug,
    job_title: 'Backend Engineer',
    job_company: 'Acme',
    agent_session_id: '',
  });

  it('returns the tailored CV matching the job slug', () => {
    const cvs = [cv('a', 'frontend-acme'), cv('b', 'backend-acme')];
    expect(pickTailoredCVForJob(cvs, 'backend-acme')?.id).toBe('b');
  });

  it('returns null when no tailored CV matches the slug', () => {
    const cvs = [cv('a', 'frontend-acme'), cv('b', 'devops-acme')];
    expect(pickTailoredCVForJob(cvs, 'backend-acme')).toBeNull();
  });

  it('returns null for an empty list', () => {
    expect(pickTailoredCVForJob([], 'backend-acme')).toBeNull();
  });

  it('picks the one match out of several unrelated tailored CVs', () => {
    const cvs = [cv('a', 'frontend-acme'), cv('b', 'backend-acme'), cv('c', 'devops-acme')];
    expect(pickTailoredCVForJob(cvs, 'backend-acme')?.id).toBe('b');
  });
});

describe('a 402 from a plain call', () => {
  afterEach(() => vi.unstubAllGlobals());

  // Agent autofill is a model call like the assistant's turn, and the plan refuses it
  // the same way. Read as an ordinary error it printed "(HTTP 402)" and dropped the
  // upgrade link the server sent — the one thing the person could act on.
  it('rejects with a PlanRefused carrying the message and the upgrade link', async () => {
    vi.stubGlobal('fetch', async () => ({
      ok: false,
      status: 402,
      text: async () => JSON.stringify({ error: "Your plan doesn't include this.", upgrade_url: '/pricing' }),
    }));

    const err = await runAgentAutofill('tok').catch((e: unknown) => e);
    expect(err).toBeInstanceOf(PlanRefused);
    expect((err as PlanRefused).message).toBe("Your plan doesn't include this.");
    expect((err as PlanRefused).upgradeUrl).toBe('/pricing');
  });

  it('still rejects with a PlanRefused when the body is not JSON', async () => {
    vi.stubGlobal('fetch', async () => ({ ok: false, status: 402, text: async () => '<html>' }));

    const err = await runAgentAutofill('tok').catch((e: unknown) => e);
    expect(err).toBeInstanceOf(PlanRefused);
    expect((err as PlanRefused).upgradeUrl).toBeNull();
  });
});

describe('authenticated calls', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('omit cookies and keep the Bearer header on GET and POST', async () => {
    const fetchMock = vi.fn(async () => ({ ok: true, status: 200, text: async () => '{"data":{}}' }));
    vi.stubGlobal('fetch', fetchMock);
    await getJob('slug', 'tok');
    await runAgentAutofill('tok');
    expect(fetchMock).toHaveBeenCalledTimes(2);
    for (const call of fetchMock.mock.calls as unknown as [string, RequestInit][]) {
      expect(call[1].credentials).toBe('omit');
      expect((call[1].headers as Record<string, string>).Authorization).toBe('Bearer tok');
    }
    const post = (fetchMock.mock.calls as unknown as [string, RequestInit][])[1];
    expect((post?.[1].headers as Record<string, string> | undefined)?.['Content-Type']).toBeTruthy();
  });
});

// Cloudflare exempts /api/v1/me/* from its challenge and nothing else these calls reach, so
// one that leaves the prefix works everywhere except on a VPN.
describe('calls on a network Cloudflare challenges', () => {
  afterEach(() => vi.unstubAllGlobals());

  it.each<[string, (token: string) => Promise<unknown>]>([
    ['getJob', (t) => getJob('slug', t)],
    ['getMatch', (t) => getMatch('slug', t)],
    ['getMatchAnalysis', (t) => getMatchAnalysis('slug', t)],
    ['saveJob', (t) => saveJob('slug', t)],
    ['unsaveJob', (t) => unsaveJob('slug', t)],
    ['markApplied', (t) => markApplied('slug', t)],
    ['resolveJob', (t) => resolveJob('https://example.com/job', t)],
    ['findJob', (t) => findJob('https://example.com/job', t)],
    ['listSavedSlugs', (t) => listSavedSlugs(t)],
    ['runAgentAutofill', (t) => runAgentAutofill(t)],
  ])('%s stays under /api/v1/me/', async (_name, call) => {
    const fetchMock = vi.fn(async () => ({ ok: true, status: 200, text: async () => '{"data":{}}' }));
    vi.stubGlobal('fetch', fetchMock);
    await call('tok');
    const [url] = fetchMock.mock.calls[0] as unknown as [string];
    expect(new URL(url).pathname).toMatch(/^\/api\/v1\/me\//);
  });

  it('sends a catalogue path through the door with its query, and leaves a /me path alone', () => {
    expect(signedInPath('/api/v1/jobs/find?url=https%3A%2F%2Fx.test%2Fapi%2Fv1%2Fa')).toBe(
      '/api/v1/me/api/jobs/find?url=https%3A%2F%2Fx.test%2Fapi%2Fv1%2Fa',
    );
    // The door does not nest: /me/api/me/cvs would be served, /me/api/me/api/... is a 404.
    expect(signedInPath('/api/v1/me/cvs')).toBe('/api/v1/me/cvs');
  });
});

describe('match analysis allowance', () => {
  const a = (o: object) => ({ used: 5, limit: 5, unlimited: false, enforced: true, resets_at: '', ...o });
  it('refuses only when enforced, limited and exhausted', () => {
    expect(allowanceRefuses(null)).toBe(false);
    expect(allowanceRefuses(a({ enforced: false }))).toBe(false);
    expect(allowanceRefuses(a({}))).toBe(true);
    expect(allowanceRefuses(a({ used: 4 }))).toBe(false);
    expect(allowanceRefuses(a({ unlimited: true }))).toBe(false);
  });
  it('reports what is left', () => {
    expect(allowanceRemaining(a({ used: 7 }))).toBe(0);
    expect(allowanceRemaining(a({ used: 2 }))).toBe(3);
    expect(allowanceRemaining(a({ unlimited: true }))).toBeNull();
  });
});

describe('isFreehireOrigin', () => {
  it('classifies a bare origin and a full page URL on it alike', () => {
    expect(isFreehireOrigin('https://freehire.me')).toBe(true);
    expect(isFreehireOrigin('https://freehire.me/my/profile')).toBe(true);
    expect(isFreehireOrigin('http://localhost:5173')).toBe(true);
    expect(isFreehireOrigin('http://localhost:5173/my/profile')).toBe(true);
  });

  it('leaves other sites and look-alike hosts out', () => {
    expect(isFreehireOrigin('https://www.linkedin.com/jobs/view/1')).toBe(false);
    expect(isFreehireOrigin('https://freehire.me.evil.com/')).toBe(false);
    expect(isFreehireOrigin('not a url')).toBe(false);
  });
});
