<script lang="ts">
  // A text field that suggests a country or "City, Country" as you type (searchPlaces). It
  // owns the typeahead — debounce, stale-response guard, ARIA combobox — and nothing else:
  // the text is `value` (bindable, so a value set from outside, such as a link prefill,
  // simply shows), and a chosen place is reported through `onPick`. Shared by the profile's
  // "where you're based" field, which keeps the place, and the employer vacancy form, which
  // keeps the text.
  import { onDestroy } from 'svelte';
  import { ComboboxNav } from '#lib/comboboxNav.svelte.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { t } from '#lib/i18n/t.js';
  import { searchPlaces, type Place } from '#lib/places.js';
  import { Input } from '#lib/ui/index.js';
  import { messages } from './CityCombobox.messages';

  let {
    id,
    value = $bindable(''),
    placeholder,
    home,
    onPick,
    onNoPlace,
  }: {
    id: string;
    value?: string;
    placeholder?: string;
    /** The country the person is known to be in: its places come first. */
    home?: string;
    onPick?: (place: Place) => void;
    /** Set by a field that keeps a place rather than text. Leaving it then picks the place
     *  the text names, and calls this when it names none, so the host can put its own back. */
    onNoPlace?: () => void;
  } = $props();

  const s = $derived(t(messages, locale()));

  let results = $state.raw<Place[]>([]);
  let loading = $state(false);
  // The place the text names in full, once its search has answered.
  let named: Place | undefined;
  // The text typed since the last pick, if any: the host may not keep it.
  let typed = $state<string>();
  // Whether the field was left while its search still ran: the answer settles it.
  let left = $state(false);
  // Whether Enter was pressed while the search still ran: the answer picks what the text names.
  let entered = false;
  let reqToken = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  // svelte-ignore state_referenced_locally
  const nav = new ComboboxNav({ id, items: () => results, loading: () => loading, pick });

  function dropSearch() {
    clearTimeout(timer);
    reqToken++;
    loading = false;
    named = undefined;
    entered = false;
  }
  // The host may be showing another form by the time the search answers.
  onDestroy(dropSearch);

  function handleInput() {
    dropSearch();
    nav.open = true;
    nav.active = -1;
    const q = value.trim();
    if (q.length < 2) {
      results = [];
      return;
    }
    loading = true;
    const mine = reqToken;
    timer = setTimeout(async () => {
      const found = await searchPlaces(q, home);
      if (mine !== reqToken) return;
      results = found.places;
      named = found.named;
      loading = false;
      nav.active = -1;
      if (left) settle();
      else if (entered && named) pick(named);
    }, 250);
  }

  function finish() {
    dropSearch();
    results = [];
    typed = undefined;
    nav.close();
  }

  // The host can put another text in the field meanwhile (a place saved in another tab). What
  // was typed is off the screen then, and must not be picked when the field is left. While the
  // field is already left, the typed place is the answer, and only waits for its search.
  $effect(() => {
    if (typed !== undefined && typed !== value && !left) finish();
  });

  function pick(place: Place) {
    finish();
    value = place.label;
    onPick?.(place);
  }

  function settle() {
    if (!onNoPlace || typed === undefined || loading) return;
    if (named) {
      pick(named);
    } else {
      finish();
      onNoPlace();
    }
  }

  function handleFocus() {
    left = false;
    if (value.trim().length >= 2) nav.open = true;
  }

  function handleBlur(e: FocusEvent) {
    setTimeout(nav.close, 120);
    // Switching to another window blurs the field too, but it keeps the focus: not left yet.
    if (document.activeElement === e.currentTarget) return;
    left = true;
    settle();
  }

  function handleKeydown(e: KeyboardEvent) {
    nav.onKeydown(e);
    // Enter on a name typed in full, with no suggestion highlighted, means that place.
    if (e.key !== 'Enter' || e.defaultPrevented || e.isComposing || !onNoPlace) return;
    if (named) pick(named);
    else entered = loading;
  }
</script>

<div class="relative">
  <Input
    {id}
    bind:value={() => value, (text = '') => (value = typed = text)}
    oninput={handleInput}
    onfocus={handleFocus}
    onblur={handleBlur}
    onkeydown={handleKeydown}
    {placeholder}
    autocomplete="off"
    role="combobox"
    aria-expanded={nav.listOpen}
    aria-controls={nav.listId}
    aria-autocomplete="list"
    aria-activedescendant={nav.activeDescendant}
    class="w-full"
  />
  {#if nav.listOpen}
    <ul
      id={nav.listId}
      role="listbox"
      class="absolute inset-x-0 top-full z-10 mt-1 max-h-60 overflow-y-auto rounded-md border border-border bg-popover p-1 shadow-lg"
    >
      {#if loading && results.length === 0}
        <li role="option" aria-selected="false" aria-disabled="true" class="px-2 py-1.5 text-sm text-muted-foreground">
          {s.searching}
        </li>
      {/if}
      {#each results as place, i (place.label)}
        <!-- mousedown (not click) so the pick lands before the input's blur closes the
             list; tabindex -1 keeps the rows out of the Tab order. -->
        <li
          id={nav.optionId(i)}
          role="option"
          tabindex="-1"
          aria-selected={nav.active === i}
          onmouseenter={() => (nav.active = i)}
          onmousedown={(e) => {
            e.preventDefault();
            pick(place);
          }}
          class="flex w-full cursor-pointer items-center rounded-md px-2 py-1.5 text-left text-sm hover:bg-accent {nav.active ===
          i
            ? 'bg-accent'
            : ''}"
        >
          {place.label}
        </li>
      {/each}
    </ul>
  {/if}
</div>
