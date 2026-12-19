import { error } from '@sveltejs/kit';
import { ApiError } from '#lib/api.js';
import { serverApi } from '#lib/server/api.js';
import { rethrowUpstream } from '#lib/server/upstream.js';
import type { PageServerLoad } from './$types';

// The recruiter's cancel link: /booking/<token>/cancel?b=<booking>&m=<manage token>. Only the
// link is checked here, so a dead one is a real 404 page; the token is verified on submit,
// where a wrong one is an answer rather than a page the reader never reaches.
export const load: PageServerLoad = async ({ params, url, fetch }) => {
  const bookingId = Number(url.searchParams.get('b'));
  const manageToken = url.searchParams.get('m') ?? '';
  if (!Number.isInteger(bookingId) || bookingId <= 0 || !manageToken) {
    error(404, 'This cancellation link is not complete');
  }
  try {
    await serverApi(fetch).getBookingSlots(params.token, 'UTC');
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) {
      error(404, 'This cancellation link is not available');
    }
    rethrowUpstream(e);
  }
  return { token: params.token, bookingId, manageToken };
};
