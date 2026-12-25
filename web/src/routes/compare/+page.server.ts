import { loadOurFacts } from '#lib/server/compareFacts.js';
import type { PageServerLoad } from './$types';

// The hub compares all six products at once. The other five are static and dated
// (#lib/compare); freehire's own price, allowance and catalogue size are read live.
export const load: PageServerLoad = async ({ fetch }) => ({ ours: await loadOurFacts(fetch) });
