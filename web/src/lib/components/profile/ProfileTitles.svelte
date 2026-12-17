<script lang="ts">
  // The exact job titles the profile follows, under the Roles specializations. Saved titles
  // narrow the match feed and the profile alert to postings with one of them, in place of the
  // specializations (profileFilters.ts). The list has its own endpoint, so it saves on its
  // own and the store keeps the profile alert in step.
  import { resolve } from '$app/paths';
  import { api } from '#lib/api.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { format, t } from '#lib/i18n/t.js';
  import { profileStore } from '#lib/profile.svelte.js';
  import { titleQuery } from '#lib/profileFilters.js';
  import { MAX_TITLES, MAX_TITLES_QUERY_LENGTH } from '#lib/profileLimits.js';
  import { titleOptions, titlesQueryLength } from '#lib/profileTitles.js';
  import { SaveStatus } from '#lib/saveStatus.svelte.js';
  import type { ApiSuggestion, UserProfile } from '#lib/types.js';
  import { Input } from '#lib/ui/index.js';
  import { messages } from '../ProfileForm.messages';
  import { pillClass } from '../facets/pill';
  import PillMeta from '../facets/PillMeta.svelte';
  import SaveStatusLine from '../SaveStatus.svelte';

  let { profile }: { profile: UserProfile } = $props();

  const s = $derived(t(messages, locale()));
  const status = new SaveStatus();
  let error = $state<string | null>(null);

  // The search's own title completions, with how many open postings each names. Asked once
  // typing settles; a failed read still offers the typed text.
  let query = $state('');
  let found = $state<{ q: string; rows: ApiSuggestion[] } | null>(null);
  $effect(() => {
    const q = query.trim();
    if (q.length < 2) return;
    const controller = new AbortController();
    const timer = setTimeout(() => {
      api.suggest(q, 10, controller.signal).then(
        (rows) => (found = { q, rows }),
        () => {},
      );
    }, 250);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  });
  const options = $derived(titleOptions(profile.titles, query, found && found.q === query.trim() ? found.rows : []));

  async function toggle(title: string) {
    if (status.saving) return;
    const has = profile.titles.includes(title);
    if (!has && profile.titles.length >= MAX_TITLES) {
      error = format(s.titlesLimit, { max: String(MAX_TITLES) });
      return;
    }
    const next = has ? profile.titles.filter((v) => v !== title) : [...profile.titles, title];
    if (!has && titlesQueryLength(next) > MAX_TITLES_QUERY_LENGTH) {
      error = s.titlesTooLong;
      return;
    }
    error = null;
    if (!has) query = '';
    await status.run(() => profileStore.updateTitles(next));
  }
</script>

<div class="flex flex-col gap-2">
  <div class="flex items-baseline justify-between">
    <span class="text-sm font-medium">{s.titles}</span>
    <span class="flex items-baseline gap-3">
      <SaveStatusLine {status} />
      <span class="text-xs tabular-nums text-muted-foreground">{profile.titles.length}/{MAX_TITLES}</span>
    </span>
  </div>
  <div class={['flex flex-col gap-2', status.saving && 'pointer-events-none opacity-60']}>
    <Input bind:value={query} placeholder={s.searchTitles} aria-label={s.searchTitles} class="w-full" />
    {#if options.length > 0}
      <div class="flex max-h-44 flex-wrap gap-1.5 overflow-y-auto">
        {#each options as opt (opt.value)}
          {@const saved = profile.titles.includes(opt.value)}
          <button
            type="button"
            onclick={() => toggle(opt.value)}
            aria-pressed={saved}
            class={pillClass(saved, false, 'inline-flex max-w-full items-center gap-1.5 px-2.5 py-1 text-sm')}
          >
            <span class="min-w-0 truncate" title={opt.label}>{opt.label}</span><PillMeta
              included={saved}
              excluded={false}
              count={opt.count?.toLocaleString(locale())}
              class="shrink-0"
            />
          </button>
        {/each}
      </div>
    {/if}
  </div>
  <p class="text-xs text-muted-foreground">{s.titlesHint}</p>
  {#if profile.titles.length > 0}
    <a
      href={resolve(`/jobs?${new URLSearchParams({ q: titleQuery(profile.titles) })}`)}
      class="text-sm text-primary underline underline-offset-4">{s.findTitleJobs}</a
    >
  {/if}
  {#if error}
    <p class="text-xs text-destructive">{error}</p>
  {/if}
</div>
