import { describe, expect, it, vi } from 'vitest';
import {
  claimSignupOnce,
  cvUploadReason,
  initTrackers,
  isFreshAccount,
  isHandoffReferrer,
  isPrivateRoute,
  track,
  isFeatureEnabled,
  redactBookingToken,
} from './analytics';

// These tests exercise the pure/guarded surface — no PostHog init happens (the
// config below carries no key), so the module is in its uninitialized state
// throughout — plus the shape of what the GA bootstrap queues, which is the one
// SDK side effect worth asserting: getting it wrong fails silently (see below).

describe('isPrivateRoute', () => {
  it('treats personal pages and tools as private', () => {
    expect(isPrivateRoute('/my')).toBe(true);
    expect(isPrivateRoute('/my/inbox')).toBe(true);
    expect(isPrivateRoute('/my/tracking')).toBe(true);
    expect(isPrivateRoute('/tools/interview-prep')).toBe(true);
    expect(isPrivateRoute('/tools/job-fit')).toBe(true);
  });

  it('treats the buddies space as private: it holds private conversations', () => {
    expect(isPrivateRoute('/buddies')).toBe(true);
    expect(isPrivateRoute('/buddies/chats')).toBe(true);
    expect(isPrivateRoute('/buddies/amber-heron-42')).toBe(true);
  });

  it('treats public routes as not private', () => {
    expect(isPrivateRoute('/')).toBe(false);
    expect(isPrivateRoute('/jobs')).toBe(false);
    expect(isPrivateRoute('/companies/acme')).toBe(false);
    // A route that merely starts with the letters "my" is not under /my.
    expect(isPrivateRoute('/mystery')).toBe(false);
  });
});

describe('track (uninitialized)', () => {
  it('is a safe no-op when PostHog is not initialized', () => {
    expect(() => track('job_apply', { slug: 'x', source: 'greenhouse' })).not.toThrow();
  });
});

describe('isFeatureEnabled (uninitialized)', () => {
  it('returns the caller-supplied fallback when PostHog is inert', () => {
    expect(isFeatureEnabled('some-flag', true)).toBe(true);
    expect(isFeatureEnabled('other-flag', false)).toBe(false);
  });
});

describe('cvUploadReason', () => {
  // The server's rejection is prose shown to the user, so the mapper exists to keep
  // the metric stable when that copy is reworded — the codes are what PostHog sees.
  it('recognizes the scan-PDF rejection', () => {
    expect(
      cvUploadReason(
        "couldn't read any text from this PDF — it looks like a scan or image. Upload a text-based PDF, or paste your résumé text instead.",
      ),
    ).toBe('no_text');
  });

  it('recognizes the other upload rejections', () => {
    expect(cvUploadReason('missing resume file')).toBe('missing_file');
    expect(cvUploadReason('cannot read resume file')).toBe('unreadable');
    expect(cvUploadReason('invalid request body')).toBe('bad_request');
  });

  it('matches regardless of case and surrounding whitespace', () => {
    expect(cvUploadReason('  Missing Resume File  ')).toBe('missing_file');
  });

  it('falls back to a catch-all so a failure is never dropped from the count', () => {
    expect(cvUploadReason('request entity too large')).toBe('other');
    expect(cvUploadReason('')).toBe('other');
  });
});

describe('isFreshAccount', () => {
  // OAuth sign-up is a full-page redirect, so the browser cannot tell a first-ever
  // sign-in from the hundredth; a just-created account is the only signal it has.
  const now = Date.parse('2026-08-01T12:00:00Z');
  const windowMs = 2 * 60 * 1000;

  it('treats an account created inside the window as fresh', () => {
    expect(isFreshAccount('2026-08-01T11:59:00Z', now, windowMs)).toBe(true);
  });

  it('treats an older account as not fresh', () => {
    expect(isFreshAccount('2026-08-01T11:50:00Z', now, windowMs)).toBe(false);
  });

  it('is exclusive at the window edge', () => {
    expect(isFreshAccount('2026-08-01T11:58:00Z', now, windowMs)).toBe(false);
  });

  it('tolerates a clock skew that puts creation slightly in the future', () => {
    expect(isFreshAccount('2026-08-01T12:00:30Z', now, windowMs)).toBe(true);
  });

  it('treats a missing or unparseable timestamp as not fresh', () => {
    expect(isFreshAccount(null, now, windowMs)).toBe(false);
    expect(isFreshAccount('not a date', now, windowMs)).toBe(false);
  });
});

