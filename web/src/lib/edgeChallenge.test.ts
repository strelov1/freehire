import { describe, expect, it, vi } from 'vitest';
import { BEFORE_EDGE_RELOAD, isEdgeChallenge, reloadForChallenge } from './edgeChallenge';

function memoryStorage() {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
}

function browserTarget() {
  return Object.assign(new EventTarget(), {
    sessionStorage: memoryStorage(),
    location: { reload: vi.fn() },
  });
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
    const target = browserTarget();
    expect(reloadForChallenge(target, 1_000_000)).toBe(true);
    expect(target.location.reload).toHaveBeenCalledOnce();
  });

  it('reloads at most once a minute, so a challenge it cannot pass does not loop', () => {
    const target = browserTarget();
    reloadForChallenge(target, 1_000_000);
    expect(reloadForChallenge(target, 1_030_000)).toBe(false);
    expect(reloadForChallenge(target, 1_061_000)).toBe(true);
    expect(target.location.reload).toHaveBeenCalledTimes(2);
  });

  it('lets a draft block automatic recovery until the draft is cleared', () => {
    const target = browserTarget();
    target.addEventListener(BEFORE_EDGE_RELOAD, (event) => event.preventDefault(), { once: true });
    expect(reloadForChallenge(target, 1_000_000)).toBe(false);
    expect(target.location.reload).not.toHaveBeenCalled();
    expect(reloadForChallenge(target, 1_000_000)).toBe(true);
    expect(target.location.reload).toHaveBeenCalledOnce();
  });

  it('does nothing outside a browser', () => {
    expect(reloadForChallenge(null)).toBe(false);
  });
});
