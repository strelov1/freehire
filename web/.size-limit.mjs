// Brotli budgets for the client JS that `pnpm run build` ships (`pnpm run size`).
//
// File names are content-hashed and route nodes are renumbered whenever a route is added, so
// neither a glob nor a fixed list can name them. The files are resolved at run time from the
// build's own manifests instead:
//   - the entry (start + app and everything they import) from `client.imports` in the server
//     manifest;
//   - a route's files from the server manifest's `routes` (its layout nodes and leaf), then
//     each node's static `imports` closure in the Vite client manifest.
// A route's budget covers what the browser fetches ON TOP of the entry, so a chunk moving
// between the two never counts twice. Dynamic imports are not followed: they load on demand.
//
// Anything that cannot be resolved throws. A budget that silently measures nothing passes
// forever, which is worse than having none.
//
// To raise a budget on purpose, edit its limit below in the same PR and say why in the PR body.
import { existsSync, readFileSync } from 'node:fs';

const webDir = `${import.meta.dirname}/`;
const clientDir = 'build/client';
const serverManifestPath = '.svelte-kit/output/server/manifest.js';
const clientManifestPath = '.svelte-kit/output/client/.vite/manifest.json';
const nodeKey = (n) => `.svelte-kit/generated/build/client-optimized/nodes/${n}.js`;

// Each limit is the size measured on 2026-11-07 plus about 10%, in bytes.
// 2026-11-30: svelte 5.59.1 (from 5.57.3) grows the entry by 3.93 kB brotli, 69.90 → 73.83 kB
// measured, and every route by 170–490 B; about 3.5 kB of the entry's growth already arrives
// with 5.58.1. 77.3 kB keeps the ~5% headroom the 73.2 kB limit had over its 69.9 kB.
const ENTRY_LIMIT = 77_300;
const ROUTE_LIMITS = {
  '/': 366_500,
  // 2026-12-19: pinScope compares skill exclusions by canonical tag, so the skill alias
  // dictionary ships with the scoped feeds; 274.9 kB: the measured 273.89 kB plus ~1 kB of room.
  // 2026-12-26: 45 finance skills (SKILL_LABELS, the alias dictionary) add ~0.9 kB; 276.8 kB: the
  // measured 275.82 kB plus ~1 kB of room.
  // 2026-12-26: the Financial Services category (its label, its search words, contracts.ts) adds
  // ~0.8 kB; 277.6 kB: the measured 276.59 kB plus ~1 kB of room.
  // 2026-12-31: the head, director and VP levels from main take that room; 278.7 kB: the measured
  // 277.63 kB plus ~1 kB of room.
  '/jobs': 278_700,
  // 2026-11-24: main raised this to 354.3 kB for its own growth; the provider-link change
  // then adds ~220 B through the confirmation transport this page already loads
  // (recentAuth.ts, the auth API client); the link flow itself lives in providerLink.ts,
  // which this page does not load. 355.5 kB: the measured 354.48 kB plus ~1 kB of room.
  // 2026-11-30: svelte 5.59.1 adds 320 B; 356.6 kB: the measured 355.59 kB plus ~1 kB of room.
  // 2026-12-01: checkout attribution (source/from on the Stripe session) adds ~100 B; 357.7 kB: the measured 356.7 kB plus ~1 kB of room.
  // 2026-12-08: the phone header fixes (reality facts rendered one by one, the backer mark
  // moved beside the company) tip it 80 B over; 358.8 kB: the measured 357.78 kB plus ~1 kB of room.
  // 2026-12-17: two source labels (dou, themuse) and their contract values add ~120 B; 359.9 kB: the measured 358.82 kB plus ~1 kB of room.
  // 2026-12-25: hiding a job from its own page brings the button, the notice with its undo and
  // its requests; 361 kB: the measured 360.17 kB plus ~0.8 kB of room.
  // 2026-12-26: 45 finance skill labels take 650 B of that room; 361.8 kB: the measured 360.82 kB
  // plus ~1 kB of room.
  // 2026-12-26: Financial Services, as on /jobs; 362.6 kB: the measured 361.57 kB plus ~1 kB of room.
  // 2026-12-31: the head, director and VP levels from main and a closed posting's notice of open
  // similar jobs; 364 kB: the measured 362.93 kB plus ~1 kB of room.
  '/jobs/[slug]': 364_000,
  // 2026-12-19: same canonical-skill comparison as /jobs; 291.6 kB: the measured
  // 290.55 kB plus ~1 kB of room.
  // 2026-12-26: 45 finance skills, as on /jobs; 293.5 kB: the measured 292.52 kB plus ~1 kB of room.
  // 2026-12-26: Financial Services, as on /jobs; 294.3 kB: the measured 293.27 kB plus ~1 kB of room.
  // 2026-12-31: the head, director and VP levels from main take that room; 295.4 kB: the measured
  // 294.40 kB plus ~1 kB of room.
  '/companies/[slug]': 295_400,
  // The CV-first flow replaced the seven-step tour on 2026-11-12: 180.9 kB measured, plus ~10%.
  // 2026-12-11: one input, the profile panel, the reading checklist and live matches (the skill
  // alias dictionary loads on demand); 200.1 kB: the measured 199.09 kB plus ~1 kB of room.
  // 2026-12-11: the Save banner signs up in place with a mailed code (EmailCodeSignIn);
  // 202.1 kB: the measured 201.03 kB plus ~1 kB of room.
  // 2026-12-16: followed job titles reach the profile filters (the title query, the
  // encoded-length budgets) and the profile store; 203.2 kB: the measured 202.19 kB plus
  // ~1 kB of room.
  // 2026-12-26: the contact and screening stores read what is stored and send only what the person
  // changed; 204.2 kB: the measured 203.24 kB plus ~1 kB of room.
  // 2026-12-26: Financial Services, as on /jobs; 205.4 kB: the measured 204.36 kB plus ~1 kB of room.
  // 2026-12-31: the head, director and VP levels from main take that room; 206.4 kB: the measured
  // 205.40 kB plus ~1 kB of room.
  '/onboarding': 206_400,
  // The expanded skill catalogue measures 316.49 kB on this route.
  // 2026-12-10: the events section adds its API methods to the shared client and its link to
  // the header and footer; 319.1 kB: the measured 318.03 kB plus ~1 kB of room.
  // 2026-12-16: followed job titles (profile filters, profile store and its API method);
  // 320.3 kB: the measured 319.26 kB plus ~1 kB of room.
  // 2026-12-21: cancelling a booked meeting (GH #4919) puts the inline CancelInterviewButton
  // and its messages on the application drawer's History tab; 322 kB: the measured 320.89 kB
  // plus ~1 kB of room.
  // 2026-12-26: 101 more country codes (contracts.ts) add 300 B and leave 70 B of that room;
  // 322.9 kB: the measured 321.93 kB plus ~1 kB of room.
  // 2027-01-01: the certifications section (shared API client, header, footer); 324 kB: the
  // measured 322.99 kB plus ~1 kB of room.
  '/my/tracking': 324_000,
  '/agents': 312_200,
  // 2026-11-30: svelte 5.59.1 adds 210 B; 178.2 kB: the measured 177.19 kB plus ~1 kB of room.
  // 2026-12-01: the reference documents checkout's source/from params; 179.3 kB: the measured 178.28 kB plus ~1 kB of room.
  // Shared API client changes put the docs route at 179.6 kB brotli before the dictionary expansion.
  // The expanded skill catalogue adds about 2 kB to that route.
  // 2026-12-10: the events section (shared API client, header, footer); 184 kB: the measured
  // 183.01 kB plus ~1 kB of room.
  // 2026-12-23: tailwind-merge 3.7.3 adds class groups to the merge config; 185 kB: the measured
  // 184.16 kB plus ~1 kB of room.
  // 2026-12-26: 45 finance skill labels; 186.1 kB: the measured 185.09 kB plus ~1 kB of room.
  // 2026-12-26: Financial Services, as on /jobs; 186.9 kB: the measured 185.86 kB plus ~1 kB of room.
  // 2027-01-01: the certifications section (its endpoints in the reference, header, footer);
  // 188.2 kB: the measured 187.2 kB plus ~1 kB of room.
  '/docs/api': 188_200,
};

