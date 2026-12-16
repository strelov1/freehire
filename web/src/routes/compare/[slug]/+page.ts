import { error } from '@sveltejs/kit';
import { rivalBySlug } from '#lib/compare.js';
import type { PageLoad } from './$types';

// The product's entry is code, not data: its copy is written around freehire's live
// figures, so it carries functions a server load cannot serialise. The server load has
// already turned an unknown slug away; this picks the entry up on both sides.
export const load: PageLoad = ({ data }) => {
  const rival = rivalBySlug(data.slug);
  if (!rival) error(404, 'Not found');
  return { rival, ours: data.ours };
};
