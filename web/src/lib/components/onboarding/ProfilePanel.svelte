<script lang="ts">
  // What we understood, as a panel of answers already given: role, level, skills, where and
  // an optional minimum pay, each filled from the CV (or the phrase) and tagged with where
  // it came from. Every edit goes to the page (`onedit`), which searches again. On a phone
  // the panel folds to one line with an Edit button, so the first job is in view.
  import { onMount } from 'svelte';
  import { Pencil, X } from '@lucide/svelte';
  import { SALARY_MAX, SALARY_STEP } from '#lib/filterControls.js';
  import {
    levelChoices,
    MAX_MATCH_SKILLS,
    panelSummary,
    payLabel,
    roleChoices,
    whereChoices,
    type Panel,
    type WhereId,
  } from '#lib/onboardingFlow.js';
  import { readLine, readTitle } from '#lib/onboardingRead.js';
  import type { OnboardingParse } from '#lib/types.js';
  import { Button, Input } from '#lib/ui/index.js';

  let {
    panel,
    parse,
    roleCounts,
    notApplied = [],
    disabled = false,
    onedit,
  }: {
    panel: Panel;
    /** The CV read, or null when the panel came from a phrase. */
    parse: OnboardingParse | null;
    /** Open jobs per category for the skills; until it arrives the roles are the source's own. */
    roleCounts?: Record<string, number>;
    /** What a phrase asked for that the panel cannot hold. */
    notApplied?: string[];
    /** While the account is being saved nothing changes. */
    disabled?: boolean;
    onedit: (patch: Partial<Panel>) => void;
  } = $props();

  let open = $state(false);
  let newSkill = $state('');
  // The match search ranks by at most this many skills.
  const full = $derived(panel.skills.length >= MAX_MATCH_SKILLS);

  const source = $derived(parse ? 'from your CV' : 'from your words');
  const roles = $derived(roleChoices(panel.role, parse?.categories ?? [], roleCounts));
  const levels = $derived(levelChoices(panel.level));
  const whereOptions = $derived(whereChoices(panel.country, panel.region));
  const summary = $derived(panelSummary(panel) || 'No preferences — the whole catalogue');
  const subtitle = $derived(readLine(parse));

  // The alias dictionary is ~20 kB, so it is fetched once the panel shows rather than with
  // the page; the add field waits for it. Should the fetch fail, a skill is taken as typed.
  let canonical = $state<((input: string) => string[]) | null>(null);
  onMount(() => {
    import('#lib/skillDictionary.js')
      .then((m) => (canonical = m.canonicalSkills))
      .catch(() => (canonical = (input) => [input.trim().toLowerCase()].filter(Boolean)));
  });

  function addSkill(e: SubmitEvent) {
    e.preventDefault();
    if (!canonical) return;
    const added = canonical(newSkill).filter((tag) => !panel.skills.includes(tag));
    newSkill = '';
    const room = MAX_MATCH_SKILLS - panel.skills.length;
    if (added.length > 0 && room > 0) onedit({ skills: [...panel.skills, ...added.slice(0, room)] });
  }

  function setPay(value: string) {
    const n = Number(value);
    onedit({ salaryMin: n > 0 ? n : null });
  }

  const pill = (on: boolean) => [
    'rounded-full border px-3 py-1 text-sm font-medium transition-colors active:translate-y-px disabled:opacity-50',
    on ? 'border-brand bg-brand text-brand-foreground' : 'border-border bg-card hover:bg-accent',
  ];
</script>

