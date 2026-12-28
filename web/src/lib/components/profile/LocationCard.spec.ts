import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { SaveStatus } from '#lib/saveStatus.svelte.js';
import { serialQueue } from '#lib/serialQueue.js';
import type { DerivedLocation, LocationPreferences, UserProfile } from '#lib/types.js';
import LocationCard from './LocationCard.svelte';

type Block = LocationPreferences | null;

const mock = vi.hoisted(() => ({ searchCities: vi.fn(), updateLocation: vi.fn() }));
vi.mock('$app/state', () => ({ page: { data: { locale: 'en' }, url: new URL('http://localhost/') } }));
vi.mock('#lib/api.js', () => ({ api: { searchCities: mock.searchCities }, ApiError: class extends Error {} }));
vi.mock('#lib/profile.svelte.js', () => ({ profileStore: { updateLocation: mock.updateLocation } }));

const block = (over: Partial<LocationPreferences> = {}): LocationPreferences => ({
  work_modes: [],
  remote: {},
  base: {},
  relocation: { open: false },
  ...over,
});
/** What onboarding saves for "I want a job in Portugal". */
const portugal = block({ remote: { countries: ['pt'] }, base: { country: 'pt' } });
const spain = { ...portugal, remote: { countries: ['es'] } };
const anywhere = block({ base: { country: 'pt' } });
const onsite = block({ work_modes: ['onsite'], base: { country: 'pt' } });
const berlin: DerivedLocation = { countries: ['de'], regions: [], cities: ['Berlin'] };

/** The block as the server keeps it: without the empty lists. */
const kept = (next: Block): Block =>
  JSON.parse(JSON.stringify(next, (_, value) => (Array.isArray(value) && value.length === 0 ? undefined : value)));

/** The card on a page over the row the server holds. Its saves change that row one at a time, and
 *  so does `elsewhere`, as another tab or a CV would; the page shows the row again after each save
 *  made here, or when `reread`. */
function card(saved: Block, derived: DerivedLocation | null = null) {
  let row = { location_preferences: kept(saved), derived_location: derived } as UserProfile;
  const status = new SaveStatus();
  const { rerender } = render(LocationCard, { props: { profile: row, status } });
  const reread = () => rerender({ profile: { ...row } });
  const write = async (edit: (stored: Block) => Block) => {
    await new Promise((read) => setTimeout(read));
    row = { ...row, location_preferences: kept(edit(row.location_preferences)) };
    await reread();
    return row;
  };
  const inTurn = serialQueue();
  mock.updateLocation.mockImplementation((edit) => inTurn(() => write(edit)));
  const button = (name: string) => screen.getByRole('button', { name });
  return {
    status,
    reread,
    /** Run `meanwhile` once the next save has reached the server, and before its answer comes. */
    during: (meanwhile: () => Promise<unknown>) =>
      mock.updateLocation.mockImplementationOnce((edit) =>
        inTurn(async () => {
          const answer = await write(edit);
          await meanwhile();
          return answer;
        }),
      ),
    stored: () => row.location_preferences,
    elsewhere: (change: { location_preferences?: Block; derived_location?: DerivedLocation }) =>
      (row = { ...row, ...change }),
    base: screen.getByRole<HTMLInputElement>('combobox', { name: "Where you're based" }),
    picked: (name: string) => button(name).getAttribute('aria-pressed') === 'true',
    pick: async (name: string) => {
      await fireEvent.click(button(name));
      await vi.waitFor(() => expect(status.saving).toBe(false));
    },
  };
}
const offline = () => mock.updateLocation.mockRejectedValueOnce(new Error('offline'));

beforeEach(() => {
  mock.searchCities.mockReset().mockResolvedValue([]);
  mock.updateLocation.mockReset();
});
afterEach(cleanup);

