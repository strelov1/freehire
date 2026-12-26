// The signed-in user's single profile — one specialization + skills set. Read from
// GET /api/v1/me/profile (null when the user has none yet); every save keeps the local copy
// in sync so the view updates without a reload.
//
// PUT /me/profile replaces the whole row, and this tab is not its only writer: another tab,
// a CV upload and the assistant write it too. So no save is built from the copy held here.
// Each one reads the row first and changes only what the user changed.
//
// SSR-safe and auth-agnostic (see UserResource): the load is a browser-only no-op and
// the profile stays null for signed-out users. Mutations surface API errors to the
// caller (a bad specialization or an over-cap set is a 400) so the UI can show them.

import { api } from '#lib/api.js';
import { withSkill, withSkills, withoutSkill, withAvoidedSkill, withoutAvoidedSkill } from '#lib/profileSkills.js';
import { withExcluded, withoutExcluded } from '#lib/profileExclusions.js';
import { capSpecializations } from '#lib/profileLimits.js';
import { serialQueue } from '#lib/serialQueue.js';
import { UserResource } from '#lib/userResource.svelte.js';
import type { LocationPreferences, ResumeProfile, UserProfile } from '#lib/types.js';

/** What PUT /me/profile writes. The companies to avoid and the titles have their own endpoints. */
type ProfileFields = Pick<
  UserProfile,
  | 'specializations'
  | 'skills'
  | 'seniorities'
  | 'excluded_skills'
  | 'excluded_sources'
  | 'location_preferences'
  | 'job_languages'
>;

const EMPTY: ProfileFields = {
  specializations: [],
  skills: [],
  seniorities: [],
  excluded_skills: [],
  excluded_sources: [],
  location_preferences: null,
  job_languages: [],
};

/** `list` with `value` added at the end or taken out; unchanged when it is that way already. */
function withValue(list: string[], value: string, on: boolean): string[] {
  if (list.includes(value) === on) return list;
  return on ? [...list, value] : list.filter((v) => v !== value);
}

class ProfileStore extends UserResource<UserProfile | null> {
  // Reassigned (never mutated in place) on every change, so $state.raw is enough and
  // readers ($derived in the view) re-run on each new value. The base's `loaded` is
  // reactive too, so the filter modal can wait for the load to settle before showing
  // its "Apply my profile" action.
  #profile = $state.raw<UserProfile | null>(null);
  #reads = $state(0);

  // Writes go one at a time: two made a moment apart would otherwise read the same row, and
  // the second would drop what the first added.
  #queue = serialQueue();

