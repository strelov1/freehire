<script lang="ts">
  // The "where & how I want to work" fields, shared by the set-up form (ProfileForm, where
  // they're part of one batched Save) and the Location view (where each change autosaves
  // immediately, the same way the Skills view's chips do). This component owns no
  // persistence itself — every edit recomputes the whole block and hands it to `onChange`;
  // the caller decides whether that means "buffer until Save" or "write it now".
  import { COUNTRY_OPTIONS, countryLabel, REGION_OPTIONS, WORK_MODE_OPTIONS } from '#lib/facets.js';
  import { searchCities } from '#lib/facetOptions.js';
  import { asksReach, asksRelocation, buildLocationPreferences } from '#lib/profileLocation.js';
  import type { DerivedLocation, LocationPreferences } from '#lib/types.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { t } from '#lib/i18n/t.js';
  import { messages } from './LocationPreferencesFields.messages';
  import CityCombobox from '../CityCombobox.svelte';
  import RemoteSearchSelect from '../facets/RemoteSearchSelect.svelte';
  import SearchSelect from '../facets/SearchSelect.svelte';

  const s = $derived(t(messages, locale()));

  let {
    value,
    derivedLocation = null,
    onChange,
  }: {
    value: LocationPreferences | null;
    derivedLocation?: DerivedLocation | null;
    onChange: (next: LocationPreferences | null) => void;
  } = $props();

  // Seeded once from the incoming value — the caller keys this component on profile
  // identity (or mounts it fresh inside a popover), so a genuinely different value means a
  // remount, not a live reseed that would clobber an in-progress edit.
  // svelte-ignore state_referenced_locally
  let workModes = $state.raw<string[]>(value?.work_modes ?? []);
  // Optional chaining past `value?.`: the block is stored whole as JSONB and echoed back
  // verbatim (see internal/userprofile/location.go), so a row written before a sub-object
  // existed in the schema can still lack it entirely.
  // svelte-ignore state_referenced_locally
  let remoteRegions = $state.raw<string[]>(value?.remote?.regions ?? []);
  // svelte-ignore state_referenced_locally
  let remoteCountries = $state.raw<string[]>(value?.remote?.countries ?? []);
  // Where the user IS. Seeded from what they stated, falling back to what their CV was read
  // to say — so someone who has uploaded a CV confirms a fact rather than retyping it. The
  // derivation only ever fills an UNSTATED base: a saved one always wins, a country alone
  // included, and an ambiguous derivation (more than one country) offers nothing rather than
  // guessing.
  // svelte-ignore state_referenced_locally
  const derived0 = value?.base?.country ? null : derivedLocation;
  const derivedCountry = (derived0?.countries.length === 1 ? derived0.countries[0] : '') ?? '';
  const derivedCity = (derived0?.cities.length === 1 ? derived0.cities[0] : '') ?? '';
  // svelte-ignore state_referenced_locally
  let baseCountry = $state<string>(value?.base?.country ?? derivedCountry);
  // svelte-ignore state_referenced_locally
  let baseCity = $state<string>(value?.base?.city ?? derivedCity);
  // svelte-ignore state_referenced_locally
  let relocOpen = $state<boolean>(value?.relocation?.open ?? false);
  // svelte-ignore state_referenced_locally
  let relocRegions = $state.raw<string[]>(value?.relocation?.regions ?? []);
  // svelte-ignore state_referenced_locally
  let relocCountries = $state.raw<string[]>(value?.relocation?.countries ?? []);
  // svelte-ignore state_referenced_locally
  let relocCities = $state.raw<string[]>(value?.relocation?.cities ?? []);

  // "Where you're based": one combined search field (city + country in one pick, like a
  // maps-style autocomplete) instead of a country dropdown beside a separate city search
  // — picking a result sets both at once. The base changes only when a place is chosen or
  // the field is left empty: half-typed text is not where anyone lives.
  const baseText = () => [baseCity, baseCountry && countryLabel(baseCountry)].filter(Boolean).join(', ');
  let baseQuery = $state(baseText());
  // Per instance — ProfileForm and the Location view can both be mounted.
  const baseId = $props.id();
  const baseInputId = `${baseId}-base`;

  function setBase(city: string, country: string) {
    baseCity = city;
    baseCountry = country;
    emit();
  }

  function onNoPlace() {
    if (!baseQuery.trim() && (baseCity || baseCountry)) setBase('', '');
    baseQuery = baseText();
  }

  // Work format gates the two "where would you take work" sub-forms (asksReach,
  // asksRelocation). Hidden fields linger in local state (re-selecting the format restores
  // the draft) but are not saved — buildLocationPreferences reads the same gates.
  //
  // The physical BASE is deliberately not among them — see buildLocationPreferences's doc
  // comment for why.

  // Whether an empty reach is an answer ("anywhere"). For someone who opened the card with
  // physical work only it was never asked, until they edit it.
  // svelte-ignore state_referenced_locally
  let reachStated = asksReach(workModes) || remoteRegions.length > 0 || remoteCountries.length > 0;

  function toggleFormat(mode: string) {
    workModes = toggleIn(workModes, mode);
    // Physical work was bounded by home. Dropping the last format must not open the search
    // to the whole world, so the reach starts there. With no home known it starts empty, and
    // from here on the card shows it, so it counts as answered.
    if (workModes.length === 0 && !reachStated) {
      if (baseCountry) remoteCountries = [baseCountry];
      reachStated = true;
    }
    emit();
  }

  function toggleIn(list: string[], v: string): string[] {
    return list.includes(v) ? list.filter((x) => x !== v) : [...list, v];
  }

  function pillCls(active: boolean): string {
    return active
      ? 'rounded-full bg-brand px-3 py-1 text-sm font-medium text-brand-foreground'
      : 'rounded-full border border-border px-3 py-1 text-sm transition-colors hover:border-brand/60';
  }

  function emit() {
    onChange(
      buildLocationPreferences({
        workModes,
        remoteRegions,
        remoteCountries,
        baseCountry,
        baseCity,
        relocOpen,
        relocRegions,
        relocCountries,
        relocCities,
      }),
    );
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
          aria-pressed={workModes.includes(opt.value)}
          onclick={() => toggleFormat(opt.value)}
          class={pillCls(workModes.includes(opt.value))}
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
      bind:value={baseQuery}
      placeholder={s.cityOrCountry}
      home={baseCountry}
      onPick={(place) => setBase(place.city, place.country)}
      {onNoPlace}
    />
  </div>

  <!-- How far work may be: remote work's reach, or any work's while no format is picked. -->
  {#if asksReach(workModes)}
    <div class="flex flex-col gap-1.5">
      <span class="text-xs font-medium text-muted-foreground">
        {workModes.length === 0 ? s.anyFormatReach : s.remoteReach}
      </span>
      {@render geoReach(
        remoteRegions,
        (v) => {
          remoteRegions = toggleIn(remoteRegions, v);
          reachStated = true;
          emit();
        },
        remoteCountries,
        (v) => {
          remoteCountries = toggleIn(remoteCountries, v);
          reachStated = true;
          emit();
        },
      )}
    </div>
  {/if}

  <!-- Relocation — only meaningful for someone who would take physical work. -->
  {#if asksRelocation(workModes)}
    <div class="flex flex-col gap-2">
      <label class="flex items-center gap-2 text-sm">
        <input
          type="checkbox"
          checked={relocOpen}
          onchange={(e) => {
            relocOpen = e.currentTarget.checked;
            emit();
          }}
          class="size-4 rounded border-input"
        />
        {s.openToRelocation}
      </label>
      {#if relocOpen}
        <span class="text-xs font-medium text-muted-foreground">{s.relocateWhere}</span>
        {@render geoReach(
          relocRegions,
          (v) => {
            relocRegions = toggleIn(relocRegions, v);
            emit();
          },
          relocCountries,
          (v) => {
            relocCountries = toggleIn(relocCountries, v);
            emit();
          },
        )}
        <RemoteSearchSelect
          search={(q) => searchCities(q)}
          include={relocCities}
          onToggle={(v) => {
            relocCities = toggleIn(relocCities, v);
            emit();
          }}
          fallbackLabel={(v) => v}
          placeholder={s.addCity}
          clearOnSelect
        />
      {/if}
    </div>
  {/if}
</div>
