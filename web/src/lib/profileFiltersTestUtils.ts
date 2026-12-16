import type { LocationPreferences, UserProfile } from './types';

// Builders shared by profileFilters' tests.

// Build a UserProfile with just the fields the seeder reads.
export function mkProfile(
  specializations: string[],
  skills: string[],
  location: LocationPreferences | null = null,
  excludedSkills: string[] = [],
  excludedSources: string[] = [],
  excludedCompanies: string[] = [],
  titles: string[] = [],
): UserProfile {
  return {
    specializations,
    skills,
    seniorities: [],
    excluded_skills: excludedSkills,
    excluded_sources: excludedSources,
    excluded_companies: excludedCompanies,
    titles,
    job_languages: [],
    location_preferences: location,
    derived_location: null,
    cv: null,
    created_at: null,
    updated_at: null,
  };
}