describe('claimSignupOnce', () => {
  // A reload inside the freshness window would re-fire `signup` for the same
  // account, so the claim has to be idempotent per user.
  function memoryStorage() {
    const data = new Map<string, string>();
    return {
      getItem: (k: string) => data.get(k) ?? null,
      setItem: (k: string, v: string) => void data.set(k, v),
    };
  }

  it('claims once and refuses every repeat for the same account', () => {
    const store = memoryStorage();
    expect(claimSignupOnce(42, store)).toBe(true);
    expect(claimSignupOnce(42, store)).toBe(false);
    expect(claimSignupOnce(42, store)).toBe(false);
  });

  it('claims separately per account', () => {
    const store = memoryStorage();
    expect(claimSignupOnce(1, store)).toBe(true);
    expect(claimSignupOnce(2, store)).toBe(true);
  });

  it('refuses when storage is unavailable, rather than risking a double count', () => {
    const broken = {
      getItem: () => {
        throw new Error('denied');
      },
      setItem: () => {
        throw new Error('denied');
      },
    };
    expect(claimSignupOnce(7, broken)).toBe(false);
  });
});

describe('Google Analytics bootstrap', () => {
  it('queues gtag commands as Arguments, not as a plain Array', () => {
    // The bootstrap only needs a non-localhost hostname, a <script> object to
    // fill in, and a head to append it to — stubbed here so it can run in the
    // plain-node test environment.
    Object.assign(globalThis, {
      window: globalThis,
      location: { hostname: 'freehire.me', pathname: '/' },
      document: { createElement: () => ({}), head: { appendChild: () => {} } },
    });

    initTrackers({ key: '', apiHost: '/ingest' });

    const queued = (globalThis as { dataLayer?: unknown[] }).dataLayer ?? [];
    expect(queued).toHaveLength(3); // gtag('consent', …), gtag('js', …) and gtag('config', …)
    // gtag.js recognizes a dataLayer entry as a command ONLY when it is an
    // Arguments object; a plain Array is silently treated as a GTM-style push
    // and ignored, so the tag loads and registers but never sends a hit.
    for (const entry of queued) {
      expect(Object.prototype.toString.call(entry)).toBe('[object Arguments]');
    }
  });
});

