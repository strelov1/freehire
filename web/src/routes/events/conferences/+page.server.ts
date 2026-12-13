import { loadEventList } from '#lib/server/techEvents.js';
import type { PageServerLoad } from './$types';

// A kind landing: /events pre-filtered to one kind, with its own heading and metadata
// (EVENT_LANDINGS). A static segment, so SvelteKit prefers it over /events/[slug].
export const load: PageServerLoad = (event) => loadEventList(event, 'conference');
