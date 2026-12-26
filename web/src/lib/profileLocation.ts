import type { DerivedLocation, LocationPreferences } from './types';
import { withValue } from './values';

/** The answers of the location block, flat, as the profile editor works with them. */
export interface LocationFields {
  workModes: string[];
  remoteRegions: string[];
  remoteCountries: string[];
  /** Whether an empty reach is an answer, "anywhere". If not, it was never asked for. */
  reachAsked: boolean;
  baseCountry: string;
  baseCity: string;
  relocOpen: boolean;
  relocRegions: string[];
  relocCountries: string[];
  relocCities: string[];
}

const NOTHING_SEEN: LocationFields = {
  workModes: [],
  remoteRegions: [],
  remoteCountries: [],
  reachAsked: false,
  baseCountry: '',
  baseCity: '',
  relocOpen: false,
  relocRegions: [],
  relocCountries: [],
  relocCities: [],
};

/** One answer given in the form, as a change to make to the answers saved by then: another tab
 *  may have changed them since the form was filled. Made twice, it must change nothing more,
 *  because a save that failed may have been stored all the same. */
export type LocationEdit = (saved: LocationFields) => LocationFields;

/** Whether these work formats ask how far work may be. No format picked means any format, so
 *  it is asked then too: the reach alone bounds the search, which is how onboarding saves
 *  "I want a job in Portugal". */
export function asksReach(workModes: string[]): boolean {
  return workModes.length === 0 || workModes.includes('remote');
}

/** Whether the reach names any place. */
function namesReach(f: Pick<LocationFields, 'remoteRegions' | 'remoteCountries'>): boolean {
  return f.remoteRegions.length > 0 || f.remoteCountries.length > 0;
}

/** Whether these work formats ask about relocation: only physical work has a place to move to. */
export function asksRelocation(workModes: string[]): boolean {
  return workModes.includes('onsite') || workModes.includes('hybrid');
}

/**
 * Reassemble the editor's flat fields into the saved location block, or null when the user
 * has stated nothing at all.
 *
 * Two gates, and the difference between them is the whole point:
 *
 * - The "where would you take work" sub-forms (remote reach, relocation targets) ARE gated
 *   on the accepted work formats (asksReach, asksRelocation). A hidden sub-form's lingering
 *   draft is not saved, so toggling a format off and saving does not silently keep its targets.
 * - `base` is NOT gated. Where someone lives is a fact about them, not a preference
 *   conditional on the arrangements they accept, and it matters most for a remote worker:
 *   it governs their right to work, their taxation, and their overlap with a team.
 *
 * The emptiness check has to respect both: having no work format is not having said nothing,
 * since the reach and the base are asked without one.
 */
export function buildLocationPreferences(f: LocationFields): LocationPreferences | null {
  const baseCountry = f.baseCountry.trim();
  const baseCity = f.baseCity.trim();

  if (f.workModes.length === 0 && !namesReach(f) && !baseCountry && !baseCity) return null;

  return {
    work_modes: f.workModes,
    remote: asksReach(f.workModes) ? { regions: f.remoteRegions, countries: f.remoteCountries } : {},
    base: { country: baseCountry || undefined, city: baseCity || undefined },
    relocation:
      asksRelocation(f.workModes) && f.relocOpen
        ? { open: true, regions: f.relocRegions, countries: f.relocCountries, cities: f.relocCities }
        : { open: false },
  };
}

/** The answers of a saved block, the reverse of buildLocationPreferences. A block keeps no answer
 *  to a question that its formats hide, so that one comes from `seen`: the answers as they were
 *  known here before. The block is stored whole as JSONB and echoed back verbatim (see
 *  internal/userprofile/location.go), so one written before a sub-object existed in the schema
 *  can still lack it entirely. */
export function locationFields(block: LocationPreferences | null, seen?: LocationFields): LocationFields {
  const workModes = block?.work_modes ?? [];
  const { regions: remoteRegions = [], countries: remoteCountries = [] } = block?.remote ?? {};
  const reach = { remoteRegions, remoteCountries };
  const {
    open: relocOpen = false,
    regions: relocRegions = [],
    countries: relocCountries = [],
    cities: relocCities = [],
  } = block?.relocation ?? {};
  const hasTargets = relocOpen || relocRegions.length + relocCountries.length + relocCities.length > 0;
  return {
    ...NOTHING_SEEN,
    ...seen,
    workModes,
    reachAsked: reachAsked(workModes, seen),
    baseCountry: block?.base?.country ?? '',
    baseCity: block?.base?.city ?? '',
    ...((asksReach(workModes) || namesReach(reach)) && reach),
    ...((asksRelocation(workModes) || relocOpen) && { relocOpen }),
    ...(hasTargets && { relocRegions, relocCountries, relocCities }),
  };
}

/** Whether an empty reach, beside these work formats, is the answer "anywhere". With no format
 *  picked it is, since the reach alone bounds the search then. Beside remote work it is too, but
 *  not when that was accepted since the card opened: trying a format is no answer, and taking out
 *  a place named there is one. And once another tab has hidden the reach it is not, since it may
 *  have changed there before that. */
function reachAsked(workModes: string[], seen?: LocationFields): boolean {
  if (workModes.length === 0) return true;
  if (!seen) return workModes.includes('remote');
  if (asksReach(seen.workModes) && !asksReach(workModes)) return false;
  return seen.reachAsked || namesReach(seen);
}

/** The base a CV was read to say. A CV that names several countries, or none, says no base:
 *  that would be a guess. */
export function derivedBase(derived: DerivedLocation | null): Pick<LocationFields, 'baseCountry' | 'baseCity'> {
  const baseCountry = onlyOne(derived?.countries);
  return { baseCountry, baseCity: baseCountry && onlyOne(derived?.cities) };
}

function onlyOne(list: string[] = []): string {
  return (list.length === 1 && list[0]) || '';
}

/** `f` with one work format accepted or dropped. Physical work was bounded by home, and dropping
 *  the last of it must not open the search to the whole world. So a reach that was never asked
 *  starts at home then. */
export function withWorkFormat(f: LocationFields, format: string, on: boolean): LocationFields {
  const workModes = withValue(f.workModes, format, on);
  const next = { ...f, workModes, reachAsked: f.reachAsked || workModes.length === 0 };
  if (workModes.length > 0 || f.reachAsked || namesReach(f) || !f.baseCountry) return next;
  return { ...next, remoteCountries: [f.baseCountry] };
}
