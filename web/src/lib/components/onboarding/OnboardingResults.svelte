<script lang="ts">
  // The onboarding's results, beside the panel that drives them: every match the search
  // returned, each with its fit and the skills behind it — the ones the visitor has and
  // the ones the job asks for that they do not. The jobs are public postings — never
  // blurred or held back behind sign-up. Every figure is the one the server answered: the
  // count is the search's own total and the window the one searched. A search in flight
  // dims the list it will replace.
  import { resolve } from '$app/paths';
  import { ArrowRight, Check } from '@lucide/svelte';
  import { workArrangement } from '#lib/enrichment.js';
  import { countryLabel } from '#lib/facets.js';
  import { haveChipClass, missingChipClass } from '#lib/jobMatch.js';
  import { companyLogoUrl } from '#lib/logo.js';
  import { FIRST_WINDOW_DAYS, skillFit } from '#lib/onboardingFlow.js';
  import type { Job, OnboardingMatch } from '#lib/types.js';
  import { Button, EntityLogo, Skeleton } from '#lib/ui/index.js';
  import { timeAgo } from '#lib/utils.js';

  let {
    matches,
    total,
    days,
    widened,
    skills,
    query,
    searching,
    searched,
    error,
    onretry,
  }: {
    matches: OnboardingMatch[];
    total: number;
    /** The window searched, in days. */
    days: number;
    /** The first window found nothing, so `days` is the wider one. */
    widened: boolean;
    /** The panel's skills; without them the jobs carry no match figure. */
    skills: string[];
    /** The jobs-search query the matches were found under; the feed link opens it. */
    query: string;
    searching: boolean;
    /** A search has answered at least once. */
    searched: boolean;
    error: string | null;
    onretry: () => void;
  } = $props();

  const MAX_MISSING = 3;
  const ranked = $derived(skills.length > 0);

  const found = $derived(
    total > 0
      ? `${total.toLocaleString('en')} open ${total === 1 ? 'job fits' : 'jobs fit'} you`
      : 'No open jobs for this yet',
  );
  const windowLine = $derived(
    widened
      ? `Nothing was posted in the last ${FIRST_WINDOW_DAYS} days, so these are from the last ${days}.`
      : `${ranked ? 'Ranked by fit · ' : ''}posted in the last ${days} days.`,
  );
  const feedHref = $derived(`${resolve('/jobs')}?${query}`);

  /** Company · where (the work mode, else the first country) · how long ago. */
  function meta(job: Job): string {
    const where = workArrangement(job) ?? (job.countries?.[0] ? countryLabel(job.countries[0]) : null);
    return [job.company, where, timeAgo(job.posted_at ?? job.created_at, 'en')].filter(Boolean).join(' · ');
  }
</script>

<section aria-label="Matching jobs" aria-busy={searching} class="flex flex-col gap-3">
  {#if !searched && !error}
    <div class="flex flex-col gap-2" aria-live="polite">
      <p class="text-sm text-muted-foreground">Finding the jobs that fit…</p>
      {#each [0, 1, 2] as i (i)}
        <Skeleton class="h-20 w-full rounded-xl" />
      {/each}
    </div>
  {:else}
    <header class={['flex flex-col gap-0.5', error && 'hidden']}>
      <h2 class="text-xl font-semibold tracking-tight sm:text-2xl" aria-live="polite">{found}</h2>
      <p class="text-sm text-muted-foreground">{windowLine}</p>
    </header>

    {#if error}
      <div class="flex flex-wrap items-center gap-3 text-sm" role="alert">
        <p class="text-destructive">{error}</p>
        <Button variant="outline" size="sm" onclick={onretry}>Try again</Button>
      </div>
    {/if}

    {#if error}
      <!-- The list on screen answered the panel before the edit; it is not shown as this one's. -->
    {:else if matches.length > 0}
      <ul class={['flex flex-col gap-2 transition-opacity', searching && 'opacity-60']}>
        {#each matches as m (m.job.public_slug)}
          {@const fit = skillFit(m.job.skills, skills)}
          <li class="flex gap-3 rounded-xl border border-border bg-card p-3">
            <EntityLogo
              name={m.job.company}
              src={companyLogoUrl(m.job.company) ?? undefined}
              size="sm"
              shape="square"
              class="shrink-0"
            />
            <div class="flex min-w-0 flex-1 flex-col gap-1.5">
              <div class="flex items-start gap-3">
                <div class="min-w-0 flex-1">
                  <a
                    href={resolve('/jobs/[slug]', { slug: m.job.public_slug })}
                    target="_blank"
                    rel="noopener"
                    class="line-clamp-2 text-sm font-semibold hover:underline"
                  >
                    {m.job.title}
                  </a>
                  <p class="line-clamp-1 text-xs text-muted-foreground">{meta(m.job)}</p>
                </div>
                {#if ranked}
                  <span class="shrink-0 text-right leading-none">
                    <span class="text-lg font-semibold tabular-nums">{m.match_percent}%</span>
                    <span class="block text-xs text-muted-foreground">fit</span>
                  </span>
                {/if}
              </div>
              {#if ranked && (fit.matched.length > 0 || fit.missing.length > 0)}
                <ul class="flex flex-wrap gap-1" aria-label="Skills">
                  {#each fit.matched as s (s)}
                    <li class={haveChipClass}><Check class="size-3" aria-label="You have" />{s}</li>
                  {/each}
                  {#each fit.missing.slice(0, MAX_MISSING) as s (s)}
                    <li class={missingChipClass}><span class="sr-only">Missing:</span>{s}</li>
                  {/each}
                  {#if fit.missing.length > MAX_MISSING}
                    <li class="px-1 text-xs text-muted-foreground">+{fit.missing.length - MAX_MISSING} more</li>
                  {/if}
                </ul>
              {/if}
            </div>
          </li>
        {/each}
      </ul>
      <!-- eslint-disable svelte/no-navigation-without-resolve -- the feed route, resolved, with the searched query appended -->
      <a
        href={feedHref}
        target="_blank"
        rel="noopener"
        class="inline-flex items-center gap-1 self-end text-sm font-medium text-brand-strong underline-offset-4 hover:underline"
      >
        See all {total.toLocaleString('en')} in the feed
        <ArrowRight class="size-3.5" aria-hidden="true" />
      </a><!-- eslint-enable svelte/no-navigation-without-resolve -->
    {:else}
      <p class="text-sm text-muted-foreground">
        A broader answer finds more — try another place, another role or a lower minimum pay.
      </p>
    {/if}
  {/if}
</section>