function fail(message) {
  throw new Error(`size-limit: ${message}. Run "pnpm run build" first.`);
}

for (const path of [serverManifestPath, clientManifestPath]) {
  if (!existsSync(webDir + path)) fail(`${path} is missing`);
}
if (!existsSync(webDir + clientDir)) fail(`${clientDir} is missing`);

const { manifest } = await import(webDir + serverManifestPath);
const viteManifest = JSON.parse(readFileSync(webDir + clientManifestPath, 'utf8'));

function toPaths(files) {
  if (files.length === 0) fail('a budget resolved to no files');
  return files.map((file) => {
    const path = `${clientDir}/${file}`;
    if (!existsSync(webDir + path)) fail(`${path} is missing`);
    return path;
  });
}

const entryFiles = manifest.client?.imports;
if (!Array.isArray(entryFiles)) fail('client.imports is missing from the server manifest');

function routeFiles(id) {
  const route = manifest.routes.find((r) => r.id === id);
  if (!route?.page) fail(`route ${id} not found in the server manifest`);
  const nodes = [...route.page.layouts, route.page.leaf].filter((n) => n != null);
  const files = new Set();
  const seen = new Set();
  const visit = (key) => {
    if (seen.has(key)) return;
    seen.add(key);
    const chunk = viteManifest[key];
    if (!chunk) fail(`${key} is missing from the client manifest (route ${id})`);
    if (!entryFiles.includes(chunk.file)) files.add(chunk.file);
    chunk.imports?.forEach(visit);
  };
  nodes.forEach((n) => visit(nodeKey(n)));
  return [...files].filter((file) => file.endsWith('.js'));
}

export default [
  {
    name: 'entry',
    path: toPaths(entryFiles),
    brotli: true,
    limit: ENTRY_LIMIT,
  },
  ...Object.entries(ROUTE_LIMITS).map(([id, limit]) => ({
    name: `route ${id}`,
    path: toPaths(routeFiles(id)),
    brotli: true,
    limit,
  })),
];
