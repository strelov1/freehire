import { loadEventList } from '#lib/server/techEvents.js';
import type { PageServerLoad } from './$types';

// The event list, server-rendered for the URL's filters. Shared with the kind
// landings below, which pass their kind; see loadEventList.
export const load: PageServerLoad = (event) => loadEventList(event);
