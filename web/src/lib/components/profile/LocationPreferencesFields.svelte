<script lang="ts">
  // The "where & how I want to work" fields of the Location view. This component owns no
  // persistence itself: each answer goes to `onEdit` as a change to make to what is saved, and
  // comes back in `fields`.
  import { COUNTRY_OPTIONS, countryLabel, REGION_OPTIONS, WORK_MODE_OPTIONS } from '#lib/facets.js';
  import { searchCities } from '#lib/facetOptions.js';
  import {
    asksReach,
    asksRelocation,
    derivedBase,
    withWorkFormat,
    type LocationEdit,
    type LocationFields,
  } from '#lib/profileLocation.js';
  import type { DerivedLocation } from '#lib/types.js';
  import { withValue } from '#lib/values.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { t } from '#lib/i18n/t.js';
  import { messages } from './LocationPreferencesFields.messages';
  import CityCombobox from '../CityCombobox.svelte';
  import RemoteSearchSelect from '../facets/RemoteSearchSelect.svelte';
  import SearchSelect from '../facets/SearchSelect.svelte';

  const s = $derived(t(messages, locale()));

  let {
    fields,
    derivedLocation = null,
    onEdit,
  }: {
    /** The answers as saved, with those given here that are still to be saved. */
    fields: LocationFields;
    derivedLocation?: DerivedLocation | null;
    onEdit: (edit: LocationEdit) => void;
  } = $props();

  // "Where you're based": one combined search field (city + country in one pick, like a
  // maps-style autocomplete) instead of a country dropdown beside a separate city search
  // — picking a result sets both at once. The base changes only when a place is chosen or
  // the field is left empty: half-typed text is not where anyone lives.
  const baseText = ({ baseCity, baseCountry }: Pick<LocationFields, 'baseCity' | 'baseCountry'>) =>
    [baseCity, baseCountry && countryLabel(baseCountry)].filter(Boolean).join(', ');
  const savedBase = $derived(baseText(fields));
  // What is being typed over it, if anything. It reads `savedBase` only to be reset by it: a base
  // saved meanwhile, here or in another tab, takes the place of this text.
  let typing = $derived.by<string | undefined>(() => void savedBase);

  // Until the user has said where they are, the field offers what their CV was read to say, so
  // that they confirm a fact rather than retype it. It never replaces a saved base, a country or
  // a city alone included, nor what is being typed, and does not come back once taken out here.
  const cvBase = $derived(derivedBase(derivedLocation));
  let takenOut = $state(false);
  const offered = $derived(savedBase || typing !== undefined || takenOut ? null : cvBase);
  const form = $derived({ ...fields, ...offered });
  const baseQuery = $derived(typing ?? baseText(form));
  const uid = $props.id();
  const baseInputId = `${uid}-base`;

  function setBase(baseCity: string, baseCountry: string) {
    change((f) => ({ ...f, baseCity, baseCountry }));
  }

  function onNoPlace() {
    const emptied = !baseQuery.trim();
    typing = undefined;
    if (!emptied) return;
    takenOut = true;
    if (savedBase) setBase('', '');
  }

  /** Give one answer. The base offered beside it is on screen and not saved, so it goes along. */
  function change(edit: LocationEdit) {
    const base = offered;
    onEdit((f) => edit({ ...f, ...(!baseText(f) && base) }));
  }

  // Work format gates the two "where would you take work" sub-forms (asksReach,
  // asksRelocation). The physical BASE is deliberately not among them — see
  // buildLocationPreferences's doc comment for why.
  function toggleFormat(format: string) {
    const on = !form.workModes.includes(format);
    change((f) => withWorkFormat(f, format, on));
  }

  /** What a list does with a value clicked in it. A click in the reach is an answer to it, also
   *  when it leaves it empty, unless another tab has hidden that question. */
  function toggleIn(list: 'remoteRegions' | 'remoteCountries' | 'relocRegions' | 'relocCountries' | 'relocCities') {
    const inReach = list === 'remoteRegions' || list === 'remoteCountries';
    return (value: string) => {
      const on = !form[list].includes(value);
      change((f) => ({
        ...f,
        [list]: withValue(f[list], value, on),
        reachAsked: f.reachAsked || (inReach && asksReach(f.workModes)),
      }));
    };
  }

  function pillCls(active: boolean): string {
    return active
      ? 'rounded-full bg-brand px-3 py-1 text-sm font-medium text-brand-foreground'
      : 'rounded-full border border-border px-3 py-1 text-sm transition-colors hover:border-brand/60';
  }
