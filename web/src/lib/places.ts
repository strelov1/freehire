// What someone types into a "city or country" field, matched to a place: a country by its
// name, a city by the server's dictionary (/geo/cities), which holds cities only and finds
// them by how a name starts.
import { api } from './api';
import { cityKey } from './cityKey';
import { COUNTRY_ALIASES } from './facetCountries';
import { COUNTRY_OPTIONS, countryLabel } from './facets';

/** A city in a country, or a country alone (`city` is empty). */
export interface Place {
  city: string;
  country: string;
  label: string;
}

const COUNTRIES: Place[] = COUNTRY_OPTIONS.map(({ value, label }) => ({ city: '', country: value, label }));
const COUNTRY_KEYS = new Map(
  COUNTRIES.map((c) => [c.country, [c.label, ...(COUNTRY_ALIASES[c.country] ?? [])].map(cityKey)]),
);
/** The names a place goes by, as `cityKey` writes them. */
const keysOf = (p: Place): string[] => (p.city ? [cityKey(p.city)] : (COUNTRY_KEYS.get(p.country) ?? []));

/** The places `text` may mean, countries first, then cities with those in the `home` country
 *  on top, and the one it names in full, if it does: "Lisbon", "Lisbon, Portugal" and
 *  "Portugal" name a place, "Lisb" only suggests one. */
export async function searchPlaces(text: string, home = ''): Promise<{ places: Place[]; named?: Place }> {
  // "City, Country" with anything between, such as LinkedIn's "Austin, Texas, United States".
  const [name = '', ...rest] = text.split(',').map((part) => part.trim());
  const key = cityKey(name);
  const suffix = cityKey(rest.at(-1) ?? '');
  const within = COUNTRIES.find((c) => keysOf(c).includes(suffix))?.country;

  const countries = suffix ? [] : COUNTRIES.filter((c) => keysOf(c).some((k) => ` ${k}`.includes(` ${key}`)));
  const rows = await api.searchCities(name, within).catch(() => []);
  const cities = rows
    .map((r) => ({ city: r.value, country: r.country, label: `${r.value}, ${countryLabel(r.country)}` }))
    .sort((a, b) => Number(b.country === home) - Number(a.country === home));
  const places = [...countries, ...cities];

  // "Austin, TX": which Austin is a guess, so it stays a suggestion.
  if (suffix && !within) return { places };
  const exact = places.find((p) => keysOf(p).includes(key));
  // A local name: the server matches "Lisboa" and answers "Lisbon". Its lone answer to a word
  // that is no place can be odd ("none" finds Richmond), so the country has to agree. The
  // start of the answer itself ("Lisbo") is a name still being typed.
  const [lone] = places.length === 1 ? cities : [];
  const local = lone?.country === (within ?? home) && !cityKey(lone.city).startsWith(key) ? lone : undefined;
  return { places, named: exact ?? local };
}
