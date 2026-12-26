import type { SourceEntry } from '#lib/types.js';
import { serverApi } from './api';

// The source catalogue is identical for every visitor (no cookie, no per-request input) and
// moves at the speed of a cron, so it is memoized module-side for a short window: one read
// serves /sources and the /sources/[source] pages instead of one per visitor. Those pages are
// public and this host's traffic is mostly crawlers, so that window is the difference between
// one upstream call a minute and one per bot. A degraded read (null) is cached too, matching
// /open's per-leg best-effort semantics; it refreshes on the next miss.
const PAGE_TTL_MS = 60 * 1000;

let cache: { at: number; sources: SourceEntry[] | null } | null = null;

export async function readSources(fetchImpl: typeof fetch): Promise<SourceEntry[] | null> {
  if (cache && Date.now() - cache.at < PAGE_TTL_MS) return cache.sources;
  let sources: SourceEntry[] | null;
  try {
    sources = await serverApi(fetchImpl).listSources();
  } catch {
    sources = null;
  }
  cache = { at: Date.now(), sources };
  return sources;
}