describe('track → Google Analytics', () => {
  // A fresh module per test: whether GA has been started is module state, and
  // the bootstrap test above has already started it in the shared copy.
  async function freshAnalytics() {
    vi.resetModules();
    Object.assign(globalThis, {
      window: globalThis,
      location: { hostname: 'freehire.me', pathname: '/' },
      document: { createElement: () => ({}), head: { appendChild: () => {} } },
      dataLayer: [],
    });
    return import('./analytics');
  }
  const queued = () => (globalThis as { dataLayer?: unknown[] }).dataLayer ?? [];
  const lastCommand = () => Array.from(queued().at(-1) as ArrayLike<unknown>);

  it('sends nothing to GA before the trackers are started', async () => {
    const analytics = await freshAnalytics();
    analytics.track('job_apply', { slug: 'x' });
    expect(queued()).toHaveLength(0);
  });

  it('never starts GA on a booking page, whose URL holds the link tokens', async () => {
    const analytics = await freshAnalytics();
    Object.assign(globalThis.location, { pathname: '/booking/abc/cancel' });
    analytics.initTrackers({ key: '', apiHost: '/ingest' });
    analytics.track('job_view', { slug: 'x' });
    expect(queued()).toHaveLength(0);
  });

  it('forwards an event under its own name once GA is running', async () => {
    const analytics = await freshAnalytics();
    analytics.initTrackers({ key: '', apiHost: '/ingest' });
    analytics.track('job_apply', { slug: 'x', source: 'greenhouse' });
    expect(lastCommand()).toEqual(['event', 'job_apply', { slug: 'x', job_source: 'greenhouse' }]);
    expect(Object.prototype.toString.call(queued().at(-1))).toBe('[object Arguments]');
  });

  it('never sends `source`, which gtag would take as the session campaign source', async () => {
    const analytics = await freshAnalytics();
    analytics.initTrackers({ key: '', apiHost: '/ingest' });
    analytics.track('job_view', { slug: 'x', source: 'workday' });
    expect(lastCommand()[2]).not.toHaveProperty('source');
    analytics.track('job_view', { slug: 'x' });
    expect(lastCommand()[2]).toEqual({ slug: 'x' });
  });

  it('denies every signal and sends nothing more once stopped by a refusal elsewhere', async () => {
    const analytics = await freshAnalytics();
    analytics.initTrackers({ key: '', apiHost: '/ingest', adsMeasurement: true });
    analytics.stopTrackers();
    expect(lastCommand()).toEqual([
      'consent',
      'update',
      { analytics_storage: 'denied', ad_storage: 'denied', ad_user_data: 'denied', ad_personalization: 'denied' },
    ]);
    const sent = queued().length;
    analytics.track('job_apply', { slug: 'x' });
    expect(queued()).toHaveLength(sent);
  });

  it('resumes GA on a later Accept without loading gtag.js again', async () => {
    const analytics = await freshAnalytics();
    const createElement = vi.fn(() => ({}));
    Object.assign(globalThis.document, { createElement });
    analytics.initTrackers({ key: '', apiHost: '/ingest', adsMeasurement: true });
    analytics.stopTrackers();
    analytics.initTrackers({ key: '', apiHost: '/ingest', adsMeasurement: true });
    expect(Array.from(queued().at(-2) as ArrayLike<unknown>)).toEqual([
      'consent',
      'update',
      analytics.consentSignals(true),
    ]);
    // A sign-out while stopped reaches GA on resume.
    expect(lastCommand()).toEqual(['set', { user_id: null }]);
    analytics.track('job_apply', { slug: 'x' });
    expect(lastCommand()).toEqual(['event', 'job_apply', { slug: 'x' }]);
    expect(createElement).toHaveBeenCalledTimes(1);
  });

  it('keeps PostHog opted out across a sign-out after a refusal elsewhere', async () => {
    const calls: string[] = [];
    const sdk = {
      init: () => calls.push('init'),
      reset: () => calls.push('reset'),
      opt_out_capturing: () => calls.push('opt_out'),
      opt_in_capturing: () => calls.push('opt_in'),
      has_opted_out_capturing: () => false,
      capture: () => {},
    };
    vi.doMock('posthog-js', () => ({ default: sdk }));
    const analytics = await freshAnalytics();
    analytics.initTrackers({ key: 'k', apiHost: '/ingest' });
    await vi.waitFor(() => expect(calls).toContain('init'));
    analytics.stopTrackers();
    analytics.resetIdentity();
    expect(calls.slice(-2)).toEqual(['reset', 'opt_out']);
    vi.doUnmock('posthog-js');
  });

  it('renames the funnel steps to the events GA4 reports on', async () => {
    const analytics = await freshAnalytics();
    analytics.initTrackers({ key: '', apiHost: '/ingest' });
    analytics.track('signup', { method: 'oauth' });
    expect(lastCommand()).toEqual(['event', 'sign_up', { method: 'oauth' }]);
    analytics.track('checkout_start', { price_id: 'default' });
    expect(lastCommand()).toEqual(['event', 'begin_checkout', { price_id: 'default' }]);
  });

  it('leaves the purchase to the server: the browser sends GA no `subscribe`', async () => {
    const analytics = await freshAnalytics();
    analytics.initTrackers({ key: '', apiHost: '/ingest' });
    analytics.track('checkout_start', { price_id: 'default' });
    const before = queued().length;
    analytics.track('subscribe', { transaction_id: 'ch_1', value: 9.99, currency: 'USD' });
    expect(queued()).toHaveLength(before);
  });

  it('tags GA with the account id, even when sign-in came before GA started', async () => {
    const analytics = await freshAnalytics();
    analytics.identifyUser({ id: 42 });
    expect(queued()).toHaveLength(0);
    analytics.initTrackers({ key: '', apiHost: '/ingest' });
    expect(queued().map((c) => Array.from(c as ArrayLike<unknown>))).toContainEqual(['set', { user_id: '42' }]);
    analytics.resetIdentity();
    expect(lastCommand()).toEqual(['set', { user_id: null }]);
    analytics.identifyUser({ id: 7 });
    expect(lastCommand()).toEqual(['set', { user_id: '7' }]);
  });

  it('states the consent before GA is configured, granting ads only where allowed', async () => {
    const analytics = await freshAnalytics();
    analytics.initTrackers({ key: '', apiHost: '/ingest' });
    expect(Array.from(queued()[0] as ArrayLike<unknown>)).toEqual([
      'consent',
      'default',
      { analytics_storage: 'granted', ad_storage: 'denied', ad_user_data: 'denied', ad_personalization: 'denied' },
    ]);
    expect(analytics.consentSignals(true)).toEqual({
      analytics_storage: 'granted',
      ad_storage: 'granted',
      ad_user_data: 'granted',
      ad_personalization: 'denied',
    });
  });

  it('keeps the typed search text out of GA', async () => {
    const analytics = await freshAnalytics();
    analytics.initTrackers({ key: '', apiHost: '/ingest' });
    analytics.track('search', { q: 'jane.doe@example.com', facets: 2 });
    expect(lastCommand()).toEqual(['event', 'search', { facets: 2 }]);
  });
});

