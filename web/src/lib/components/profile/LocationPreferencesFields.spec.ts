import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import type { DerivedLocation, LocationPreferences } from '#lib/types.js';
import LocationPreferencesFields from './LocationPreferencesFields.svelte';

const { searchCities } = vi.hoisted(() => ({ searchCities: vi.fn() }));

vi.mock('#lib/api.js', () => ({ api: { searchCities } }));

vi.mock('$app/state', () => ({
  page: { data: { locale: 'ru' }, url: new URL('http://localhost/') },
}));

describe('LocationPreferencesFields', () => {
  it('renders its own strings in the resolved locale, leaving facet labels untranslated', () => {
    render(LocationPreferencesFields, {
      props: { value: null, derivedLocation: null, onChange: vi.fn() },
    });

    // The component's own prose renders in Russian.
    expect(screen.getByText('Только для настройки фильтров вакансий — необязательно.')).toBeTruthy();
    expect(screen.getByText('Формат работы')).toBeTruthy();
    expect(screen.getByText('Где вы базируетесь')).toBeTruthy();
    expect(screen.getByPlaceholderText('Город или страна')).toBeTruthy();
    expect(screen.getByText('Где вы согласны работать (пусто = где угодно)')).toBeTruthy();

    // Facet dictionary values (WORK_MODE_OPTIONS) are untouched by this catalog — they
    // stay in whatever the dictionary itself is written in.
    expect(screen.getByText('Remote')).toBeTruthy();
  });

  it('renders the relocation section strings in Russian once relocation is open', () => {
    // wantsPhysical (onsite/hybrid) gates the relocation block, and relocOpen seeds
    // it expanded — the only way to reach "Open to relocation", "Where you'd
    // relocate", and the "Add a city" picker without simulating a click first.
    render(LocationPreferencesFields, {
      props: {
        value: {
          work_modes: ['onsite'],
          remote: {},
          base: {},
          relocation: { open: true },
        },
        derivedLocation: null,
        onChange: vi.fn(),
      },
    });

    expect(screen.getByText('Готов(а) к переезду')).toBeTruthy();
    expect(screen.getByText('Куда вы готовы переехать (пусто = куда угодно)')).toBeTruthy();
    expect(screen.getByPlaceholderText('Добавить город')).toBeTruthy();
  });

  it('labels the where-based combobox and picks a place with ArrowDown + Enter', async () => {
    searchCities.mockReset().mockResolvedValue([{ value: 'Berlin', country: 'de' }]);
    const onChange = vi.fn();
    render(LocationPreferencesFields, {
      props: { value: null, derivedLocation: null, onChange },
    });

    const input = screen.getByRole('combobox', { name: 'Где вы базируетесь' });
    await fireEvent.input(input, { target: { value: 'Berl' } });
    const option = await screen.findByRole('option', { name: /Berlin/ });

    await fireEvent.keyDown(input, { key: 'ArrowDown' });
    expect(input.getAttribute('aria-activedescendant')).toBe(option.id);

    await fireEvent.keyDown(input, { key: 'Enter' });
    expect(screen.queryByRole('listbox')).toBeNull();
    expect(onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ base: expect.objectContaining({ city: 'Berlin', country: 'de' }) }),
    );
  });

  it('closes the where-based list on Escape', async () => {
    searchCities.mockReset().mockResolvedValue([{ value: 'Berlin', country: 'de' }]);
    render(LocationPreferencesFields, {
      props: { value: null, derivedLocation: null, onChange: vi.fn() },
    });

    const input = screen.getByRole('combobox', { name: 'Где вы базируетесь' });
    await fireEvent.input(input, { target: { value: 'Ber' } });
    await screen.findByRole('option', { name: /Berlin/ });

    await fireEvent.keyDown(input, { key: 'Escape' });
    expect(screen.queryByRole('listbox')).toBeNull();
    expect((input as HTMLInputElement).value).toBe('Ber');
  });

  it('shows a saved country-only base, which is what onboarding writes', () => {
    render(LocationPreferencesFields, {
      props: {
        value: { work_modes: ['remote'], remote: {}, base: { country: 'br' }, relocation: { open: false } },
        derivedLocation: null,
        onChange: vi.fn(),
      },
    });

    const input = screen.getByRole('combobox', { name: 'Где вы базируетесь' }) as HTMLInputElement;
    expect(input.value).toBe('Brazil');
  });

  it('shows a CV-derived country before saving it with the next change', async () => {
    const onChange = vi.fn();
    render(LocationPreferencesFields, {
      props: { value: null, derivedLocation: { countries: ['de'], regions: [], cities: [] }, onChange },
    });

    const input = screen.getByRole('combobox', { name: 'Где вы базируетесь' }) as HTMLInputElement;
    expect(input.value).toBe('Germany');

    await fireEvent.click(screen.getByText('Remote'));
    expect(onChange.mock.lastCall?.[0]?.base?.country).toBe('de');
  });
});

