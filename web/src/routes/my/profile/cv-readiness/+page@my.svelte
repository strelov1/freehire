<script lang="ts">
  import AccountPageHeading from '#lib/components/AccountPageHeading.svelte';
  import { onMount, untrack } from 'svelte';
  import { ScanSearch } from '@lucide/svelte';
  import { page } from '$app/state';
  import { resolve } from '$app/paths';
  import { api, isPlanRefusal } from '#lib/api.js';
  import PlanLimitLink from '#lib/components/PlanLimitLink.svelte';
  import { FilterStore, filtersToParams } from '#lib/filters.js';
  import ATSReportView from '#lib/components/ATSReportView.svelte';
  import FilterSummary from '#lib/components/filters/FilterSummary.svelte';
  import FilterModal from '#lib/components/filters/FilterModal.svelte';
  import FilterEdgeTab from '#lib/components/FilterEdgeTab.svelte';
  import States from '#lib/components/States.svelte';
  import { profileStore } from '#lib/profile.svelte.js';
  import { currentUser } from '#lib/auth.svelte.js';
  import { draftUpload, roastArrival, roastDraft, type RoastDraft } from '#lib/roastDraft.js';
  import type { ATSResponse, FacetCounts } from '#lib/types.js';
  import { Button } from '#lib/ui/index.js';
  import { messages } from './messages';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { t } from '#lib/i18n/t.js';

  // CV readiness: the ATS-readiness score and the optional AI review, scored against a
  // role the reader picks. Not one of the profile's views (see /my/profile's toolbar); the
  // one way in is /roast's sign-up CTA, which lands the new account here with the CV it
  // checked (#lib/roastDraft), stored and folded into the profile on arrival.
  //
  // `@my` in the filename resets past `my/profile/+layout.svelte` (the section tab strip
  // and its "no profile yet" gate — both wrong here) straight to `my/+layout.svelte`,
  // same mechanism `my/assistant/+layout@.svelte` uses to reset further, past that too.
  const profile = $derived(profileStore.profile);
  const s = $derived(t(messages, locale()));

  // Skills are the measured set (from the profile), never a market filter — hide the
  // skills facet so the sidebar can't turn them into one.
  const excludeFacets = ['skills'];

  let filters = $state<FilterStore | null>(null);
  let counts = $state<FacetCounts | null>(null);
  let ats = $state<ATSResponse | null>(null);
  let loadError = $state(false);
  let modalOpen = $state(false);

  // AI review state.
  let reviewBusy = $state(false);
  let reviewUnavailable = $state(false);
  // Refused for plan, not broken: "not available right now" would invite a retry that the
  // server will refuse every time, so this one shows the upgrade path instead.
  let reviewNeedsPlan = $state(false);

  // Job-count preview for the modal's staged filters — the same facet call, total only.
  const previewCount = (params: URLSearchParams) => api.facetCounts(params).then((c) => c.total);

  // Run the optional LLM review over the stored CV; folds content-quality + suggestions
  // into the report. When the server has no LLM the report comes back unreviewed — flag
  // that so the UI stops offering the button.
  async function runReview() {
    reviewBusy = true;
    reviewUnavailable = false;
    reviewNeedsPlan = false;
    try {
      const params = filters ? filtersToParams(filters.applied) : undefined;
      const next = await api.runATSReview(params);
      ats = next;
      if (next.has_cv && next.report && !next.report.reviewed) {
        reviewUnavailable = true;
      }
    } catch (e) {
      reviewNeedsPlan = isPlanRefusal(e);
      reviewUnavailable = true;
    } finally {
      reviewBusy = false;
    }
  }

  // Seed the comparison filter from the profile's specializations (unless the URL already
  // carries a category) — so it opens on the profile's own role, which the user can then
  // change to compare against another position without touching the saved profile.
  function buildFilters(specializations: string[]): FilterStore {
    // eslint-disable-next-line svelte/prefer-svelte-reactivity -- transient: seeds a FilterStore once, never stored as reactive state
    const seed = new URLSearchParams(page.url.search);
    if (!seed.getAll('category').some((c) => c !== '')) {
      for (const spec of specializations) seed.append('category', spec);
    }
    return new FilterStore(seed);
  }

  // The profile read has settled (loaded, empty, or failed). This page is the landing
  // spot for a fresh /roast sign-up, which has no profile yet: waiting for a profile to
  // exist left that reader on the loading skeleton forever. Wait for the read instead,
  // then build the filter from whatever it found.
  let profileSettled = $state(false);
  onMount(() => {
    void arrive();
    return () => filters?.dispose();
  });

  // The CV checked on /roast, when this browser just came from there. Carried at once into
  // the account that sign-up created; offered to one that existed before (see roastArrival).
  let carrying = $state(false);
  let carryFailed = $state(false);
  let offered = $state.raw<RoastDraft | null>(null);

  async function arrive() {
    const draft = await roastDraft.take();
    if (draft) {
      const created = Date.parse(currentUser()?.created_at ?? '');
      const action = roastArrival(draft, {
        accountCreatedAt: Number.isNaN(created) ? null : created,
        now: Date.now(),
      });
      if (action === 'carry') await saveDraft(draft);
      else if (action === 'offer') offered = draft;
    }
    await profileStore.ensureLoaded();
    profileSettled = true;
  }

  // Store the CV: the upload also fills the profile from it (server-side), so the profile is
  // read back before the comparison role is seeded from it.
  async function saveDraft(draft: RoastDraft) {
    carrying = true;
    carryFailed = false;
    try {
      await api.extractResumeProfile(draftUpload(draft));
      await profileStore.refresh();
    } catch {
      carryFailed = true;
    } finally {
      carrying = false;
    }
  }

  async function acceptOffer() {
    const draft = offered;
    offered = null;
    if (!draft) return;
    await saveDraft(draft);
    void reload();
  }

  // Build the filter once, after the profile read settles, never on a plain edit — so
  // refining the comparison role survives a skills/role save. No profile → no seeded
  // role; the report still loads and the reader can pick one.
  $effect(() => {
    const p = profile;
    if (!profileSettled) return;
    untrack(() => {
      if (!filters) filters = buildFilters(p?.specializations ?? []);
    });
  });

  // Reload the facet counts + ATS report whenever the applied (debounced) filters
  // change. No filter yet (profile still loading) → nothing to compute.
  $effect(() => {
    const f = filters;
    if (!f) return;
    void f.applied;
    void reload();
  });

  // reloadGeneration guards against out-of-order responses: fast filter changes can have
  // an older request resolve after a newer one, so only the latest reload commits.
  let reloadGeneration = 0;
  async function reload() {
    if (!filters) return;
    const gen = ++reloadGeneration;
    const params = filtersToParams(filters.applied);
    // Settled separately: a Meili facet-settings lag (new filterable attr not applied yet)
    // must not blank the ATS report when that endpoint is fine. Facet counts degrade to
    // empty; the report still loads.
    const [a, c] = await Promise.allSettled([api.getATSReport(params), api.facetCounts(params)]);
    if (gen !== reloadGeneration) return;
    if (a.status !== 'fulfilled') {
      loadError = true;
      return;
    }
    ats = a.value;
    counts = c.status === 'fulfilled' ? c.value : null;
    loadError = false;
  }
