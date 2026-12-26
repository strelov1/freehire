import { describe, it, expect } from 'vitest';
import {
  buildLocationPreferences,
  derivedBase,
  locationFields,
  withWorkFormat,
  type LocationFields,
} from './profileLocation';

function fields(over: Partial<LocationFields> = {}): LocationFields {
  return {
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
    ...over,
  };
}

describe('buildLocationPreferences', () => {
  // The regression this module exists for. `base` is asked of every user now, so it can be
  // the ONLY thing they fill in — and the old emptiness proxy (no work modes → send null)
  // would throw it away, reproducing the exact data loss this change removes.
  it('keeps a base stated without any work format', () => {
    const loc = buildLocationPreferences(fields({ baseCountry: 'co', baseCity: 'Manizales' }));
    expect(loc).not.toBeNull();
    expect(loc?.base).toEqual({ country: 'co', city: 'Manizales' });
    expect(loc?.work_modes).toEqual([]);
  });

  it('keeps a base stated by a remote-only user', () => {
    const loc = buildLocationPreferences(fields({ workModes: ['remote'], baseCountry: 'co' }));
    expect(loc?.base.country).toBe('co');
  });

  it('still sends null when the user has stated nothing at all', () => {
    expect(buildLocationPreferences(fields())).toBeNull();
  });

  it('treats a whitespace-only base as nothing stated', () => {
    expect(buildLocationPreferences(fields({ baseCity: '   ' }))).toBeNull();
  });

  // No format picked means any format, and the reach still bounds the search. Onboarding saves
  // "I want a job in Portugal" this way, and the alert reads it.
  it('keeps the reach when no work format is picked', () => {
    const loc = buildLocationPreferences(fields({ remoteCountries: ['pt'], baseCountry: 'pt' }));
    expect(loc?.work_modes).toEqual([]);
    expect(loc?.remote).toEqual({ regions: [], countries: ['pt'] });
  });

  it('keeps a reach stated with neither a format nor a base', () => {
    expect(buildLocationPreferences(fields({ remoteRegions: ['eu'] }))?.remote).toEqual({
      regions: ['eu'],
      countries: [],
    });
  });

  // The other gate is unchanged: a sub-form the current work format hides must not save
  // its lingering draft.
  it('drops a remote reach drafted before remote was deselected', () => {
    const loc = buildLocationPreferences(
      fields({ workModes: ['onsite'], remoteRegions: ['latam'], baseCountry: 'br' }),
    );
    expect(loc?.remote).toEqual({});
  });

  it('drops relocation targets when the user is not open to relocating', () => {
    const loc = buildLocationPreferences(fields({ workModes: ['onsite'], relocOpen: false, relocCities: ['Berlin'] }));
    expect(loc?.relocation).toEqual({ open: false });
  });

  it('drops relocation targets for a user who takes no physical work', () => {
    const loc = buildLocationPreferences(fields({ workModes: ['remote'], relocOpen: true, relocCities: ['Berlin'] }));
    expect(loc?.relocation).toEqual({ open: false });
  });

  it('carries the full block for a user who states everything', () => {
    const loc = buildLocationPreferences(
      fields({
        workModes: ['remote', 'onsite'],
        remoteRegions: ['latam'],
        baseCountry: 'br',
        baseCity: 'Florianópolis',
        relocOpen: true,
        relocCities: ['Berlin'],
      }),
    );
    expect(loc?.remote).toEqual({ regions: ['latam'], countries: [] });
    expect(loc?.base).toEqual({ country: 'br', city: 'Florianópolis' });
    expect(loc?.relocation).toEqual({ open: true, regions: [], countries: [], cities: ['Berlin'] });
  });
});

describe('locationFields', () => {
  const everything = fields({
    workModes: ['remote', 'onsite'],
    remoteRegions: ['latam'],
    remoteCountries: ['pt'],
    reachAsked: true,
    baseCountry: 'br',
    baseCity: 'Florianópolis',
    relocOpen: true,
    relocRegions: ['eu'],
    relocCountries: ['de'],
    relocCities: ['Berlin'],
  });

  it('reads back what the form saved', () => {
    expect(locationFields(buildLocationPreferences(everything))).toEqual(everything);
    expect(locationFields(null)).toEqual(fields({ reachAsked: true }));
  });

  it('reads a row whose empty parts were never stored', () => {
    const row = { work_modes: ['onsite'] } as Parameters<typeof locationFields>[0];
    expect(locationFields(row)).toEqual(fields({ workModes: ['onsite'] }));
  });

  it.each([
    { hides: 'the reach', change: { workModes: ['onsite'], reachAsked: false } },
    { hides: 'relocation', change: { workModes: ['remote'] } },
    { hides: 'where to move', change: { relocOpen: false } },
  ])('takes an answer the block does not keep from those seen before: $hides', ({ change }) => {
    const answers = { ...everything, ...change };
    expect(locationFields(buildLocationPreferences(answers), everything)).toEqual(answers);
  });

  it('takes an answer the block does keep from the block, hidden or empty', () => {
    const hidden = { work_modes: ['onsite'], remote: { countries: ['es'] }, base: {}, relocation: { open: false } };
    expect(locationFields(hidden, everything)).toMatchObject({ remoteRegions: [], remoteCountries: ['es'] });
    expect(locationFields(null, everything)).toMatchObject({ remoteRegions: [], remoteCountries: [] });

    const move = { work_modes: ['remote'], remote: {}, base: {}, relocation: { open: true } };
    expect(locationFields(move, { ...everything, relocOpen: false })).toEqual(
      fields({ workModes: ['remote'], reachAsked: true, relocOpen: true }),
    );
  });
});