/** The card over a saved block: what it last handed to `onChange`, and its base field. */
function card(value: LocationPreferences | null, derivedLocation: DerivedLocation | null = null) {
  const onChange = vi.fn<(next: LocationPreferences | null) => void>();
  const { unmount } = render(LocationPreferencesFields, { props: { value, derivedLocation, onChange } });
  const base = screen.getByRole<HTMLInputElement>('combobox', { name: 'Где вы базируетесь' });
  return {
    onChange,
    base,
    saved: () => onChange.mock.lastCall?.[0],
    format: (name: string) => screen.getByRole('button', { name }),
    type: (text: string) => fireEvent.input(base, { target: { value: text } }),
    unmount,
  };
}

const block = (over: Partial<LocationPreferences>): LocationPreferences => ({
  work_modes: [],
  remote: {},
  base: {},
  relocation: { open: false },
  ...over,
});
/** What onboarding saves for "I want a job in Portugal". */
const portugal = block({ remote: { countries: ['pt'] }, base: { country: 'pt' } });

describe('where to take work, with no format picked', () => {
  it('shows the country onboarding saved, and keeps it when a format is tried and dropped', async () => {
    const { format, saved } = card(portugal);
    expect(screen.getByRole('button', { name: 'Portugal' }).getAttribute('aria-pressed')).toBe('true');

    await fireEvent.click(format('On-site'));
    expect(format('On-site').getAttribute('aria-pressed')).toBe('true');
    expect(saved()?.base.country).toBe('pt');

    await fireEvent.click(format('On-site'));
    expect(saved()?.work_modes).toEqual([]);
    expect(saved()?.remote.countries).toEqual(['pt']);
  });

  it('starts at home when physical work is dropped, which is where that work was', async () => {
    const { format, saved } = card(block({ work_modes: ['onsite'], base: { country: 'pt', city: 'Lisbon' } }));
    await fireEvent.click(format('On-site'));
    expect(saved()?.remote.countries).toEqual(['pt']);
  });

  it('keeps "anywhere" when a format is picked and dropped by mistake', async () => {
    const { format, saved } = card(block({ base: { country: 'pt' } }));
    await fireEvent.click(format('Hybrid'));
    await fireEvent.click(format('Hybrid'));
    expect(saved()?.remote.countries).toEqual([]);
  });

  it('keeps "anywhere" once the card has shown it, though home is named only after that', async () => {
    searchCities.mockReset().mockResolvedValue([]);
    const { format, saved, type } = card(block({ work_modes: ['onsite'] }));
    await fireEvent.click(format('On-site'));
    await type('Portugal');
    await fireEvent.mouseDown(await screen.findByRole('option', { name: 'Portugal' }));
    await fireEvent.click(format('On-site'));
    await fireEvent.click(format('On-site'));
    expect(saved()?.base.country).toBe('pt');
    expect(saved()?.remote.countries).toEqual([]);
  });

  it('does not bring home back once it was taken out of the reach', async () => {
    const { format, saved } = card(block({ work_modes: ['onsite'], base: { country: 'pt' } }));
    await fireEvent.click(format('On-site'));
    await fireEvent.click(screen.getByRole('button', { name: 'Portugal' }));
    await fireEvent.click(format('On-site'));
    await fireEvent.click(format('On-site'));
    expect(saved()?.remote.countries).toEqual([]);
  });
});

