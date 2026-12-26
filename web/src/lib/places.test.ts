import { beforeEach, describe, expect, it, vi } from 'vitest';
import { searchPlaces } from './places';

const { searchCities } = vi.hoisted(() => ({ searchCities: vi.fn() }));
vi.mock('./api', () => ({ api: { searchCities } }));

/** What /geo/cities answers: "City/country" rows, most populous first. */
function answer(...rows: string[]) {
  searchCities.mockResolvedValue(
    rows.map((row) => {
      const [value, country] = row.split('/');
      return { value, country };
    }),
  );
}
const labels = async (text: string, home?: string) => (await searchPlaces(text, home)).places.map((p) => p.label);
const named = async (text: string, home?: string) => (await searchPlaces(text, home)).named?.label;

beforeEach(() => {
  searchCities.mockReset();
  answer();
});

describe('searchPlaces', () => {
  it('suggests countries before cities, by how a word of the name starts', async () => {
    answer('Portugalete/es');
    expect(await labels('Portugal')).toEqual(['Portugal', 'Portugalete, Spain']);
    answer();
    expect(await labels('korea')).toEqual(['North Korea', 'South Korea']);
  });

  it('knows a country by the name people use for it', async () => {
    expect(await named('USA')).toBe('United States');
    expect(await named('uk')).toBe('United Kingdom');
    expect(await named('Turkey')).toBe('Türkiye');
    expect(await named('turkiye')).toBe('Türkiye');
  });

  it('searches the city alone, inside the country the text ends with', async () => {
    answer('Lisbon/pt');
    expect(await named('Lisbon, Portugal')).toBe('Lisbon, Portugal');
    expect(searchCities).toHaveBeenLastCalledWith('Lisbon', 'pt');

    // How LinkedIn writes a place.
    answer('Austin/us');
    expect(await named('Austin, Texas, United States')).toBe('Austin, United States');
    expect(searchCities).toHaveBeenLastCalledWith('Austin', 'us');
  });

  it('names a place by its whole name only, whatever its accents and rank', async () => {
    answer('Porto Alegre/br', 'Porto/pt');
    expect(await named('porto')).toBe('Porto, Portugal');
    expect(await named('Port')).toBeUndefined();
    answer('São Paulo/br', 'São Paulo de Olivença/br');
    expect(await named('Sao Paulo')).toBe('São Paulo, Brazil');
  });

  it('takes the lone match for a local name when the country agrees', async () => {
    answer('Lisbon/pt');
    expect(await named('Lisboa', 'pt')).toBe('Lisbon, Portugal');
    expect(await named('Lisboa, Portugal')).toBe('Lisbon, Portugal');
    answer('Richmond/us');
    expect(await named('none', 'pt')).toBeUndefined();
    expect(await named('none')).toBeUndefined();
  });

  it('does not decide on a name still being typed, even with one match', async () => {
    answer('Lisbon/pt');
    expect(await named('Lisbo', 'pt')).toBeUndefined();
    expect(await named('Lisbo, Portugal')).toBeUndefined();
    answer();
    expect(await named('Kazakh', 'kz')).toBeUndefined();
  });

  it('puts the known country first, so a shared name means the place there', async () => {
    answer('Valencia/ve', 'Valencia/es');
    expect(await named('Valencia')).toBe('Valencia, Venezuela');
    expect(await labels('Valencia', 'es')).toEqual(['Valencia, Spain', 'Valencia, Venezuela']);
    expect(await named('Valencia', 'es')).toBe('Valencia, Spain');
    answer('Portugalete/es');
    expect(await labels('Portugal', 'es')).toEqual(['Portugal', 'Portugalete, Spain']);
  });

  it('still suggests the city when what follows it is not a country, but does not decide', async () => {
    answer('Austin/us');
    expect(await searchPlaces('Austin, TX')).toEqual({
      places: [{ city: 'Austin', country: 'us', label: 'Austin, United States' }],
      named: undefined,
    });
  });

  it('keeps the countries when the city search fails', async () => {
    searchCities.mockRejectedValue(new Error('offline'));
    expect(await labels('Portugal')).toEqual(['Portugal']);
  });
});
