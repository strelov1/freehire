<script lang="ts">
  // The onboarding flow, open to anybody: one field takes a CV (a PDF dropped anywhere on
  // the page, or pasted text) or a phrase describing the search, and the matching open
  // jobs show at once beside a panel of what was understood — role, level, skills, where,
  // minimum pay — which the visitor edits and the results follow. All before any account
  // exists. Signing up from the results carries the CV, the search profile and an email
  // alert into the new account (openspec cv-first-onboarding).
  //
  // The phase machine and every mapping are pure and live in #lib/onboardingFlow; carrying
  // into the account is #lib/onboardingCarry; the browser-side draft that survives an
  // OAuth round trip is #lib/onboardingDraft.
  //
  // GATING lives in the root layout: an account that has not been through here is routed
  // here once (carrying `returnTo`, where "Skip for now" and the finished flow go), and
  // this page marks it complete the moment it is shown, so leaving on the first step never
  // brings it back. Nothing routes anybody away from here.
  //
  // A DRAFT REACHES AN ACCOUNT ONLY WHEN THIS BROWSER STARTED A SIGN-UP FROM IT. In a shared
  // browser the draft may be somebody else's anonymous run; see `arrivalAction`.
  import { onDestroy, untrack } from 'svelte';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { ArrowRight, FileUp, Gauge, RotateCcw, UserRound } from '@lucide/svelte';
  import { api, ApiError } from '#lib/api.js';
  import { currentUser, isAuthenticated } from '#lib/auth.svelte.js';
  import { filtersToParams } from '#lib/facetModel.js';
  import { filtersFromProfile } from '#lib/profileFilters.js';
  import { gotoPath } from '#lib/gotoPath.js';
  import { carryFailureMessage, carryInto, type CarryDeps, type CarryStep } from '#lib/onboardingCarry.js';
  import { arrivalAction, onboardingDraft } from '#lib/onboardingDraft.js';
  import {
    asProfile,
    FIRST_WINDOW_DAYS,
    matchQuery,
    nextPhase,
    notApplied as phraseNotApplied,
    panelFromInterpretation,
    panelFromParse,
    profileFromPanel,
    roleFacetQuery,
    widenedWindow,
    type FlowEvent,
    type Panel,
    type Phase,
  } from '#lib/onboardingFlow.js';
  import { onboardingGate } from '#lib/onboardingGate.svelte.js';
  import { cvFailure, isPdf, phraseFailure, readPasted, readPdf, readPhrase, resumeBody } from '#lib/onboardingRead.js';
  import { profileStore } from '#lib/profile.svelte.js';
  import { canEnableProfileAlert, enableProfileAlert } from '#lib/profileAlert.js';
  import { syncProfileAlert } from '#lib/profileAlertSync.js';
  import { resumeStore } from '#lib/resume.svelte.js';
  import { safeRedirect } from '#lib/safeRedirect.js';
  import { savedSearches } from '#lib/savedSearches.svelte.js';
  import { signinUrl } from '#lib/signin.js';
  import { REVEAL_MS, topPlatforms, type Platform, type ReadKind } from '#lib/onboardingReading.js';
  import type { OnboardingMatch, OnboardingParse } from '#lib/types.js';
  import { Button, Card } from '#lib/ui/index.js';
  import AtsScorecard from '#lib/components/onboarding/AtsScorecard.svelte';
  import CvDropStep from '#lib/components/onboarding/CvDropStep.svelte';
  import FlowStep from '#lib/components/onboarding/FlowStep.svelte';
  import GuestSave from '#lib/components/onboarding/GuestSave.svelte';
  import OnboardingResults from '#lib/components/onboarding/OnboardingResults.svelte';
  import ProfilePanel from '#lib/components/onboarding/ProfilePanel.svelte';
  import ReadingSteps from '#lib/components/onboarding/ReadingSteps.svelte';

  let phase = $state<Phase>('drop');
  function step(event: FlowEvent) {
    phase = nextPhase(phase, event);
  }

  // ---- what the flow holds ----

  /** The CV as given: a PDF, or pasted text kept as a file. None for a phrase. */
  let file = $state.raw<Blob | null>(null);
  let fileName = $state('cv.pdf');
  let parse = $state.raw<OnboardingParse | null>(null);
  let panel = $state.raw<Panel | null>(null);
  let text = $state('');
  /** What the phrase asked for that the panel cannot hold; empty for a CV. */
  let notApplied = $state.raw<string[]>([]);

  /** Keep the draft for the hop to the sign-in page, so signing up — through an OAuth
   *  provider too — carries it. Written only then; the page deletes it on reading it back. */
  function persist(pendingSignupAt: number): Promise<void> {
    if (isAuthenticated() || !panel) return Promise.resolve();
    // IndexedDB stores by structured clone, which refuses a Svelte proxy outright — and the
    // draft store swallows the failure, losing the save (and its sign-up mark) silently.
    const plainPanel = $state.snapshot(panel);
    return onboardingDraft.save({ file, fileName, parse, panel: plainPanel, savedAt: Date.now(), pendingSignupAt });
  }

  /** Where a signed-in visitor was headed when the layout sent them here. */
  const returnTo = $derived(safeRedirect(page.url.searchParams.get('returnTo')));
  /** This page as the sign-in page should bring the visitor back to it — still carrying
   *  where they were headed, so saving can end there. */
  const here = $derived(
    returnTo ? `${resolve('/onboarding')}?${new URLSearchParams({ returnTo })}` : resolve('/onboarding'),
  );

  // ---- arrival ----

  // Once, on the first client render. Untracked: the reads below must not re-run arrival
  // when the session or a store changes later (a sign-up mid-flow carries by itself).
  let arrived = false;
  $effect(() => {
    if (arrived) return;
    arrived = true;
    untrack(() => void arrive());
  });

  async function arrive() {
    const authenticated = isAuthenticated();
    // Read before marking: the gate's mark is written on arrival.
    const onboardedBefore = currentUser()?.onboarding_completed_at != null;
    if (authenticated && !onboardedBefore) {
      // Shown means done. The raw call, not auth's invalidating one: re-reading the session
      // here buys nothing, and the gate's dismissal covers the rest of this visit.
      onboardingGate.dismiss();
      void api.completeOnboarding().catch(() => {});
    }
    const draft = await onboardingDraft.load();
    if (!draft) return;
    // Single use: read back once and gone, whatever happens next. A sign-up left on the
    // sign-in page must not leave a marked draft for the next person at this browser.
    await onboardingDraft.clear();
    const created = Date.parse(currentUser()?.created_at ?? '');
    const accountCreatedAt = Number.isNaN(created) ? null : created;
    const action = arrivalAction(draft, { authenticated, accountCreatedAt, now: Date.now() });
    if (action === 'discard' || phase !== 'drop') return;
    file = draft.file;
    fileName = draft.fileName;
    parse = draft.parse;
    panel = draft.panel;
    phase = 'results';
    if (action === 'carry') {
      // Back from a sign-up this browser started, into the account it created.
      void carry();
      return;
    }
    // Restored — with the explicit save for an account that existed before ('offer-save').
    loadRoleCounts();
    void search();
  }

  // ---- reading what was given ----

  let inputError = $state<string | null>(null);
  let limited = $state(false);
  let readGen = 0;

  /** Read the visitor in: `label` names it while it is read; `fail` words what went wrong. */
  async function readIn(
    kind: ReadKind,
    label: string,
    load: () => Promise<{ file: File | null; parse: OnboardingParse | null; panel: Panel }>,
    fail: (e: unknown) => string,
  ) {
    const gen = ++readGen;
    stopSearch();
    inputError = null;
    limited = false;
    fileName = label;
    readKind = kind;
    readAnswered = false;
    parse = null;
    notApplied = [];
    step('read');
    loadCatalog();
    loadPlatforms();
    try {
      const result = await load();
      if (gen !== readGen) return;
      file = result.file;
      parse = result.parse;
      panel = result.panel;
      if (result.file) fileName = result.file.name;
      matches = [];
      searched = false;
      roleCounts = undefined;
      // The search starts now; the read stays on screen a beat so what it found is seen.
      loadRoleCounts();
      void search();
      readAnswered = true;
      if (result.parse) await new Promise((r) => setTimeout(r, REVEAL_MS));
      if (gen !== readGen) return;
      step('ready');
    } catch (e) {
      if (gen !== readGen) return;
      limited = e instanceof ApiError && e.status === 429 && kind !== 'phrase';
      inputError = fail(e);
      step('failed');
    }
  }

  let readKind = $state<ReadKind>('pdf');
  let readAnswered = $state(false);

  function read(f: File) {
    if (!isPdf(f)) {
      inputError = 'Please choose a PDF file.';
      return;
    }
    void readIn(
      'pdf',
      f.name,
      async () => {
        const r = await readPdf(f);
        return { ...r, panel: panelFromParse(r.parse) };
      },
      (e) => cvFailure(e),
    );
  }

  function readText(input: string, kind: 'cv' | 'phrase') {
    if (kind === 'cv') {
      void readIn(
        'text',
        'your CV',
        async () => {
          const r = await readPasted(input);
          return { ...r, panel: panelFromParse(r.parse) };
        },
        (e) => cvFailure(e, true),
      );
      return;
    }
    void readIn(
      'phrase',
      'your words',
      async () => {
        const interpretation = await readPhrase(input);
        notApplied = phraseNotApplied(interpretation);
        return { file: null, parse: null, panel: panelFromInterpretation(interpretation) };
      },
      phraseFailure,
    );
  }

  // A PDF dropped anywhere on the page reads in — on the start screen and over results alike.
  let dragging = $state(false);
  const droppable = $derived(phase === 'drop' || phase === 'results');
  const carriesFiles = (e: DragEvent) => e.dataTransfer?.types.includes('Files') ?? false;
  function onDragOver(e: DragEvent) {
    if (!droppable || !carriesFiles(e)) return;
    e.preventDefault();
    dragging = true;
  }
  function onDragLeave(e: DragEvent) {
    // Only leaving the window ends it; moving between elements fires leave too.
    if (e.relatedTarget === null) dragging = false;
  }
  function onDrop(e: DragEvent) {
    if (!droppable || !carriesFiles(e)) return;
    e.preventDefault();
    dragging = false;
    const f = e.dataTransfer?.files?.[0];
    if (f) read(f);
  }

  // ---- the panel ----

  function edit(patch: Partial<Panel>) {
    if (!panel) return;
    panel = { ...panel, ...patch };
    schedule();
  }

  // The role choices offer what the catalogue holds for the skills, counted once per read.
  // A failed count leaves the source's own roles, which need no catalogue.
  let roleCounts = $state.raw<Record<string, number> | undefined>(undefined);
  let roleGen = 0;
  function loadRoleCounts() {
    if (!panel) return;
    const gen = ++roleGen;
    api
      .facetCounts(roleFacetQuery(panel), { facets: ['category'] })
      .then((res) => {
        if (gen === roleGen) roleCounts = res.facets.category ?? {};
      })
      .catch(() => {});
  }

  // ---- the search ----

  // The published snapshots the reading screen names: the catalogue's open jobs and the
  // ATS platforms holding the most, each read once. A figure that was not measured is left
  // out, never shown as zero; a failed read leaves the steps without them.
  let catalog: Promise<unknown> | null = null;
  let totalJobs = $state<number | null>(null);
  function loadCatalog() {
    catalog ??= api
      .catalogScale()
      .then((s) => {
        if (s.exact && s.unique_open_jobs > 0) totalJobs = s.unique_open_jobs;
      })
      .catch(() => {});
  }
  let sources: Promise<unknown> | null = null;
  let platforms = $state.raw<Platform[]>([]);
  function loadPlatforms() {
    sources ??= api
      .listSources()
      .then((list) => (platforms = topPlatforms(list)))
      .catch(() => {});
  }

  let matches = $state.raw<OnboardingMatch[]>([]);
  let total = $state(0);
  let days = $state(FIRST_WINDOW_DAYS);
  let widened = $state(false);
  let searching = $state(false);
  let searched = $state(false);
  let searchError = $state<string | null>(null);

  // Every panel edit searches again, once the edits pause. The search in flight is
  // cancelled by the next one, so an older answer never replaces a newer one, and a search
  // identical to the last one sent is not sent again. A refusal is shown, never retried.
  const SEARCH_DEBOUNCE_MS = 400;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let inflight: AbortController | null = null;
  let lastSent = '';

  function schedule() {
    clearTimeout(timer);
    timer = setTimeout(() => void search(), SEARCH_DEBOUNCE_MS);
  }

  function stopSearch() {
    clearTimeout(timer);
    inflight?.abort();
    inflight = null;
    lastSent = '';
    searching = false;
  }

  async function search(force = false) {
    clearTimeout(timer);
    const p = panel;
    if (!p) return;
    const sent = JSON.stringify([p.skills, matchQuery(p, FIRST_WINDOW_DAYS)]);
    if (!force && sent === lastSent) return;
    lastSent = sent;
    inflight?.abort();
    const ctl = new AbortController();
    inflight = ctl;
    searching = true;
    searchError = null;
    try {
      let span = FIRST_WINDOW_DAYS;
      let res = await api.onboardingMatches(p.skills, matchQuery(p, span), ctl.signal);
      const wider = widenedWindow(span, res.meta.total);
      if (wider !== null && !ctl.signal.aborted) {
        span = wider;
        res = await api.onboardingMatches(p.skills, matchQuery(p, span), ctl.signal);
      }
      if (ctl.signal.aborted) return;
      matches = res.data;
      total = res.meta.total;
      days = span;
      widened = wider !== null;
      searched = true;
    } catch (e) {
      if (ctl.signal.aborted) return;
      lastSent = ''; // the same panel may be tried again
      searchError =
        e instanceof ApiError && e.status === 429
          ? 'Too many searches at once. Wait a moment, then try again.'
          : "The search didn't go through. Change something or try again.";
    } finally {
      if (inflight === ctl) {
        inflight = null;
        searching = false;
      }
    }
  }

  // ---- into the account ----

  let carryFailed = $state.raw<CarryStep[]>([]);

  const carryDeps: CarryDeps = {
    async uploadCv(f) {
      // The plain store, which fails when the file was not stored (a 501 when storage is
      // off) — unlike the extract route, which would answer 200 either way.
      await api.putResume(await resumeBody(f));
      resumeStore.noteUpload();
    },
    async saveProfile(d) {
      // Whatever the account already excludes stays excluded.
      await profileStore.ensureLoaded();
      const current = profileStore.profile;
      const saved = await profileStore.save(
        d.specializations,
        d.skills,
        d.seniorities,
        current?.excluded_skills ?? [],
        current?.excluded_sources ?? [],
        d.location,
      );
      await syncProfileAlert();
      return saved;
    },
    async enableAlert(profile) {
      // A panel that narrows nothing (no role, level, skills or place) has no alert to send.
      if (!canEnableProfileAlert(profile)) return;
      // The existing profile search, if any, must be known before one is created.
      await savedSearches.ensureLoaded();
      await enableProfileAlert(profile, 'email');
    },
    completeOnboarding: () => api.completeOnboarding(),
  };

  async function carry(steps?: CarryStep[]) {
    if (!panel) return;
    step('carry');
    stopSearch();
    // Leaving now (the header is still there) must not land back here.
    onboardingGate.dismiss();
    carryFailed = [];
    const failed = await carryInto({ file, fileName, panel }, carryDeps, steps);
    // Every step has been tried: the draft has done its job. What failed stays in memory
    // for "Try again"; a later visit must not run the whole carry a second time.
    await onboardingDraft.clear();
    carryFailed = failed;
    // Saving outlives the page: a visitor who navigated away meanwhile stays where they went.
    if (failed.length === 0 && !left) await goToFeed();
  }

  /** Where the visitor was headed when the layout sent them here, else the account's feed:
   *  the jobs search under the saved profile's own filters. */
  async function goToFeed() {
    if (returnTo) return gotoPath(returnTo);
    const profile = profileStore.profile ?? (panel ? asProfile(profileFromPanel(panel)) : null);
    const query = profile ? filtersToParams(filtersFromProfile(profile)).toString() : '';
    await gotoPath(`${resolve('/jobs')}${query ? `?${query}` : ''}`);
  }

  /** Where leaving the flow goes: where the visitor was headed, else the jobs. */
  const leaveTo = $derived(returnTo ?? resolve('/jobs'));

  /** Leaving the flow at any step goes where the visitor was headed, else to the jobs. */
  async function skip(e?: MouseEvent) {
    e?.preventDefault();
    left = true; // a save still in flight must not navigate after this
    stopSearch();
    onboardingGate.dismiss();
    // Queued after any save in flight, and awaited: a full-page navigation would unload first.
    await onboardingDraft.clear();
    await gotoPath(leaveTo);
  }

  /** A guest who wants an account without a CV (to save a job, tailor, follow) goes straight to
   *  the sign-up form and comes back to where they were headed. Marked first: the new account has
   *  been through this page, so the layout must not route it back (see `skipAsGuest`). */
  function skipToSignUp() {
    onboardingGate.skipAsGuest();
    void gotoPath(signinUrl({ returnTo: returnTo ?? resolve('/') }));
  }

  let left = false;
  onDestroy(() => {
    left = true;
    ++readGen; // a read still in flight must not start searches for a page that is gone
    stopSearch();
  });

  /** Sign-up from the results goes through the sign-in page and comes back here. The draft
   *  is marked first: only a marked draft is carried on the way back, so a browser that
   *  never started a sign-up from here never carries one (see `arrivalAction`). */
  async function signUp() {
    await persist(Date.now());
    if (!left) await gotoPath(signinUrl({ returnTo: here }));
  }

  async function startOver() {
    ++readGen;
    ++roleGen;
    stopSearch();
    await onboardingDraft.clear();
    file = null;
    parse = null;
    panel = null;
    matches = [];
    searched = false;
    searchError = null;
    roleCounts = undefined;
    carryFailed = [];
    inputError = null;
    limited = false;
    step('restart');
  }

  const started = $derived(phase === 'results' || phase === 'carrying');