  /** Run one write after those queued before it. A write belongs to the account that made it:
   *  one still waiting when the session ends must not go out on the next account's cookie, so
   *  it checks `gen` before it sends anything. */
  #write<T>(job: (gen: number) => Promise<T>): Promise<T> {
    const gen = this.generation;
    return this.#queue(async () => {
      this.#check(gen);
      return job(gen);
    });
  }

  #check(gen: number) {
    if (gen !== this.generation) throw new Error('The session changed.');
  }

  /** The profile as the server holds it now, for a write to build on. */
  async #fresh(gen: number): Promise<UserProfile | null> {
    const row = await this.load();
    this.#check(gen);
    return row;
  }

  /** Change some fields of the profile, given the row as it is now. Rejects when there is no
   *  profile or the write is refused, leaving the copy held as it was. */
  #edit(change: (current: UserProfile) => Partial<ProfileFields>): Promise<UserProfile> {
    return this.#write(async (gen) => {
      const current = await this.#fresh(gen);
      if (!current) throw new Error('No profile to edit.');
      return this.#put(gen, { ...current, ...change(current) });
    });
  }

  get profile(): UserProfile | null {
    return this.#profile;
  }

  /** Counts the profile reads from the server (the first load and every refresh), but not
   *  this tab's own writes. A form that seeds its edit state once keys on this to reseed
   *  when the profile changed elsewhere, without remounting under its own autosave. */
  get reads(): number {
    return this.#reads;
  }

  protected load(): Promise<UserProfile | null> {
    return api.getProfile();
  }

  protected apply(row: UserProfile | null) {
    this.#profile = row;
    this.#reads++;
  }

  protected clearState() {
    this.#profile = null;
  }

  /** Save the answers onboarding asks for, creating the profile when there is none. What it
   *  does not ask for (the skills and sources to avoid, the languages) stays as saved.
   *  Throws on a bad specialization, an unknown seniority or an out-of-vocabulary location
   *  value (the caller shows the error). */
  save(
    specializations: string[],
    skills: string[],
    seniorities: string[],
    location: LocationPreferences | null,
  ): Promise<UserProfile> {
    return this.#write(async (gen) =>
      this.#put(gen, {
        ...EMPTY,
        ...(await this.#fresh(gen)),
        specializations,
        skills,
        seniorities,
        location_preferences: location,
      }),
    );
  }

  /** The profile, created empty when the server has none. */
  createIfMissing(): Promise<UserProfile> {
    return this.#write(async (gen) => {
      const current = await this.#fresh(gen);
      if (!current) return this.#put(gen, EMPTY);
      this.#keep(gen, current);
      return current;
    });
  }

  async #put(gen: number, next: ProfileFields): Promise<UserProfile> {
    const row = await api.saveProfile(
      next.specializations,
      next.skills,
      next.seniorities,
      next.excluded_skills,
      next.excluded_sources,
      next.location_preferences,
      next.job_languages ?? [],
    );
    this.#keep(gen, row);
    return row;
  }

  /** Hold a write's answer unless the session ended while it was in flight: a reset() must
   *  not be undone by the previous user's reply landing afterwards. */
  #keep(gen: number, row: UserProfile | null) {
    if (gen !== this.generation) return;
    this.#profile = row;
    this.markLoaded();
  }

  /** Add one skill to the profile — what the job-match block writes when the viewer says
   *  they have a skill it listed as missing. Also stops excluding that skill. */
  addSkill(skill: string): Promise<UserProfile> {
    return this.#edit((sets) => withSkill(sets, skill));
  }

  /** Merge a CV's skills and roles into the latest profile inside the write queue.
   *  Manual edits queued before the import survive, and both the cap and the reported
   *  additions are computed from the same snapshot that is actually saved. */
  mergeResumeExtraction(
    newSkills: string[],
    newSpecializations: string[],
  ): Promise<{
    addedSkills: number;
    addedSpecializations: number;
    droppedSpecializations: number;
  }> {
    return this.#write(async (gen) => {
      const current = await this.#fresh(gen);
      if (!current) throw new Error('No profile to edit.');
      const sets = withSkills(current, newSkills);
      const { kept, dropped } = capSpecializations(current.specializations, newSpecializations);
      const addedSkills = sets.skills.length - current.skills.length;
      const addedSpecializations = kept.length - current.specializations.length;
      if (addedSkills > 0 || addedSpecializations > 0) {
        await this.#put(gen, { ...current, ...sets, specializations: kept });
      } else {
        this.#keep(gen, current);
      }
      return { addedSkills, addedSpecializations, droppedSpecializations: dropped };
    });
  }

  /** Take one skill back out — undoing a claim. Subtracts only that skill, so a claim made
   *  after it survives. */
  removeSkill(skill: string): Promise<UserProfile> {
    return this.#edit((sets) => withoutSkill(sets, skill));
  }

  /** Record a skill as one to avoid — the match block's other answer to a missing skill. Also
   *  drops it from the held skills, so the profile never claims and avoids the same token. */
  avoidSkill(skill: string): Promise<UserProfile> {
    return this.#edit((sets) => withAvoidedSkill(sets, skill));
  }

  /** Stop avoiding a skill. Lifts the exclusion only — it does not claim the skill. */
  unavoidSkill(skill: string): Promise<UserProfile> {
    return this.#edit((sets) => withoutAvoidedSkill(sets, skill));
  }

  /** Record a source (a `jobs.source` value) as one to avoid. Unlike skills, there is no
   *  "wanted sources" list to reconcile against — this only ever adds to the one list. */
  avoidSource(source: string): Promise<UserProfile> {
    return this.#edit((p) => ({ excluded_sources: withExcluded(p.excluded_sources, source) }));
  }

  /** Stop avoiding a source. */
  unavoidSource(source: string): Promise<UserProfile> {
    return this.#edit((p) => ({ excluded_sources: withoutExcluded(p.excluded_sources, source) }));
  }

  /** Hide a company (by slug) from the matches. Goes through its own endpoint, not the
   *  profile save, so a stale autosave can never erase it, and works with no profile yet.
   *  Rejects with the API error (409 when the list is full). Keeps the profile alert in step. */
  avoidCompany(company: string): Promise<UserProfile> {
    return this.#writeApart(() => api.excludeCompany(company));
  }

  /** Stop avoiding a company. Resolves null when the user has no profile at all. */
  unavoidCompany(company: string): Promise<UserProfile | null> {
    return this.#writeApart(() => api.restoreCompany(company));
  }

  /** Follow or stop following one exact job title. Like the companies, its own endpoint, and
   *  it works with no profile yet. Keeps the profile alert in step. */
  setTitle(title: string, on: boolean): Promise<UserProfile> {
    return this.#writeApart(async (gen) => {
      const current = await this.#fresh(gen);
      return api.putProfileTitles(withValue(current?.titles ?? [], title, on));
    });
  }

  /** A write through a list's own endpoint (the companies, the titles), applied and then
   *  followed by the profile alert. */
  #writeApart<T extends UserProfile | null>(write: (gen: number) => Promise<T>): Promise<T> {
    return this.#write(async (gen) => {
      const row = await write(gen);
      this.#keep(gen, row);
      if (gen === this.generation) {
        // The alert reads the updated store. A sync failure must not undo a saved preference.
        try {
          const { syncProfileAlert } = await import('#lib/profileAlertSync.js');
          if (gen === this.generation) await syncProfileAlert();
        } catch {
          // Best effort, as for a profile save.
        }
      }
      return row;
    });
  }

  /** Add or drop one specialization — what the Roles card writes. */
  setSpecialization(value: string, on: boolean): Promise<UserProfile> {
    return this.#edit((p) => ({ specializations: withValue(p.specializations, value, on) }));
  }

  /** Add or drop one desired level — what the Roles card's Level row writes. */
  setSeniority(value: string, on: boolean): Promise<UserProfile> {
    return this.#edit((p) => ({ seniorities: withValue(p.seniorities, value, on) }));
  }

  /** Add or drop one preferred posting language. */
  setJobLanguage(code: string, on: boolean): Promise<UserProfile> {
    return this.#edit((p) => ({ job_languages: withValue(p.job_languages ?? [], code, on) }));
  }

  /** Replace the location-preferences block — what the Location view writes on every change. */
  updateLocation(location: LocationPreferences | null): Promise<UserProfile> {
    return this.#edit(() => ({ location_preferences: location }));
  }

  /** See uploadCvIntoProfile. */
  uploadCv(input: File | string): Promise<ResumeProfile> {
    return this.#write(async (gen) => {
      const cv = await api.extractResumeProfile(input);
      if (cv.profile && gen === this.generation) await this.refresh();
      return cv;
    });
  }
}

export const profileStore = new ProfileStore();

/** Upload a CV through POST /me/resume/extract, then read back the profile the server filled
 *  from it (a signed-in upload adds the CV's roles and skills, or creates the profile), so the
 *  page shows them. */
export function uploadCvIntoProfile(input: File | string): Promise<ResumeProfile> {
  return profileStore.uploadCv(input);
}