{#snippet label(text: string, tag?: string)}
  <div class="flex items-baseline justify-between gap-2">
    <h3 class="text-xs font-semibold tracking-wide text-muted-foreground uppercase">{text}</h3>
    {#if tag}
      <span class="rounded-full bg-brand-muted px-2 py-0.5 text-xs font-medium text-brand-strong">{tag}</span>
    {/if}
  </div>
{/snippet}

<section aria-label="What we understood" class="rounded-xl border border-border bg-card p-4">
  <!-- A phone sees one line and Edit; a desktop always sees the whole panel. -->
  <div class={['flex items-center gap-3 lg:hidden', open && 'hidden']}>
    <p class="min-w-0 flex-1 truncate text-sm font-medium" data-testid="panel-summary">{summary}</p>
    <Button variant="ghost" size="sm" class="shrink-0 gap-1" onclick={() => (open = true)} {disabled}>
      <Pencil class="size-3.5" aria-hidden="true" /> Edit
    </Button>
  </div>

  <div class={['flex-col gap-4 lg:flex', open ? 'flex' : 'hidden']}>
    <header class="flex items-start justify-between gap-3">
      <div class="min-w-0">
        <h2 class="text-base font-semibold tracking-tight text-balance">{readTitle(parse)}</h2>
        {#if subtitle}<p class="text-xs text-muted-foreground">{subtitle}</p>{/if}
      </div>
      <span class="shrink-0 text-xs text-muted-foreground">{source}</span>
    </header>

    <div class="flex flex-col gap-2 border-t border-border pt-3">
      {@render label('Role')}
      <select
        aria-label="Role"
        value={panel.role}
        {disabled}
        onchange={(e) => onedit({ role: e.currentTarget.value })}
        class="rounded-lg border border-input bg-transparent px-2 py-2 text-sm text-foreground focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none dark:bg-input/30"
      >
        {#each roles as r (r.id)}
          <option value={r.id}>
            {r.label}{r.count !== undefined ? ` · ${r.count.toLocaleString('en')} jobs` : ''}
          </option>
        {/each}
      </select>
    </div>

    <div class="flex flex-col gap-2 border-t border-border pt-3">
      {@render label('Level', parse && parse.total_years > 0 ? `${parse.total_years} yrs in CV` : undefined)}
      <div role="group" aria-label="Level" class="flex flex-wrap gap-1.5">
        {#each levels as l (l.id)}
          <button
            type="button"
            aria-pressed={panel.level === l.id}
            {disabled}
            onclick={() => onedit({ level: l.id })}
            class={pill(panel.level === l.id)}
          >
            {l.label}
          </button>
        {/each}
      </div>
    </div>

    <div class="flex flex-col gap-2 border-t border-border pt-3">
      {@render label('Skills', parse && parse.skills.length > 0 ? `${parse.skills.length} in CV` : undefined)}
      <ul aria-label="Skills" class="flex flex-wrap gap-1.5">
        {#each panel.skills as skill (skill)}
          <li
            class="inline-flex items-center gap-1 rounded-full border border-brand/30 bg-brand-muted py-0.5 pr-1 pl-2.5 text-xs font-medium text-brand-strong"
          >
            {skill}
            <button
              type="button"
              aria-label="Remove {skill}"
              {disabled}
              onclick={() => onedit({ skills: panel.skills.filter((s) => s !== skill) })}
              class="rounded-full p-0.5 hover:bg-brand/15"
            >
              <X class="size-3" aria-hidden="true" />
            </button>
          </li>
        {/each}
        <li>
          <form onsubmit={addSkill}>
            <Input
              bind:value={newSkill}
              disabled={disabled || full || !canonical}
              aria-label="Add a skill"
              placeholder="+ add skill"
              class="h-6 w-28 rounded-full border-dashed px-2.5 text-xs"
            />
          </form>
        </li>
      </ul>
      {#if full}
        <p class="text-xs text-muted-foreground">Up to {MAX_MATCH_SKILLS} skills — remove one to add another.</p>
      {/if}
    </div>

    <div class="flex flex-col gap-2 border-t border-border pt-3">
      {@render label('Where')}
      <div role="group" aria-label="Where" class="flex flex-wrap gap-1.5">
        {#each whereOptions as w (w.id)}
          <button
            type="button"
            aria-pressed={panel.where === w.id}
            {disabled}
            onclick={() => onedit({ where: w.id as WhereId })}
            class={pill(panel.where === w.id)}
          >
            {w.label}
          </button>
        {/each}
      </div>
    </div>

    <div class="flex flex-col gap-2 border-t border-border pt-3">
      <div class="flex items-baseline justify-between gap-2">
        <h3 class="text-xs font-semibold tracking-wide text-muted-foreground uppercase">Minimum pay</h3>
        <span class="text-xs font-medium tabular-nums">{payLabel(panel)}</span>
      </div>
      <input
        type="range"
        aria-label="Minimum pay"
        min="0"
        max={SALARY_MAX}
        step={SALARY_STEP}
        value={panel.salaryMin ?? 0}
        {disabled}
        oninput={(e) => setPay(e.currentTarget.value)}
        class="w-full accent-brand"
      />
      <p class="text-xs text-muted-foreground">Optional. A minimum keeps only jobs that state their pay.</p>
    </div>

    <Button variant="outline" size="sm" class="self-end lg:hidden" onclick={() => (open = false)}>Done</Button>
  </div>

  <!-- Outside the fold: what the search left out stays in sight with the panel folded. -->
  {#if notApplied.length > 0}
    <p class="mt-3 border-t border-border pt-3 text-xs text-muted-foreground text-pretty">
      <span class="font-medium text-foreground">Not applied:</span>
      {notApplied.join(', ')}
    </p>
  {/if}
</section>