describe('the place card open in two tabs', () => {
  it('saves the answer given here, over a row saved in another tab since', async () => {
    const { elsewhere, pick, picked, stored } = card(portugal);
    elsewhere({ location_preferences: { ...portugal, work_modes: ['remote'], base: { country: 'es' } } });
    await pick('On-site');
    expect(stored()).toEqual({ ...portugal, work_modes: ['remote', 'onsite'], base: { country: 'es' } });
    expect(picked('Remote')).toBe(true);
  });

  it('keeps an answer whose save failed, for Retry or the next save, beside what was saved elsewhere', async () => {
    const { elsewhere, pick, picked, reread, status, stored } = card(portugal);
    offline();
    await pick('Hybrid');
    expect(status.state).toBe('error');

    elsewhere({ location_preferences: { ...portugal, work_modes: ['remote'] } });
    await reread();
    expect(picked('Hybrid')).toBe(true);
    expect(picked('Remote')).toBe(true);

    await status.retry();
    expect(stored()?.work_modes).toEqual(['remote', 'hybrid']);

    offline();
    await pick('On-site');
    await pick('Remote');
    expect(stored()?.work_modes).toEqual(['hybrid', 'onsite']);
  });

  it('saves an answer given while the one before it is being saved', async () => {
    const { during, pick, status, stored } = card(portugal);
    during(() => fireEvent.click(screen.getByRole('button', { name: 'Hybrid' })));
    await pick('Remote');
    await vi.waitFor(() => expect(status.state).toBe('saved'));
    expect(stored()?.work_modes).toEqual(['remote', 'hybrid']);
  });

  it('shows the answers cleared in another tab', async () => {
    const { elsewhere, pick, picked, reread } = card(null);
    await pick('Remote');
    elsewhere({ location_preferences: null });
    await reread();
    expect(picked('Remote')).toBe(false);
  });

  it.each([
    { change: 'home stated', shown: { ...onsite, base: {} }, saved: onsite, home: 'pt' },
    { change: 'home moved', shown: onsite, saved: { ...onsite, base: { country: 'es' } }, home: 'es' },
    {
      change: 'the other format dropped',
      shown: { ...onsite, work_modes: ['onsite', 'hybrid'] },
      saved: onsite,
      home: 'pt',
    },
  ])('keeps the search at home when the last format goes, with $change in another tab', async (tabs) => {
    const { elsewhere, pick, stored } = card(tabs.shown);
    elsewhere({ location_preferences: tabs.saved });
    await pick('On-site');
    expect(stored()?.work_modes).toBeUndefined();
    expect(stored()?.remote).toEqual({ countries: [tabs.home] });
  });

  it('leaves a reach given elsewhere alone when on-site work goes here', async () => {
    const { elsewhere, pick, stored } = card(onsite);
    elsewhere({ location_preferences: { ...onsite, work_modes: ['onsite', 'remote'] } });
    await pick('On-site');
    expect(stored()).toEqual({ ...onsite, work_modes: ['remote'] });
  });

  it('shows what another tab saved, around the place being typed', async () => {
    const { base, elsewhere, picked, reread } = card(portugal);
    await fireEvent.input(base, { target: { value: 'Lis' } });
    elsewhere({ location_preferences: { ...portugal, work_modes: ['remote'] } });
    await reread();
    expect(picked('Remote')).toBe(true);
    expect(base.value).toBe('Lis');

    elsewhere({ location_preferences: { ...portugal, base: { country: 'es', city: 'Madrid' } } });
    await reread();
    expect(base.value).toBe('Madrid, Spain');
  });

  it('forgets the place typed here once another one is shown in its field', async () => {
    mock.searchCities.mockResolvedValue([{ value: 'Berlin', country: 'de' }]);
    const { base, elsewhere, reread } = card(portugal);
    await fireEvent.input(base, { target: { value: 'Berlin' } });
    await screen.findByRole('option', { name: 'Berlin, Germany' });

    elsewhere({ location_preferences: { ...portugal, base: { country: 'es', city: 'Madrid' } } });
    await reread();
    expect(base.value).toBe('Madrid, Spain');
    expect(screen.queryByRole('listbox')).toBeNull();
    await fireEvent.keyDown(base, { key: 'Enter' });
    await fireEvent.blur(base);
    expect(mock.updateLocation).not.toHaveBeenCalled();
    expect(base.value).toBe('Madrid, Spain');
  });
});

