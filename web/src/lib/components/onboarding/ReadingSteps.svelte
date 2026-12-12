<script lang="ts">
  // The wait while the onboarding reads a CV or a phrase: a checklist that ticks through
  // the work (#lib/onboardingReading holds the timing), the ATS platforms the search runs
  // over with the jobs each holds, a running count of jobs scanned, and the elapsed time.
  // The CV's skills and level show as soon as the dictionary half of the read is in; once
  // the full read lands, the greeting and experience join them until the page moves on to
  // the results. Every figure is a published one; nothing ticks after the answer.
  // Reduced motion keeps the ticks and drops the movement.
  import { onDestroy } from 'svelte';
  import { prefersReducedMotion } from 'svelte/motion';
  import { fly, scale as pop } from 'svelte/transition';
  import { Check, LoaderCircle } from '@lucide/svelte';
  import {
    compactCount,
    currentStep,
    elapsedLabel,
    readingSteps,
    scanProgress,
    SCAN_STEP,
    type Platform,
    type ReadKind,
  } from '#lib/onboardingReading.js';
  import { categoryLabel, SENIORITY_LABELS, titleCase } from '#lib/labels.js';
  import type { OnboardingDictionaryParse, OnboardingParse } from '#lib/types.js';
  import { Chip } from '#lib/ui/index.js';

  let {
    kind,
    answered,
    parse,
    quick = null,
    totalJobs,
    platforms,
  }: {
    kind: ReadKind;
    /** The read has answered: every step is done. */
    answered: boolean;
    /** What a CV read found, shown once it lands; null for a phrase or until then. */
    parse: OnboardingParse | null;
    /** The dictionary half of a CV read (skills, level), shown before the full read lands. */
    quick?: OnboardingDictionaryParse | null;
    /** The catalogue's open jobs, when the snapshot measured them. */
    totalJobs: number | null;
    platforms: Platform[];
  } = $props();

  const started = Date.now();
  let now = $state(Date.now());
  const tick = setInterval(() => (now = Date.now()), 100);
  onDestroy(() => clearInterval(tick));

  const elapsed = $derived(now - started);
  const steps = $derived(readingSteps(kind));
  const current = $derived(currentStep(kind, elapsed, answered, quick != null));
  const scanIndex = $derived(steps.indexOf(SCAN_STEP));
  const progress = $derived(scanProgress(kind, elapsed, answered));
  const still = $derived(prefersReducedMotion.current);
  // Moving, the platforms come in one after another as the scan runs; still, all at once.
  const shown = $derived(still || progress >= 1 ? platforms.length : Math.ceil(progress * platforms.length));
  // Still, the count shows the total once the scan is done rather than climbing to it.
  const scanShare = $derived(still && progress < 1 ? 0 : progress);
  const scanned = $derived(totalJobs ? Math.round(totalJobs * scanShare) : 0);
  const motion = (ms: number) => (still ? 0 : ms);

  // What the read found so far: the full read once it is in, else its dictionary half.
  const found = $derived(answered && parse ? parse : quick);
  const level = $derived(
    [
      found?.seniority ? (SENIORITY_LABELS[found.seniority] ?? titleCase(found.seniority)) : '',
      found?.categories[0] ? categoryLabel(found.categories[0]) : '',
    ]
      .filter(Boolean)
      .join(' · '),
  );

  const years = $derived(
    parse && parse.total_years > 0
      ? `${parse.total_years} ${parse.total_years === 1 ? 'year' : 'years'} of experience`
      : '',
  );
  const companies = $derived.by(() => {
    const c = parse?.companies ?? [];
    if (c.length <= 2) return c.join(' and ');
    return `${c.slice(0, 2).join(', ')} and ${c.length - 2} more`;
  });
</script>

<div class="flex flex-col gap-3">
  <div class="flex items-baseline justify-between gap-3">
    <p class="text-sm font-semibold">
      {kind === 'phrase' ? 'Turning your words into a search' : 'Reading your CV'}
    </p>
    <span class="text-xs tabular-nums text-muted-foreground" aria-label="Elapsed time">{elapsedLabel(elapsed)}</span>
  </div>

  <ol class="flex flex-col gap-1.5" aria-label="Progress">
    {#each steps as label, i (label)}
      {@const done = i < current}
      {@const active = i === current}
      <li class={['flex items-center gap-2 text-sm', done || active ? 'text-foreground' : 'text-muted-foreground']}>
        {#if done}
          <Check class="size-4 shrink-0 text-success-strong" aria-label="Done" />
        {:else if active}
          <LoaderCircle
            class="size-4 shrink-0 animate-spin text-brand motion-reduce:animate-none"
            aria-label="In progress"
          />
        {:else}
          <span class="size-4 shrink-0 rounded-full border border-border" aria-hidden="true"></span>
        {/if}
        <span class={active ? 'font-medium' : ''}>{label}</span>
      </li>

      {#if i === scanIndex && i <= current && platforms.length > 0}
        <li class="ml-6 flex flex-col gap-1.5">
          <ul class="flex flex-wrap gap-1.5" aria-label="ATS platforms">
            {#each platforms.slice(0, shown) as p, j (p.key)}
              {@const ticked = still ? progress >= 1 : (j + 1) / platforms.length <= progress}
              <li in:fly={{ y: 6, duration: motion(200) }}>
                <Chip class="gap-1 tabular-nums">
                  {p.label} <span class="text-muted-foreground">{compactCount(p.jobs)}</span>
                  {#if ticked}<Check class="size-3 text-success-strong" aria-label="scanned" />{/if}
                </Chip>
              </li>
            {/each}
          </ul>
          {#if totalJobs}
            <p class="text-xs tabular-nums text-muted-foreground" aria-live="off">
              {scanned.toLocaleString('en')} of {totalJobs.toLocaleString('en')} open jobs scanned
            </p>
          {/if}
        </li>
      {/if}
    {/each}
  </ol>

  {#if found}
    <div class="flex flex-col gap-1.5 border-t border-border pt-3" aria-live="polite">
      {#if answered && parse}
        <p class="text-base font-semibold" in:fly={{ y: 6, duration: motion(200) }}>
          {parse.first_name ? `Hi ${parse.first_name}!` : 'Got it!'}
        </p>
      {/if}
      {#if level}
        <p class="text-sm font-medium" in:fly={{ y: 6, duration: motion(200) }}>{level}</p>
      {/if}
      {#if answered && (years || companies)}
        <p class="text-sm text-muted-foreground" in:fly={{ y: 6, duration: motion(200), delay: motion(200) }}>
          {[years, companies].filter(Boolean).join(' · ')}
        </p>
      {/if}
      {#if found.skills.length > 0}
        <ul class="flex flex-wrap gap-1.5" aria-label="Skills found">
          {#each found.skills.slice(0, 8) as skill, i (skill)}
            <li in:pop={{ start: 0.6, duration: motion(160), delay: motion(200 + i * 60) }}>
              <Chip variant="brand">{skill}</Chip>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  {/if}
</div>
