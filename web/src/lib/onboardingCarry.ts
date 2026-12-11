// Carrying what the onboarding flow found into an account, once one exists: the CV (when
// the visitor gave one), the search profile built from the panel, the panel's minimum pay
// as the desired salary the screening answers hold (a profile has no pay field; the
// answers are where the account keeps one), the profile alert over email and the
// onboarding mark. Each goes through the endpoint that already does it for a
// signed-in account, so nothing about the CV is held server-side before sign-up (design D6).
//
// The steps are independent on purpose. The account exists by now and stays signed in
// whatever fails; a failure in one step must not keep the others from running, and the
// visitor is told exactly which part did not save. The stores behind each step are wired
// in by the page — this module only orders the steps and reads their outcomes.

import { asProfile, profileFromPanel, type Panel, type ProfileDraft } from './onboardingFlow';
import type { UserProfile } from './types';

/** What the flow holds: the CV as the visitor gave it (none for a phrase) and the panel. */
export interface CarryInput {
  file: Blob | null;
  fileName: string;
  panel: Panel;
}

/** A yearly pay figure in a currency. */
interface Pay {
  amount: number;
  currency: string;
}

export interface CarryDeps {
  uploadCv(file: File): Promise<unknown>;
  saveProfile(draft: ProfileDraft): Promise<UserProfile>;
  /** Store the panel's minimum pay as the account's desired yearly salary. */
  savePay(pay: Pay): Promise<unknown>;
  enableAlert(profile: UserProfile): Promise<void>;
  completeOnboarding(): Promise<void>;
}

/** The steps a visitor can be told about. Marking onboarding complete is not one of them:
 *  a failed mark only means the flow is offered once more. */
export type CarryStep = 'cv' | 'profile' | 'alert';
const CARRY_STEPS: CarryStep[] = ['cv', 'profile', 'alert'];

/** Run `steps` (every step by default) and return the ones that failed. */
export async function carryInto(
  input: CarryInput,
  deps: CarryDeps,
  steps: CarryStep[] = CARRY_STEPS,
): Promise<CarryStep[]> {
  const draft = profileFromPanel(input.panel);
  const run = async (step: CarryStep, fn: () => Promise<unknown>): Promise<CarryStep | null> => {
    if (!steps.includes(step)) return null;
    try {
      await fn();
      return null;
    } catch {
      return step;
    }
  };

  const file = input.file;
  const cv = file
    ? run('cv', () =>
        deps.uploadCv(
          new File([file], input.fileName, {
            type: file.type || 'application/pdf',
          }),
        ),
      )
    : Promise.resolve(null);
  // The alert follows the profile as the server saved it; when the save failed, it is still
  // built from the same panel, so it alerts on the search the visitor was shown.
  // The minimum pay belongs to the profile step: it is part of the same panel, and "Try
  // again" on the profile saves both again. No minimum leaves a stated salary alone.
  const { salaryMin, currency } = input.panel;
  let saved: UserProfile | null = null;
  const profileThenAlert = (async () => [
    await run('profile', async () => {
      // Both start now, while the account that started the carry is still signed in (each
      // store drops a write once the session changes), and both settle before the alert:
      // a failed pay save still leaves the saved profile for it.
      const [profile, pay] = await Promise.allSettled([
        deps.saveProfile(draft),
        salaryMin != null ? deps.savePay({ amount: salaryMin, currency }) : null,
      ]);
      if (profile.status === 'fulfilled') saved = profile.value;
      for (const r of [profile, pay]) if (r.status === 'rejected') throw r.reason;
    }),
    await run('alert', () => deps.enableAlert(saved ?? asProfile(draft))),
  ])();
  const complete = deps.completeOnboarding().catch(() => {});

  const [cvFailed, [profileFailed, alertFailed]] = await Promise.all([cv, profileThenAlert, complete]);
  return [cvFailed, profileFailed, alertFailed].filter((s): s is CarryStep => s !== null);
}

const STEP_NAMES: Record<CarryStep, string> = {
  cv: 'your CV',
  profile: 'your search profile',
  alert: 'the email alert',
};

/** The sentence telling the visitor which parts did not save. */
export function carryFailureMessage(failed: CarryStep[]): string {
  const names = failed.map((s) => STEP_NAMES[s]);
  const list = names.length <= 1 ? (names[0] ?? '') : `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`;
  return `Your account is ready, but we couldn't save ${list}.`;
}