// The reach is asked of no format and of remote work, relocation of physical work. The server keeps
// no answer to a question that the formats hide.
describe('an answer that the formats hide', () => {
  const both = { ...onsite, work_modes: ['onsite', 'hybrid'] };

  it.each([{ back: true }, { back: false }])('comes back after another tab hid it (seen here: $back)', async (tab) => {
    const reach = card(portugal);
    reach.elsewhere({ location_preferences: onsite });
    if (tab.back) await reach.reread();
    await reach.pick('Remote');
    expect(reach.stored()?.remote).toEqual({ countries: ['pt'] });
    cleanup();

    const relocation = { open: true, cities: ['Berlin'] };
    const move = card(block({ work_modes: ['remote', 'onsite'], relocation }));
    move.elsewhere({ location_preferences: block({ work_modes: ['remote'] }) });
    if (tab.back) await move.reread();
    await move.pick('Hybrid');
    expect(move.stored()?.relocation).toEqual(relocation);
  });

  it('comes back after both tabs picked a format', async () => {
    const { elsewhere, pick, reread, stored } = card(portugal);
    await pick('On-site');
    elsewhere({ location_preferences: both });
    await reread();
    await pick('Remote');
    expect(stored()?.remote).toEqual({ countries: ['pt'] });
  });

  it('comes back as the server had it, when only the server had one', async () => {
    const { pick, stored } = card({ ...onsite, remote: { countries: ['pt'] } });
    await pick('Hybrid');
    await pick('Remote');
    expect(stored()?.remote).toEqual({ countries: ['pt'] });
  });

  it.each([{ failing: true }, { failing: false }])(
    'comes back as another tab changed it, when a format is tried and taken back (failing: $failing)',
    async ({ failing }) => {
      const { elsewhere, pick, reread, stored } = card(portugal);
      if (!failing) elsewhere({ location_preferences: spain });
      else offline();
      await pick('On-site');
      if (failing) {
        elsewhere({ location_preferences: spain });
        await reread();
      }
      await pick('On-site');
      expect(stored()?.remote).toEqual(spain.remote);
    },
  );

  it('comes back as it was last seen here', async () => {
    const { elsewhere, pick, reread, stored } = card({ ...portugal, work_modes: ['onsite', 'remote'] });
    await pick('Remote');
    elsewhere({ location_preferences: { ...spain, work_modes: ['onsite', 'remote'] } });
    await reread();
    elsewhere({ location_preferences: onsite });
    await reread();
    await pick('Remote');
    expect(stored()?.remote).toEqual(spain.remote);
  });

  it('is still "anywhere" once the last format goes', async () => {
    const { elsewhere, pick, reread, stored } = card(anywhere);
    await pick('On-site');
    elsewhere({ location_preferences: { ...both, base: { country: 'pt', city: 'Lisbon' } } });
    await reread();
    await pick('On-site');
    await pick('Hybrid');
    expect(stored()).toEqual({ ...anywhere, work_modes: undefined, base: { country: 'pt', city: 'Lisbon' } });
  });

  // The other tab may have named a place before that, and the server forgot it.
  it.each([{ shown: anywhere }, { shown: { ...anywhere, work_modes: ['remote'] } }])(
    'is not "anywhere" once another tab hid it, but home',
    async ({ shown }) => {
      const { elsewhere, pick, reread, stored } = card(shown);
      elsewhere({ location_preferences: onsite });
      await reread();
      await pick('On-site');
      expect(stored()?.remote).toEqual({ countries: ['pt'] });
    },
  );

  it('is not "anywhere" either when its last place is taken out after another tab hid it', async () => {
    const { elsewhere, pick, stored } = card({
      ...onsite,
      work_modes: ['onsite', 'remote'],
      remote: { regions: ['eu'] },
    });
    elsewhere({ location_preferences: onsite });
    await pick('Europe');
    await pick('On-site');
    expect(stored()?.remote).toEqual({ countries: ['pt'] });
  });
});

