<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import { Search } from '@lucide/svelte';
  import { api, ApiError } from '#lib/api.js';
  import type { CvBaseItem } from '#lib/cv.js';
  import type { Job } from '#lib/types.js';
  import { tailorHref } from '#lib/tailorHref.js';
  import { companyLogoUrl } from '#lib/logo.js';
  import { Button, Dialog, EntityLogo } from '#lib/ui/index.js';
  import BasePicker from './BasePicker.svelte';
  import { messages } from './JdIntakeDialog.messages';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { format, t } from '#lib/i18n/t.js';

  // Three ways into tailoring: pick one of our own vacancies (a search/select — no backend
  // call, straight to the workspace), paste an external job posting URL, or paste the JD
  // text itself. The URL and text tabs both call the same resolve endpoint and land on the
  // same workspace; it doesn't know or care which tab produced its slug.

  // `baseCvId` is the base the dialog was opened for ("Tailor to a job" on a base card): it is
  // used as is and no picker is shown. Opened without one, a candidate with two or more bases
  // picks here — otherwise the most obvious entry point would skip the choice. With one base
  // there is nothing to pick and nothing is asked.
  let { onClose, baseCvId }: { onClose: () => void; baseCvId?: string } = $props();

  const s = $derived(t(messages, locale()));

  let bases = $state.raw<CvBaseItem[]>([]);
  let picked = $state('');

  onMount(async () => {
    try {
      bases = await api.listBaseCvs();
      picked = bases.find((b) => b.is_default)?.id ?? bases[0]?.id ?? '';
    } catch {
      // No picker, and the server's default base: reading the list must not block tailoring.
      bases = [];
    }
  });

  const preselected = $derived(baseCvId ? bases.find((b) => b.id === baseCvId) : undefined);
  /** The base to send: the preselected one, else the picked one when there was a choice. */
  const chosenBase = $derived(baseCvId ?? (bases.length >= 2 ? picked : undefined));

  let open = $state(true);
  $effect(() => {
    if (!open) onClose();
  });

  let tab = $state<'existing' | 'url' | 'text'>('existing');

  const DEBOUNCE_MS = 250;
  const RESULTS_LIMIT = 8;

  let query = $state('');
  let results = $state.raw<Job[]>([]);
  let searching = $state(false);
  let reqToken = 0;

  $effect(() => {
    const q = query.trim();
    const id = setTimeout(() => runSearch(q), DEBOUNCE_MS);
    return () => clearTimeout(id);
  });

  async function runSearch(q: string) {
    const mine = ++reqToken;
    if (!q) {
      results = [];
      searching = false;
      return;
    }
    searching = true;
    const page = await api.searchJobs(new URLSearchParams({ q }), RESULTS_LIMIT, 0);
    if (mine !== reqToken) return; // superseded by a newer query
    results = page.items;
    searching = false;
  }

  function selectJob(job: Job) {
    open = false;
    // eslint-disable-next-line svelte/no-navigation-without-resolve -- tailorHref() wraps resolve('/tailor/[slug]'); the rule can't see through the appended ?base= query
    void goto(tailorHref(job.public_slug, chosenBase));
  }

  let url = $state('');
  let text = $state('');
  let title = $state('');
  let company = $state('');
  let submitting = $state(false);
  let error = $state<string | null>(null);

  function messageFor(e: unknown): string {
    if (e instanceof ApiError) {
      if (e.status === 422) return s.errors.unreadableLink;
      if (e.status === 401) return s.errors.signInFirst;
    }
    return s.errors.generic;
  }

  async function resolveAndOpen(input: Parameters<typeof api.resolveJd>[0]) {
    error = null;
    submitting = true;
    try {
      const slug = await api.resolveJd(input);
      open = false;
      // eslint-disable-next-line svelte/no-navigation-without-resolve -- tailorHref() wraps resolve('/tailor/[slug]'); the rule can't see through the appended ?base= query
      await goto(tailorHref(slug, chosenBase));
    } catch (e) {
      error = messageFor(e);
    } finally {
      submitting = false;
    }
  }

  function submitUrl(e: SubmitEvent) {
    e.preventDefault();
    if (!url.trim()) return;
    void resolveAndOpen({ url: url.trim() });
  }

  function submitText(e: SubmitEvent) {
    e.preventDefault();
    if (!text.trim()) return;
    void resolveAndOpen({
      text: text.trim(),
      title: title.trim() || undefined,
      company: company.trim() || undefined,
    });
  }

  const fieldClass =
    'rounded-md border border-border bg-background px-3 py-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';