</script>

<svelte:window ondragover={onDragOver} ondragleave={onDragLeave} ondrop={onDrop} />

{#snippet account()}
  {#if phase === 'carrying' && carryFailed.length > 0}
    <div class="flex w-full flex-col gap-3 rounded-xl border border-border bg-background p-4" role="alert">
      <p class="text-sm">{carryFailureMessage(carryFailed)}</p>
      <div class="flex flex-wrap justify-end gap-2">
        <Button variant="primary" onclick={() => void carry(carryFailed)}>Try again</Button>
        <Button variant="outline" onclick={() => void goToFeed()}>Go to my feed</Button>
      </div>
    </div>
  {:else if phase === 'carrying'}
    <p class="text-sm text-muted-foreground" aria-live="polite">
      {file ? 'Saving your CV, profile and alert…' : 'Saving your profile and alert…'}
    </p>
  {:else if isAuthenticated()}
    <Button variant="cta" class="gap-1.5" onclick={() => void carry()}>
      Save and go to my feed
      <ArrowRight class="size-4" aria-hidden="true" />
    </Button>
  {:else}
    <GuestSave onsignedin={(created) => (created ? carry() : undefined)} onotherway={() => void signUp()} />
  {/if}
{/snippet}

{#snippet leaveLink()}
  {#if phase !== 'carrying'}
    <!-- eslint-disable svelte/no-navigation-without-resolve -- leaveTo is resolve('/jobs') or a checked same-site returnTo -->
    <a
      href={leaveTo}
      onclick={(e) => void skip(e)}
      class="self-center text-sm text-muted-foreground underline-offset-4 hover:text-foreground hover:underline"
    >
      {returnTo ? 'Skip for now' : 'I just want to browse jobs →'}
    </a><!-- eslint-enable svelte/no-navigation-without-resolve -->
  {/if}
{/snippet}

<svelte:head>
  <title>Find jobs that fit your CV · freehire</title>
</svelte:head>

{#if dragging}
  <div
    class="pointer-events-none fixed inset-0 z-50 flex items-center justify-center border-4 border-dashed border-brand bg-brand-muted/80"
    aria-hidden="true"
  >
    <p class="flex items-center gap-2 text-lg font-semibold text-brand-strong">
      <FileUp class="size-5" /> Drop your CV (PDF) to read it
    </p>
  </div>
{/if}

{#if !started}
  <div class="mx-auto flex w-full max-w-2xl flex-col gap-6 px-4 py-10 sm:py-16">
    <header class="flex flex-col gap-2 text-center">
      <h1 class="text-2xl font-semibold tracking-tight text-balance sm:text-4xl">Your matching jobs, in 30 seconds</h1>
      <p class="text-sm text-muted-foreground text-balance sm:text-base">
        Drop your CV, paste it, or just say what you want. No account, no form.
      </p>
    </header>

    <Card class="p-4 sm:p-5">
      {#if phase === 'drop'}
        <CvDropStep
          bind:text
          error={inputError}
          {limited}
          {here}
          {returnTo}
          onfile={read}
          onwords={readText}
          onskip={skipToSignUp}
        />
      {:else}
        <ReadingSteps kind={readKind} answered={readAnswered} {parse} {totalJobs} {platforms} />
      {/if}
    </Card>

    {@render leaveLink()}
  </div>
{:else if panel}
  <div class="mx-auto flex w-full max-w-6xl flex-col gap-4 px-4 py-4 sm:py-8 lg:flex-row lg:items-start lg:gap-8">
    <aside class="lg:sticky lg:top-20 lg:w-80 lg:shrink-0">
      <ProfilePanel {panel} {parse} {roleCounts} {notApplied} disabled={phase === 'carrying'} onedit={edit} />
    </aside>

    <div class="flex min-w-0 flex-1 flex-col gap-6">
      {#if phase === 'carrying' && !searched}
        <!-- Straight back from a sign-up: no search ran, so there are no results to show. -->
        <Card class="p-4 sm:p-5">
          <FlowStep icon={UserRound} title="Saving to your account" state={carryFailed.length ? 'active' : 'working'}>
            {@render account()}
          </FlowStep>
        </Card>
      {:else}
        <OnboardingResults
          {matches}
          {total}
          {days}
          {widened}
          skills={panel.skills}
          query={matchQuery(panel, days)}
          {searching}
          {searched}
          error={searchError}
          onretry={() => void search(true)}
        />

        <!-- One closing row under one rule: the actions on the right, starting over beside saving. -->
        <div class="flex flex-wrap items-center justify-end gap-3 border-t border-dashed border-border pt-4">
          {#if phase === 'results'}
            <p class="mr-auto text-xs text-muted-foreground text-pretty">
              {isAuthenticated()
                ? 'Saving replaces your stored CV and search profile.'
                : 'Free — your CV and answers come with you.'}
            </p>
            <Button variant="ghost" size="sm" onclick={() => void startOver()}>
              <RotateCcw class="size-3.5" aria-hidden="true" /> Start over
            </Button>
          {/if}
          {@render account()}
        </div>
      {/if}

      {#if parse}
        <Card class="p-4 sm:p-5">
          <FlowStep
            icon={Gauge}
            title="Your CV's ATS score"
            subtitle="How well an applicant tracking system reads it."
            state="done"
          >
            <AtsScorecard report={parse.report} />
          </FlowStep>
        </Card>
      {/if}

      {@render leaveLink()}
    </div>
  </div>
{/if}