</script>

{#snippet regionPills(selected: string[], onToggle: (v: string) => void)}
  <div class="flex flex-wrap gap-1.5">
    {#each REGION_OPTIONS as opt (opt.value)}
      <button
        type="button"
        aria-pressed={selected.includes(opt.value)}
        onclick={() => onToggle(opt.value)}
        class={pillCls(selected.includes(opt.value))}
      >
        {opt.label}
      </button>
    {/each}
  </div>
{/snippet}

{#snippet geoReach(
  regions: string[],
  onRegion: (v: string) => void,
  countries: string[],
  onCountry: (v: string) => void,
)}
  {@render regionPills(regions, onRegion)}
  <SearchSelect
    options={COUNTRY_OPTIONS}
    include={countries}
    placeholder={s.addCountries}
    onToggle={onCountry}
    cap={8}
    clearOnSelect
  />
{/snippet}

<div class="flex flex-col gap-4">
  <span class="text-xs text-muted-foreground">{s.hint}</span>

  <!-- Work format -->
  <div class="flex flex-col gap-1.5">
    <span class="text-xs font-medium text-muted-foreground">{s.workFormat}</span>
    <div class="flex flex-wrap gap-1.5">
      {#each WORK_MODE_OPTIONS as opt (opt.value)}
        <button
          type="button"
          aria-pressed={form.workModes.includes(opt.value)}
          onclick={() => toggleFormat(opt.value)}
          class={pillCls(form.workModes.includes(opt.value))}
        >
          {opt.label}
        </button>
      {/each}
    </div>
  </div>

  <!-- Where you are now. Asked of EVERY user, whatever work formats they accept: it is a
       fact about the person, not a preference, and it is what the visa-sponsorship and
       onsite-country checks compare a job against. One combined field — city and country
       in a single pick — instead of a country dropdown beside a separate city search. -->
  <div class="flex flex-col gap-1.5">
    <label for={baseInputId} class="text-xs font-medium text-muted-foreground">{s.whereBased}</label>
    <CityCombobox
      id={baseInputId}
      bind:value={() => baseQuery, (text) => (typing = text)}
      placeholder={s.cityOrCountry}
      home={fields.baseCountry || cvBase.baseCountry}
      onPick={(place) => setBase(place.city, place.country)}
      {onNoPlace}
    />
  </div>

  <!-- How far work may be: remote work's reach, or any work's while no format is picked. -->
  {#if asksReach(form.workModes)}
    <div class="flex flex-col gap-1.5">
      <span class="text-xs font-medium text-muted-foreground">
        {form.workModes.length === 0 ? s.anyFormatReach : s.remoteReach}
      </span>
      {@render geoReach(
        form.remoteRegions,
        toggleIn('remoteRegions'),
        form.remoteCountries,
        toggleIn('remoteCountries'),
      )}
    </div>
  {/if}

  <!-- Relocation — only meaningful for someone who would take physical work. -->
  {#if asksRelocation(form.workModes)}
    <div class="flex flex-col gap-2">
      <label class="flex items-center gap-2 text-sm">
        <input
          type="checkbox"
          checked={form.relocOpen}
          onchange={(e) => {
            const relocOpen = e.currentTarget.checked;
            change((f) => ({ ...f, relocOpen }));
          }}
          class="size-4 rounded border-input"
        />
        {s.openToRelocation}
      </label>
      {#if form.relocOpen}
        <span class="text-xs font-medium text-muted-foreground">{s.relocateWhere}</span>
        {@render geoReach(form.relocRegions, toggleIn('relocRegions'), form.relocCountries, toggleIn('relocCountries'))}
        <RemoteSearchSelect
          search={(q) => searchCities(q)}
          include={form.relocCities}
          onToggle={toggleIn('relocCities')}
          fallbackLabel={(v) => v}
          placeholder={s.addCity}
          clearOnSelect
        />
      {/if}
    </div>
  {/if}
</div>