</script>

<svelte:head>
  <title>{s.headTitle}</title>
</svelte:head>

<!-- Run / Re-run AI review control, rendered inside the report's own section header
     (via ATSReportView's `action` slot) rather than above it. -->
{#snippet reviewAction()}
  {#if ats?.report && !ats.report.reviewed && !reviewUnavailable}
    <Button variant="primary" onclick={runReview} disabled={reviewBusy}>
      <ScanSearch class="size-4 {reviewBusy ? 'animate-pulse' : ''}" />
      {reviewBusy ? s.reviewing : s.runReview}
    </Button>
  {:else if ats?.report?.reviewed}
    <Button variant="ghost" onclick={runReview} disabled={reviewBusy}>
      <ScanSearch class="size-4 {reviewBusy ? 'animate-pulse' : ''}" />
      {reviewBusy ? s.reviewing : s.reRunReview}
    </Button>
  {/if}
{/snippet}

<AccountPageHeading class="mb-6">{s.title}</AccountPageHeading>

<div class="flex gap-6">
  <main class="flex min-w-0 flex-1 flex-col gap-6">
    {#if carryFailed}
      <p class="text-sm text-muted-foreground">{s.carry.failed}</p>
    {/if}
    {#if offered}
      <div class="flex flex-col items-start gap-3 rounded-xl border border-border p-4">
        <div>
          <p class="text-sm font-medium">{s.carry.offerTitle}</p>
          <p class="text-sm text-muted-foreground">{s.carry.offerBody}</p>
        </div>
        <div class="flex gap-2">
          <Button variant="primary" onclick={() => void acceptOffer()}>{s.carry.save}</Button>
          <Button variant="ghost" onclick={() => (offered = null)}>{s.carry.dismiss}</Button>
        </div>
      </div>
    {/if}
    {#if carrying}
      <p class="text-sm text-muted-foreground">{s.carry.saving}</p>
    {/if}
    {#if loadError}
      <States state="error" message={s.loadError} />
    {:else if ats === null || carrying}
      <States state="loading" />
    {:else if ats.has_cv && ats.report}
      <div class="flex flex-col gap-5">
        {#if reviewNeedsPlan}
          <div class="flex flex-wrap items-center gap-3">
            <p class="text-xs text-muted-foreground">{s.reviewNeedsPlan}</p>
            <PlanLimitLink />
          </div>
        {:else if reviewUnavailable}
          <p class="text-xs text-muted-foreground">{s.reviewUnavailable}</p>
        {/if}
        <ATSReportView report={ats.report} action={reviewAction} />
      </div>
    {:else}
      <!-- No CV yet: uploaded from the profile's main section. -->
      <div class="flex flex-col items-start gap-2 rounded-xl border border-dashed border-border p-6">
        <p class="text-sm font-medium">{s.noCv.title}</p>
        <p class="text-sm text-muted-foreground">
          {s.noCv.bodyLead}
          <a class="font-medium text-foreground underline underline-offset-2" href={resolve('/my/profile')}>
            {s.noCv.link}
          </a>
          {s.noCv.bodyTail}
        </p>
      </div>
    {/if}
  </main>

  <!-- Filters refine the keyword-match role — to the right of the content, clear of the
       account nav sidebar. -->
  {#if filters}
    <aside class="hidden w-72 shrink-0 md:block">
      <div class="sticky top-6 flex max-h-[calc(100vh-5rem)] flex-col gap-4 overflow-y-auto">
        <div class="rounded-xl border border-border bg-card p-4">
          <FilterSummary
            store={filters}
            exclude={excludeFacets}
            onOpen={() => (modalOpen = true)}
            description={s.filterDescription}
          />
        </div>
      </div>
    </aside>
  {/if}
</div>

{#if filters}
  <FilterEdgeTab active={filters.active} onclick={() => (modalOpen = true)} side="right" class="top-[5.5rem]" />
  <FilterModal
    store={filters}
    {counts}
    exclude={excludeFacets}
    savedSearches
    open={modalOpen}
    onClose={() => (modalOpen = false)}
    {previewCount}
  />
{/if}