</script>

<Dialog bind:open title={s.dialogTitle} class="sm:max-w-lg">
  {#if preselected}
    <p class="mb-3 text-sm text-muted-foreground">{format(s.fromBase, { title: preselected.title })}</p>
  {:else if !baseCvId}
    <div class="mb-4">
      <BasePicker {bases} bind:value={picked} name="intake-base" />
    </div>
  {/if}
  <div class="flex gap-4 border-b border-border text-sm">
    {#each
      [
        { id: 'existing', label: s.tabs.existing },
        { id: 'url', label: s.tabs.url },
        { id: 'text', label: s.tabs.text },
      ] as tabOption (tabOption.id)
    }
      <button
        type="button"
        onclick={() => (tab = tabOption.id as typeof tab)}
        class="-mb-px border-b-2 px-1 py-2 transition-colors {tab === tabOption.id
          ? 'border-brand font-medium text-foreground'
          : 'border-transparent text-muted-foreground hover:text-foreground'}"
      >
        {tabOption.label}
      </button>
    {/each}
  </div>

  <div class="pt-4">
    {#if tab === 'existing'}
      <div class="flex flex-col gap-3">
        <label class="flex flex-col gap-1.5 text-sm">
          <span class="font-medium">{s.searchLabel}</span>
          <div class="flex items-center gap-2 {fieldClass} focus-within:ring-2 focus-within:ring-ring">
            <Search class="size-4 shrink-0 text-muted-foreground" />
            <input
              bind:value={query}
              type="text"
              placeholder={s.searchPlaceholder}
              autocomplete="off"
              class="min-w-0 flex-1 bg-transparent outline-none placeholder:text-muted-foreground"
            />
          </div>
        </label>
        {#if searching}
          <p class="text-sm text-muted-foreground">{s.searching}</p>
        {:else if query.trim() && results.length === 0}
          <p class="text-sm text-muted-foreground">{s.noMatches}</p>
        {:else if results.length > 0}
          <ul class="flex max-h-72 flex-col gap-1 overflow-y-auto">
            {#each results as job (job.public_slug)}
              <li>
                <button
                  type="button"
                  onclick={() => selectJob(job)}
                  class="flex w-full items-center gap-3 rounded-md px-2 py-2 text-left transition-colors hover:bg-accent"
                >
                  <EntityLogo
                    name={job.company || s.unknownCompany}
                    src={companyLogoUrl(job.company) ?? undefined}
                    shape="square"
                    size="sm"
                  />
                  <span class="min-w-0 flex-1">
                    <span class="block truncate text-sm font-medium">{job.title}</span>
                    <span class="block truncate text-xs text-muted-foreground">{job.company}</span>
                  </span>
                </button>
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    {:else if tab === 'url'}
      <form class="flex flex-col gap-4" onsubmit={submitUrl}>
        <label class="flex flex-col gap-1.5 text-sm">
          <span class="font-medium">{s.urlLabel}</span>
          <input bind:value={url} type="url" required placeholder="https://…" class={fieldClass} />
        </label>
        {#if error}<p role="alert" class="text-sm text-destructive">{error}</p>{/if}
        <Button type="submit" variant="primary" disabled={submitting}>
          {submitting ? s.resolving : s.continue}
        </Button>
      </form>
    {:else}
      <form class="flex flex-col gap-4" onsubmit={submitText}>
        <label class="flex flex-col gap-1.5 text-sm">
          <span class="font-medium">{s.textLabel}</span>
          <textarea
            bind:value={text}
            required
            rows="8"
            placeholder={s.textPlaceholder}
            class="resize-y {fieldClass}"
          ></textarea>
        </label>
        <div class="grid grid-cols-2 gap-3">
          <label class="flex flex-col gap-1.5 text-sm">
            <span class="font-medium">
              {s.titleLabel} <span class="font-normal text-muted-foreground">{s.optional}</span>
            </span>
            <input bind:value={title} type="text" class={fieldClass} />
          </label>
          <label class="flex flex-col gap-1.5 text-sm">
            <span class="font-medium">
              {s.companyLabel} <span class="font-normal text-muted-foreground">{s.optional}</span>
            </span>
            <input bind:value={company} type="text" class={fieldClass} />
          </label>
        </div>
        {#if error}<p role="alert" class="text-sm text-destructive">{error}</p>{/if}
        <Button type="submit" variant="primary" disabled={submitting}>
          {submitting ? s.resolving : s.continue}
        </Button>
      </form>
    {/if}
  </div>
</Dialog>
