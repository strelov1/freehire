// The stores the onboarding's carry runs through (#lib/onboardingCarry orders the steps):
// each step is the endpoint that already does it for a signed-in account.

import { api } from './api.js';
import type { CarryDeps } from './onboardingCarry';
import { resumeBody } from './onboardingRead';
import { profileStore } from './profile.svelte.js';
import { canEnableProfileAlert, enableProfileAlert } from './profileAlert.js';
import { syncProfileAlert } from './profileAlertSync.js';
import { resumeStore } from './resume.svelte.js';
import { savedSearches } from './savedSearches.svelte.js';
import { screeningStore } from './screening.svelte.js';

export function onboardingCarryDeps(): CarryDeps {
  return {
    async uploadCv(f) {
      // The plain store, which fails when the file was not stored (a 501 when storage is
      // off) — unlike the extract route, which would answer 200 either way.
      await api.putResume(await resumeBody(f));
      resumeStore.noteUpload();
    },
    async saveProfile(d) {
      // Whatever the account already excludes stays excluded.
      await profileStore.ensureLoaded();
      const current = profileStore.profile;
      const saved = await profileStore.save(
        d.specializations,
        d.skills,
        d.seniorities,
        current?.excluded_skills ?? [],
        current?.excluded_sources ?? [],
        d.location,
      );
      await syncProfileAlert();
      return saved;
    },
    savePay: ({ amount, currency }) =>
      screeningStore.save((stored) => ({
        ...stored,
        desired_salary_amount: amount,
        desired_salary_currency: currency,
        desired_salary_period: 'year',
      })),
    async enableAlert(profile) {
      // A panel that narrows nothing (no role, level, skills or place) has no alert to send.
      if (!canEnableProfileAlert(profile)) return;
      // The existing profile search, if any, must be known before one is created.
      await savedSearches.ensureLoaded();
      await enableProfileAlert(profile, 'email');
    },
    completeOnboarding: () => api.completeOnboarding(),
  };
}
