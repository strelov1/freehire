import { existsSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

import { ApiError, createApi, RESUME_MAX_MB } from '#lib/api.js';
import { marketLine, roleDisplay } from './roastView';

// What needs no mount: the client wiring, the pure response→view derivations and the route
// directory. What the markup does with them is checked on the mounted page, in page.spec.ts.

// --- 1. api.roastCv: the client wiring -----------------------------------------------

function fakeResponse(body: unknown): Response {
  return new Response(JSON.stringify({ data: body }), { status: 200 });
}

const SAMPLE_REPORT = {
  overall: 42,
  potential: 60,
  categories: [],
  strong_keywords: [],
  recommended_keywords: [],
  reviewed: false,
};

describe('api.roastCv', () => {
  it('sends pasted text as JSON to /api/v1/cv/roast, no category by default', async () => {
    const seen: { url?: string; init?: RequestInit } = {};
    const fetcher = ((url: string, init?: RequestInit) => {
      seen.url = url;
      seen.init = init;
      return Promise.resolve(
        fakeResponse({ report: SAMPLE_REPORT, role: '', market_scoped: false, market_available: false }),
      );
    }) as unknown as typeof fetch;

    await createApi(fetcher).roastCv('Some CV text');

    expect(seen.url).toBe('/api/v1/cv/roast');
    expect(seen.init?.method).toBe('POST');
    expect(seen.init?.body).toContain('Some CV text');
    const headers = seen.init?.headers as Record<string, string> | undefined;
    expect(headers?.['Content-Type']).toBe('application/json');
  });

  it('sends a PDF File as multipart form data', async () => {
    const seen: { init?: RequestInit } = {};
    const fetcher = ((_url: string, init?: RequestInit) => {
      seen.init = init;
      return Promise.resolve(
        fakeResponse({ report: SAMPLE_REPORT, role: 'backend', market_scoped: true, market_available: false }),
      );
    }) as unknown as typeof fetch;
    const file = new File(['%PDF-1.4 fake'], 'cv.pdf', { type: 'application/pdf' });

    await createApi(fetcher).roastCv(file);

    const body = seen.init?.body as FormData | undefined;
    expect(body).toBeInstanceOf(FormData);
    expect(body?.get('file')).toBe(file);
  });

  it('appends ?category= when a role override is given', async () => {
    const urls: string[] = [];
    const fetcher = ((url: string) => {
      urls.push(url);
      return Promise.resolve(
        fakeResponse({ report: SAMPLE_REPORT, role: 'devops', market_scoped: true, market_available: false }),
      );
    }) as unknown as typeof fetch;

    await createApi(fetcher).roastCv('text', 'devops');

    expect(urls).toEqual(['/api/v1/cv/roast?category=devops']);
  });

  it('refuses an oversize PDF before making a request', async () => {
    let called = false;
    const fetcher = (() => {
      called = true;
      return Promise.resolve(fakeResponse({}));
    }) as unknown as typeof fetch;
    const big = new File([new Uint8Array(RESUME_MAX_MB * 1024 * 1024 + 1)], 'cv.pdf', {
      type: 'application/pdf',
    });

    await expect(createApi(fetcher).roastCv(big)).rejects.toBeInstanceOf(ApiError);
    expect(called).toBe(false);
  });
});

// --- 2. roleDisplay / marketLine: pure response→view derivations ---------------------

describe('roleDisplay', () => {
  it('reads market_scoped, not whether role is empty', () => {
    expect(roleDisplay({ role: 'backend', market_scoped: true })).toEqual({
      scoped: true,
      role: 'backend',
    });
  });

  it('reports unscoped when the dictionary resolved nothing', () => {
    expect(roleDisplay({ role: '', market_scoped: false })).toEqual({ scoped: false, role: '' });
  });
});

describe('marketLine', () => {
  const scopedVerdict = {
    total: 500,
    covered: 300,
    coverage_percent: 60,
    gaps: [{ name: 'kubernetes', new_vacancies: 120, unlock_percent: 24 }],
    skills: [],
    must_have_total: 0,
    must_have_covered: 0,
    stack_match_percent: 0,
    coherence_percent: 0,
    bundles: [],
  };

  it('returns the covered/total/topGap reading when the market is available', () => {
    expect(marketLine({ market_available: true, market: scopedVerdict })).toEqual({
      covered: 300,
      total: 500,
      coveragePercent: 60,
      topGap: { name: 'kubernetes', new_vacancies: 120, unlock_percent: 24 },
    });
  });

  it('returns null — never a zeroed object — when the backend could not answer', () => {
    expect(marketLine({ market_available: false, market: undefined })).toBeNull();
  });

  it('is defensive against market_available true with no market body', () => {
    // Should not happen per the backend contract, but a null derivation is the safe
    // reading if it ever does — never a fabricated zero.
    expect(marketLine({ market_available: true, market: undefined })).toBeNull();
  });

  it('reports no gap (not a fabricated one) when the CV already covers every skill', () => {
    const fullyCovered = { ...scopedVerdict, gaps: [] };
    expect(marketLine({ market_available: true, market: fullyCovered })?.topGap).toBeNull();
  });
});

// --- 3. the route directory ------------------------------------------------------------

// Resolved from the package root (vitest's process.cwd() is `web/` — confirmed by every
// other test's own relative import paths), not from this test file's own directory, so
// relocating this test file cannot silently change which route directory gets inspected.
const ROAST_ROUTE_DIR = join(process.cwd(), 'src/routes/roast');

describe('/roast route', () => {
  // A test asserting a property of THIS TEST FILE's own path (e.g. "import.meta.dirname
  // does not contain /routes/my/") cannot fail from any change to the page's actual
  // routing or auth behavior — it is a tautology about where the test happens to live,
  // not a check of the route tree. SvelteKit's directory rules mean the only place a
  // session gate could attach to this route SPECIFICALLY (short of editing the shared
  // root +layout.server.ts, which every public page relies on staying gate-free) is a
  // +layout.server.ts / +layout.ts / +layout.svelte dropped right into this directory —
  // see web/src/routes/my/+layout.server.ts for the exact shape such a gate takes
  // (a `redirect(302, signinUrl(...))` when `parent()`'s `user` is absent). This asserts
  // none of the three exist, so a future PR introducing one here — even by accident —
  // fails this test instead of silently gating an account-free page.
  it('carries no layout of its own — the only place a session gate could attach to this route', () => {
    for (const name of ['+layout.server.ts', '+layout.ts', '+layout.svelte']) {
      expect(
        existsSync(join(ROAST_ROUTE_DIR, name)),
        `${name} must not exist under src/routes/roast — its presence would be a session gate scoped to this route (see web/src/routes/my/+layout.server.ts for the shape one takes)`,
      ).toBe(false);
    }
  });
});