describe('the where-based field', () => {
  it('saves nothing while a new place is being typed', async () => {
    searchCities.mockReset().mockResolvedValue([]);
    const { onChange, type } = card(portugal);
    await type('Li');
    await type('');
    expect(onChange).not.toHaveBeenCalled();
  });

  it('saves a country picked from the list', async () => {
    searchCities.mockReset().mockResolvedValue([{ value: 'Portugalete', country: 'es' }]);
    const { base, saved, type } = card(block({ base: { city: 'Berlin', country: 'de' } }));
    await type('Portugal');
    await fireEvent.mouseDown(await screen.findByRole('option', { name: 'Portugal' }));
    expect(base.value).toBe('Portugal');
    expect(saved()?.base).toEqual({ country: 'pt', city: undefined });
  });

  it('saves a place typed in full when the field is left, even before the search answers', async () => {
    searchCities.mockReset().mockResolvedValue([{ value: 'Lisbon', country: 'pt' }]);
    const { base, saved, type } = card(null);
    await type('Lisbon, Portugal');
    await fireEvent.blur(base);
    await waitFor(() => expect(saved()?.base).toEqual({ country: 'pt', city: 'Lisbon' }));
    expect(base.value).toBe('Lisbon, Portugal');
  });

  it('saves it on Enter too', async () => {
    searchCities.mockReset().mockResolvedValue([{ value: 'Porto', country: 'pt' }]);
    const { base, saved, type } = card(portugal);
    await type('Porto');
    await screen.findByRole('option', { name: 'Porto, Portugal' });
    await fireEvent.keyDown(base, { key: 'Enter' });
    expect(saved()?.base).toEqual({ country: 'pt', city: 'Porto' });
  });

  it('saves it on Enter pressed before the search answers', async () => {
    searchCities.mockReset().mockResolvedValue([{ value: 'Porto', country: 'pt' }]);
    const { base, saved, type } = card(portugal);
    await type('Porto');
    await fireEvent.keyDown(base, { key: 'Enter' });
    await waitFor(() => expect(saved()?.base).toEqual({ country: 'pt', city: 'Porto' }));
  });

  it('only suggests for a name typed in part, Enter or not', async () => {
    searchCities.mockReset().mockResolvedValue([{ value: 'Porto', country: 'pt' }]);
    const { base, onChange, type } = card(portugal);
    await type('Por');
    await fireEvent.keyDown(base, { key: 'Enter' });
    await screen.findByRole('option', { name: 'Porto, Portugal' });
    expect(base.value).toBe('Por');
    expect(onChange).not.toHaveBeenCalled();
  });

  it('goes back to the saved place when it is left on text that names none', async () => {
    searchCities.mockReset().mockResolvedValue([]);
    const { base, onChange, type } = card(portugal);
    await type('Somewhere warm');
    await fireEvent.blur(base);
    await waitFor(() => expect(base.value).toBe('Portugal'));
    expect(onChange).not.toHaveBeenCalled();
  });

  it('clears the place when it is left empty', async () => {
    const { base, saved, type } = card(portugal);
    await type('');
    await fireEvent.blur(base);
    expect(saved()?.base).toEqual({ country: undefined, city: undefined });
    expect(saved()?.remote.countries).toEqual(['pt']);
  });

  it('keeps a country chosen alone when the CV names a city', async () => {
    const { base, format, saved } = card(portugal, { countries: ['de'], regions: [], cities: ['Berlin'] });
    expect(base.value).toBe('Portugal');
    await fireEvent.click(format('Remote'));
    expect(saved()?.base).toEqual({ country: 'pt', city: undefined });
  });

  it('saves nothing once the form is gone, though its search answers later', async () => {
    let answer!: (rows: { value: string; country: string }[]) => void;
    searchCities.mockReset().mockReturnValue(new Promise((resolve) => (answer = resolve)));
    const { base, onChange, type, unmount } = card(portugal);
    await type('Porto');
    await fireEvent.blur(base);
    await waitFor(() => expect(searchCities).toHaveBeenCalled());
    unmount();
    answer([{ value: 'Porto', country: 'pt' }]);
    await new Promise((resolve) => setTimeout(resolve));
    expect(onChange).not.toHaveBeenCalled();
  });

  it('does not save a CV-derived place just because the field was visited', async () => {
    const { base, onChange } = card(null, { countries: ['de'], regions: [], cities: ['Berlin'] });
    expect(base.value).toBe('Berlin, Germany');
    await fireEvent.focus(base);
    await fireEvent.blur(base);
    expect(onChange).not.toHaveBeenCalled();
  });
});
