import { error } from '@sveltejs/kit';
import type { PageServerLoad } from './$types';

// The recruiter's cancel link: /booking/<token>/cancel?b=<booking>&m=<manage token>. Nothing
// is resolved here: the public slots read would ask Google for live availability, which this
// page does not need and which must not keep a recruiter from the button when Google is down.
// The link and the token are verified on submit, where a dead or wrong one is an answer.
export const load: PageServerLoad = ({ params, url }) => {
  const bookingId = Number(url.searchParams.get('b'));
  const manageToken = url.searchParams.get('m') ?? '';
  if (!Number.isInteger(bookingId) || bookingId <= 0 || !manageToken) {
    error(404, 'This cancellation link is not complete');
  }
  return { token: params.token, bookingId, manageToken };
};
