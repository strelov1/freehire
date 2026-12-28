<script lang="ts">
  import { Input } from '#lib/ui/index.js';
  import type { PeriodDate } from '#lib/types.js';

  // A work-history/CV period boundary: pick from the browser's native month calendar or
  // type the digits directly (both native `type="month"` behaviors), or fall back to a
  // bare year when the CV/candidate never states a month — `type="month"` cannot express
  // "year only" at all, so that precision needs its own control, not a blank month.
  let {
    value = $bindable(),
    placeholder = '',
    label,
  }: { value?: PeriodDate; placeholder?: string; label?: string } = $props();

  // A month control renders no placeholder at all, so the placeholder alone never names
  // the field on screen; the accessible name falls back to it only when no label is given.
  const accessibleName = $derived(label ?? (placeholder || undefined));

  let yearOnly = $state(value?.month === undefined && value?.year !== undefined);

  // The held date as the control writes it ("YYYY-MM" for a month). Computed rather than
  // stored, so switching modes or an external change to `value` never drifts out of sync with
  // the control.
  const held = $derived.by(() => {
    if (!value) return '';
    if (yearOnly) return String(value.year);
    return value.month === undefined ? '' : `${value.year}-${String(value.month).padStart(2, '0')}`;
  });
  // What is in the box. It differs from `held` only while a date is being typed.
  let text = $derived(held);

  // The server drops a date whose year is out of these (perioddate.Sanitize).
  const MIN_YEAR = 1900;
  const MAX_YEAR = 2100;

  /** The date in `raw`, once it is typed whole. While the year of June 2015 is typed over, a month
   *  control reports 0002-06, 0020-06 and 0201-06 first. */
  function parse(raw: string): PeriodDate | undefined {
    const year = Number(raw.slice(0, 4));
    const whole = yearOnly ? /^\d{4}$/ : /^\d{4}-\d{2}$/;
    if (!whole.test(raw) || year < MIN_YEAR || year > MAX_YEAR) return undefined;
    return yearOnly ? { year } : { year, month: Number(raw.slice(5)) };
  }

  function oninput(e: Event) {
    const { value: raw, validity } = e.currentTarget as HTMLInputElement;
    const date = parse(raw);
    // An emptied box is no date. One that reports nothing for part of a date says so (badInput).
    if (date || (!raw && !validity.badInput)) value = date;
  }

  // Left on part of a date, the box goes back to the one that is held, and would be saved.
  const onblur = () => (text = held);

  // Toggling drops the month: the two controls have no shared in-between state to
  // preserve, and a stale month surviving a switch to "year only" would round-trip back
  // as soon as the candidate toggled again.
  function toggleYearOnly() {
    yearOnly = !yearOnly;
    value = value?.year !== undefined ? { year: value.year } : undefined;
  }
</script>

<div class="flex flex-col gap-1">
  {#if yearOnly}
    <Input
      type="number"
      inputmode="numeric"
      min={MIN_YEAR}
      max={MAX_YEAR}
      class="w-full text-sm"
      {placeholder}
      aria-label={accessibleName}
      bind:value={text}
      {oninput}
      {onblur}
    />
  {:else}
    <Input
      type="month"
      class="w-full text-sm"
      {placeholder}
      aria-label={accessibleName}
      bind:value={text}
      {oninput}
      {onblur}
    />
  {/if}
  <button
    type="button"
    class="self-start text-xs text-muted-foreground underline-offset-2 hover:underline"
    onclick={toggleYearOnly}
  >
    {yearOnly ? 'I know the month' : "I don't remember the month"}
  </button>
</div>
