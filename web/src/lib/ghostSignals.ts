// The explanation of each ghost criterion, for the /features/ghost-jobs landing.
//
// Keyed by the SAME codes internal/ghost emits and #lib/ghost renders, so the page
// cannot fall behind the product: ghostSignals.test.ts fails if a criterion joins the
// vocabulary without an explanation here. A marketing page a test keeps honest — the
// same trick the inbox landing uses for its status list.
//
// `fact` is an example of the observations that make a criterion fire; `why` is what
// makes it evidence. `fact` is deliberately NOT a transcript of the interface — the job
// page prints only what the payload carries, which for `evergreen_posting` is nothing
// beyond the tick. Both are written from the code, not from the pitch: nothing here
// claims the system knows an employer's intent, because it does not.

import { CRITERIA } from './ghost';
import type { GhostCriterionCode } from './ghost';

export interface SignalExplainer {
  /** The union rather than `string`: the landing hands this straight to the diagram
   *  registry, which is keyed by it. */
  code: GhostCriterionCode;
  /** Short human name — the checklist row's label. */
  label: string;
  /** structural = the shape of the posting; outcome = what happened to an applicant. */
  tier: 'structural' | 'outcome';
  /** An example of the observations behind it — illustrative, not a transcript of the UI. */
  fact: string;
  /** The one-line version, always visible beside the criterion's diagram. Carries the
   *  single limit that matters most for this criterion, because a summary that drops
   *  every caveat is how a hedged page turns into an accusing one. */
  gist: string;
  /** Why this is evidence, and what it is not — the full account, one disclosure away. */
  why: string;
}

const EXPLAINERS: Record<string, { fact: string; gist: string; why: string }> = {
  evergreen_posting: {
    fact: 'Open 240 days · reposted 13× · 7 copies open at once',
    gist: 'The same job posted again and again, often in several live copies. Age alone never triggers it.',
    why: "Hard senior roles stay open a long time. We count age from when freehire first saw the posting, so a refreshed source date doesn't reset it.",
  },
  ats_absent: {
    fact: "Not on the company's own careers board · checked 2 days ago",
    gist: "An aggregator lists it, but the company's careers page doesn't. Counted only where we check that page.",
    why: "We count only boards we crawl, so our blind spots aren't blamed on the employer. The check reruns continuously and expires if it stops.",
  },
  silent_applications: {
    fact: 'Applications through freehire went unanswered past their follow-up window',
    gist: 'Applicants through freehire got no answer in the time their stage allows. Counted only with a connected mailbox.',
    why: "A connected mailbox means we would see a reply. Without one we can't tell silence from missing data.",
  },
  user_reports: {
    fact: 'People reported applying with no response',
    gist: 'Someone reports applying and hearing nothing. It counts only after enough time passes.',
    why: "The wait matches a tracked application's. The report can be withdrawn, so a late reply from the employer removes this evidence.",
  },
};

/** The criteria with their explanations, in the order the classifier reports them.
 *  A criterion with no explanation is dropped rather than rendered half-empty — and
 *  ghostSignals.test.ts fails on the gap, so it cannot go unnoticed. */
export const GHOST_SIGNALS: SignalExplainer[] = CRITERIA.flatMap((c) => {
  const explainer = EXPLAINERS[c.code];
  return explainer ? [{ code: c.code, label: c.label, tier: c.tier, ...explainer }] : [];
});

// The gates used to live here and now live in `./ghost`, beside the rule that reads them
// and in the one module that declares itself the mirror of internal/ghost's constants.
// No re-export is left behind: the page no longer quotes the numbers in prose — the gate
// matrix interpolates them from the constants — so every consumer imports them from the
// authority directly.