describe('an empty reach', () => {
  const isAnswer = (workModes: string[], seen?: Partial<LocationFields>) =>
    locationFields(buildLocationPreferences(fields({ workModes })), seen && fields(seen)).reachAsked;

  it('is the answer "anywhere" with no format picked, and beside remote work', () => {
    expect(isAnswer([])).toBe(true);
    expect(isAnswer(['remote'])).toBe(true);
    expect(isAnswer(['onsite'])).toBe(false);
  });

  it('is no answer beside remote work accepted since', () => {
    expect(isAnswer(['onsite', 'remote'], { workModes: ['onsite'] })).toBe(false);
  });

  it('is one still when it was hidden here, or another tab took out the place it named', () => {
    expect(isAnswer(['onsite'], { workModes: ['onsite'], reachAsked: true })).toBe(true);
    expect(isAnswer(['remote'], { workModes: ['remote'], remoteRegions: ['eu'] })).toBe(true);
  });

  it('is none any more when another tab has hidden it', () => {
    expect(isAnswer(['onsite'], { workModes: [], reachAsked: true })).toBe(false);
    expect(isAnswer(['onsite'], { workModes: ['remote'], reachAsked: true })).toBe(false);
  });
});

describe('derivedBase', () => {
  const read = (countries: string[], cities: string[]) => derivedBase({ countries, regions: [], cities });

  it('is the one country a CV names, with its one city', () => {
    expect(read(['de'], ['Berlin'])).toEqual({ baseCountry: 'de', baseCity: 'Berlin' });
    expect(read(['de'], ['Berlin', 'Bonn'])).toEqual({ baseCountry: 'de', baseCity: '' });
  });

  it('is empty when the CV names several countries, or none', () => {
    const none = { baseCountry: '', baseCity: '' };
    expect(read(['de', 'at'], ['Berlin'])).toEqual(none);
    expect(read([], ['Berlin'])).toEqual(none);
    expect(derivedBase(null)).toEqual(none);
  });
});

describe('withWorkFormat', () => {
  const onsite = fields({ workModes: ['onsite'], baseCountry: 'pt' });

  it('starts the reach at home once physical work goes, unless the reach was asked before', () => {
    expect(withWorkFormat(onsite, 'onsite', false)).toEqual({
      ...onsite,
      workModes: [],
      remoteCountries: ['pt'],
      reachAsked: true,
    });
    expect(withWorkFormat({ ...onsite, reachAsked: true }, 'onsite', false).remoteCountries).toEqual([]);
  });

  it('leaves the reach alone while a format stays, and when none was picked', () => {
    const both = { ...onsite, workModes: ['onsite', 'hybrid'] };
    expect(withWorkFormat(both, 'onsite', false)).toEqual({ ...both, workModes: ['hybrid'] });
    const none = { ...onsite, workModes: [], reachAsked: true };
    expect(withWorkFormat(none, 'onsite', false)).toEqual(none);
  });

  it('starts it there too after remote work was tried, but keeps a place named meanwhile', () => {
    const remote = withWorkFormat(onsite, 'remote', true);
    const dropBoth = (f: LocationFields) => withWorkFormat(withWorkFormat(f, 'remote', false), 'onsite', false);
    expect(dropBoth(remote)).toMatchObject({ remoteRegions: [], remoteCountries: ['pt'] });
    expect(dropBoth({ ...remote, remoteRegions: ['eu'] })).toMatchObject({
      remoteRegions: ['eu'],
      remoteCountries: [],
    });
  });

  it('changes nothing more when it is made twice', () => {
    const once = withWorkFormat(onsite, 'onsite', false);
    expect(withWorkFormat(once, 'onsite', false)).toEqual(once);
  });
});