describe('isHandoffReferrer', () => {
  it('recognizes the OAuth and checkout hosts that hand a visitor back', () => {
    expect(isHandoffReferrer('https://accounts.google.com/')).toBe(true);
    expect(isHandoffReferrer('https://appleid.apple.com/auth/authorize')).toBe(true);
    expect(isHandoffReferrer('https://checkout.stripe.com/c/pay/cs_live_x')).toBe(true);
  });

  it('leaves real traffic sources alone', () => {
    expect(isHandoffReferrer('https://chatgpt.com/')).toBe(false);
    expect(isHandoffReferrer('https://www.google.com/')).toBe(false);
    // Only an exact host matches, never a look-alike suffix.
    expect(isHandoffReferrer('https://accounts.google.com.evil.example/')).toBe(false);
  });

  it('treats an empty or unparseable referrer as not a handoff', () => {
    expect(isHandoffReferrer('')).toBe(false);
    expect(isHandoffReferrer(undefined)).toBe(false);
    expect(isHandoffReferrer('not a url')).toBe(false);
  });
});

describe('trackSignupIfNew → GA4 sign-up', () => {
  // The server sends the GA4 sign_up and the browser must not as well (GA4 has no
  // event-level dedup). The browser only steps in when the server says it did not.
  async function signUp(answer: () => Promise<unknown>) {
    vi.resetModules();
    const store = new Map<string, string>();
    Object.assign(globalThis, {
      window: globalThis,
      location: { hostname: 'freehire.me', pathname: '/' },
      document: { createElement: () => ({}), head: { appendChild: () => {} }, cookie: '' },
      dataLayer: [],
      localStorage: {
        getItem: (k: string) => store.get(k) ?? null,
        setItem: (k: string, v: string) => void store.set(k, v),
      },
      sessionStorage: { getItem: () => null, setItem: () => {} },
      fetch: vi.fn(answer),
    });
    const analytics = await import('./analytics');
    analytics.initTrackers({ key: '', apiHost: '/ingest' });
    Object.assign(globalThis, { dataLayer: [] });
    analytics.trackSignupIfNew({ id: 1, created_at: new Date().toISOString(), has_password: false });
    await new Promise((resolve) => setTimeout(resolve, 0));
    const layer = (globalThis as unknown as { dataLayer: unknown[] }).dataLayer;
    return layer.map((e) => Array.from(e as ArrayLike<unknown>));
  }
  const reply = (ga4_sent: boolean) => async () => ({ ok: true, json: async () => ({ data: { ga4_sent } }) });

  it('leaves GA to the server when the server sent the sign-up', async () => {
    expect(await signUp(reply(true))).toEqual([]);
  });

  it('sends it from the browser when the server did not', async () => {
    expect(await signUp(reply(false))).toEqual([['event', 'sign_up', { method: 'oauth' }]]);
  });

  it('leaves it to the server when the request went out but no answer could be read', async () => {
    const lost = async () => {
      throw new Error('connection reset');
    };
    expect(await signUp(lost)).toEqual([]);
  });

  it('leaves it to the server when a 2xx answer cannot be parsed', async () => {
    const unreadable = async () => ({
      ok: true,
      json: async () => {
        throw new SyntaxError('Unexpected end of JSON input');
      },
    });
    expect(await signUp(unreadable)).toEqual([]);
  });

  it('sends it from the browser when the server refused the report', async () => {
    const refused = async () => ({ ok: false, json: async () => ({}) });
    expect(await signUp(refused)).toEqual([['event', 'sign_up', { method: 'oauth' }]]);
  });
});

describe('redactBookingToken', () => {
  it('replaces a booking-link token in a URL and leaves other paths alone', () => {
    expect(redactBookingToken('https://freehire.me/booking/abcDEF_123-x?month=2026-11')).toBe(
      'https://freehire.me/booking/:token?month=2026-11',
    );
    expect(redactBookingToken('/booking/abc')).toBe('/booking/:token');
    expect(redactBookingToken('https://freehire.me/jobs/x')).toBe('https://freehire.me/jobs/x');
    expect(redactBookingToken('https://freehire.me/jobs?m=1')).toBe('https://freehire.me/jobs?m=1');
  });

  it('replaces the manage token a cancel link carries', () => {
    expect(redactBookingToken('https://freehire.me/booking/abc/cancel?b=7&m=s3cr_et-x#top')).toBe(
      'https://freehire.me/booking/:token/cancel?b=7&m=:token#top',
    );
  });
});
