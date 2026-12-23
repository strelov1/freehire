import { goto } from '$app/navigation';
import { askConfirmTailor } from '#lib/confirmTailorDialog.svelte.js';
import { tailorHref } from '#lib/tailorHref.js';
import type { JobCard } from '#lib/types.js';

/** The application drawer's `Tailor my CV`: the confirm-then-navigate start and the wait
 *  it shows. The drawer opens for a signed-in user, so there is no sign-in branch here —
 *  that is the job page's `JobTailor`, which also holds the fit analysis. `job` is read
 *  when pressed, since the drawer is re-keyed per application; null when the posting is
 *  gone, in which case there is nothing to tailor. */
export function jobTailorStart(job: () => JobCard | null) {
  // Tailoring navigates away, and /tailor/[slug] owns its own bootstrap — so the wait is
  // this component's to show.
  let busy = $state(false);

  async function start() {
    const current = job();
    if (!current || busy) return;
    busy = true;
    const choice = await askConfirmTailor(current.public_slug, `${current.title} at ${current.company}`);
    if (!choice) {
      busy = false;
      return;
    }
    // eslint-disable-next-line svelte/no-navigation-without-resolve -- tailorHref() wraps resolve('/tailor/[slug]'); the rule can't see through the appended ?base= query
    await goto(tailorHref(current.public_slug, choice.baseCvId));
  }

  // A getter, not a property: a returned `busy` would be read once here, and the drawer's
  // button would never show the wait nor refuse a second press. The way confirmTailorDialog
  // hands out its own state.
  return {
    get busy() {
      return busy;
    },
    start,
  };
}
