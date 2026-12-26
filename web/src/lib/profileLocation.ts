import type { LocationPreferences } from './types';

/** The flat form fields the profile editor holds while the user edits the location block. */
export interface LocationFields {
  workModes: string[];
  remoteRegions: string[];
  remoteCountries: string[];
  baseCountry: string;
  baseCity: string;
  relocOpen: boolean;
  relocRegions: string[];
  relocCountries: string[];
  relocCities: string[];
}

/** Whether these work formats ask how far work may be. No format picked means any format, so
 *  it is asked then too: the reach alone bounds the search, which is how onboarding saves
 *  "I want a job in Portugal". */
export function asksReach(workModes: string[]): boolean {
  return workModes.length === 0 || workModes.includes('remote');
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
  const statesReach = f.remoteRegions.length > 0 || f.remoteCountries.length > 0;

  if (f.workModes.length === 0 && !statesReach && !baseCountry && !baseCity) return null;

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
