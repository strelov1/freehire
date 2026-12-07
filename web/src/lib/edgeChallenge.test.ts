import { describe, expect, it, vi } from 'vitest';
import { BEFORE_EDGE_RELOAD, isEdgeChallenge, reloadForChallenge } from './edgeChallenge';

function memoryStorage() {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
}

describe('isEdgeChallenge', () => {
  it('is the 403 Cloudflare marks as a challenge', () => {
    expect(isEdgeChallenge(new Response('', { status: 403, headers: { 'cf-mitigated': 'challenge' } }))).toBe(true);
  });

  it('is not our own 403', () => {
    expect(isEdgeChallenge(new Response('{"code":"cross_site"}', { status: 403 }))).toBe(false);
  });
});

describe('reloadForChallenge', () => {
  it('reloads the page', () => {
    const reload = vi.fn();
    expect(reloadForChallenge({ storage: memoryStorage(), now: 1_000_000, reload })).toBe(true);
    expect(reload).toHaveBeenCalledOnce();
  });

  it('reloads at most once a minute, so a challenge it cannot pass does not loop', () => {
    const storage = memoryStorage();
    const reload = vi.fn();
    reloadForChallenge({ storage, now: 1_000_000, reload });
    expect(reloadForChallenge({ storage, now: 1_030_000, reload })).toBe(false);
    expect(reloadForChallenge({ storage, now: 1_061_000, reload })).toBe(true);
    expect(reload).toHaveBeenCalledTimes(2);
  });

  it('lets a draft block automatic recovery until the draft is cleared', () => {
    const events = new EventTarget();
    events.addEventListener(BEFORE_EDGE_RELOAD, (event) => event.preventDefault(), { once: true });
    const reload = vi.fn();
    const env = { storage: memoryStorage(), now: 1_000_000, reload, events };
    expect(reloadForChallenge(env)).toBe(false);
    expect(reload).not.toHaveBeenCalled();
    expect(reloadForChallenge(env)).toBe(true);
    expect(reload).toHaveBeenCalledOnce();
  });

  it('does nothing outside a browser', () => {
    expect(reloadForChallenge(null)).toBe(false);
  });
});