describe('a place typed in full, with another one shown before its search answers', () => {
  async function typed() {
    let answer!: (rows: { value: string; country: string }[]) => void;
    mock.searchCities.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    const tab = card(portugal);
    await fireEvent.input(tab.base, { target: { value: 'Berlin' } });
    await fireEvent.blur(tab.base);
    tab.elsewhere({ location_preferences: { ...portugal, base: { country: 'es', city: 'Madrid' } } });
    await tab.pick('Remote');
    expect(tab.base.value).toBe('Madrid, Spain');
    return { ...tab, answer: () => answer([{ value: 'Berlin', country: 'de' }]) };
  }

  it('is saved, since the field was left', async () => {
    const { answer, base, stored } = await typed();
    answer();
    await waitFor(() => expect(stored()?.base).toEqual({ country: 'de', city: 'Berlin' }));
    expect(base.value).toBe('Berlin, Germany');
  });

  it('is forgotten once the field is entered again', async () => {
    const { answer, base, stored } = await typed();
    await fireEvent.focus(base);
    answer();
    await new Promise((resolve) => setTimeout(resolve));
    await fireEvent.blur(base);
    expect(base.value).toBe('Madrid, Spain');
    expect(stored()?.base).toEqual({ country: 'es', city: 'Madrid' });
  });
});

describe('the place a CV was read to say', () => {
  const paris: DerivedLocation = { countries: ['fr'], regions: [], cities: ['Paris'] };

  it('is saved with the first answer given beside it, and not before', async () => {
    const { base, elsewhere, pick, stored } = card(null);
    elsewhere({ derived_location: berlin });
    await pick('Remote');
    expect(stored()?.base).toEqual({});
    await waitFor(() => expect(base.value).toBe('Berlin, Germany'));
    await pick('Hybrid');
    expect(stored()?.base).toEqual({ country: 'de', city: 'Berlin' });
  });

  it.each([
    { offered: null, read: berlin, base: {} },
    { offered: berlin, read: paris, base: { country: 'de', city: 'Berlin' } },
  ])('is the one that was on screen when a save failed, not one read since', async ({ offered, read, base }) => {
    const { elsewhere, pick, reread, status, stored } = card(null, offered);
    offline();
    await pick('Remote');
    elsewhere({ derived_location: read });
    await reread();
    await status.retry();
    expect(stored()?.base).toEqual(base);
  });

  it('gives way to a place stated in another tab', async () => {
    const { base, elsewhere, pick, stored } = card(null, berlin);
    elsewhere({ location_preferences: portugal });
    await pick('Remote');
    expect(stored()?.base).toEqual({ country: 'pt' });
    expect(base.value).toBe('Portugal');
  });

  it('does not put back a place taken out in another tab', async () => {
    const { elsewhere, pick, stored } = card(portugal, berlin);
    elsewhere({ location_preferences: { ...portugal, base: {} } });
    await pick('Remote');
    expect(stored()?.base).toEqual({});
  });

  it('saves nothing when it is taken out unsaved, and stays out', async () => {
    const { base, pick, stored } = card(null, berlin);
    await fireEvent.input(base, { target: { value: '' } });
    await fireEvent.blur(base);
    expect(base.value).toBe('');
    expect(mock.updateLocation).not.toHaveBeenCalled();
    await pick('Remote');
    expect(stored()?.base).toEqual({});
  });

  it('stays out once the field was emptied here, though a CV is read only then', async () => {
    const { base, elsewhere, pick, reread, stored } = card(portugal);
    await fireEvent.input(base, { target: { value: '' } });
    await fireEvent.blur(base);
    await waitFor(() => expect(stored()?.base).toEqual({}));
    elsewhere({ derived_location: berlin });
    await reread();
    expect(base.value).toBe('');
    await pick('Hybrid');
    expect(stored()?.base).toEqual({});
  });

  it('does not replace the text being typed, nor is saved behind it', async () => {
    const { base, elsewhere, pick, reread, stored } = card(null);
    await fireEvent.input(base, { target: { value: 'Lisb' } });
    elsewhere({ derived_location: berlin });
    await reread();
    expect(base.value).toBe('Lisb');
    await pick('Remote');
    expect(stored()?.base).toEqual({});
  });

  it('is saved when it is picked from the list', async () => {
    mock.searchCities.mockResolvedValue([{ value: 'Berlin', country: 'de' }]);
    const { base, stored } = card(null, berlin);
    await fireEvent.input(base, { target: { value: 'Berlin' } });
    await fireEvent.mouseDown(await screen.findByRole('option', { name: 'Berlin, Germany' }));
    await waitFor(() => expect(stored()?.base).toEqual({ country: 'de', city: 'Berlin' }));
  });
});
