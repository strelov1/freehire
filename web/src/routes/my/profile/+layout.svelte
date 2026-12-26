<script lang="ts">
  import AccountPageHeading from '#lib/components/AccountPageHeading.svelte';
  import { tick, untrack, type Snippet } from 'svelte';
  import { scrollBehavior } from '#lib/motion.js';
  import { Briefcase, ClipboardList, Tags, User } from '@lucide/svelte';
  import { page } from '$app/state';
  import { resolve } from '$app/paths';
  import { TabStrip, tabStripId } from '#lib/ui/index.js';
  import { activeRouteTab } from '#lib/routeTabs.js';
  import { currentUser, isAuthenticated } from '#lib/auth.svelte.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { t } from '#lib/i18n/t.js';
  import { profileCompleteness } from '#lib/profileCompleteness.svelte.js';
  import type { CompletenessSection } from '#lib/profileCompleteness.js';
  import { resumeStore } from '#lib/resume.svelte.js';
  import { experienceBankStore } from '#lib/experienceBank.svelte.js';
  import { screeningStore } from '#lib/screening.svelte.js';
  import PlanBadge from '#lib/components/PlanBadge.svelte';
  import AccountSetupCard from '#lib/components/AccountSetupCard.svelte';
  import TalentNetworkInvite from '#lib/components/TalentNetworkInvite.svelte';
  import States from '#lib/components/States.svelte';
  import { profileStore } from '#lib/profile.svelte.js';
  import { messages } from './messages';

  // The account shell (my/+layout) owns the container, auth gate, and noindex; this
  // layout adds Profile's navigation and shared load gate. Visiting Profile creates
  // an empty editable profile so every section can autosave independently, including
  // before a candidate has chosen any roles or skills.

  let { children }: { children: Snippet } = $props();

  // Icons match the account sidebar's convention (see accountNavIcons.ts) so the row
  // scans the same way collapsed; `TabStrip` owns the overflow behaviour on a narrow
  // viewport. CV readiness is deliberately not one of these — it's not
  // published yet; it still works at /my/profile/cv-readiness for anyone who holds
  // the link, nothing here links to it.
  //
  // Four tabs, each holding its neighbours: Profile carries Contacts and Location (with the
  // timezone), Skills carries Avoid, Experience carries Education. The old routes of the
  // absorbed sections redirect to their anchors. There is no Settings section: the
  // timezone sits in Location and the language on /my/account (see
  // profile/settings/+page.ts).
  const SECTIONS = [
    { id: 'profile', href: '/my/profile', icon: User },
    { id: 'skills', href: '/my/profile/skills', icon: Tags },
    { id: 'experience', href: '/my/profile/experience', icon: Briefcase },
    { id: 'screening', href: '/my/profile/screening', icon: ClipboardList },
  ] as const;

  const PANEL_ID = 'profile-panel';

  // The counted sections each tab holds. A tab with any of them still empty carries a dot;
  // a filled one carries nothing, since "done" needs no announcement.
  const TAB_SECTIONS: Record<(typeof SECTIONS)[number]['id'], readonly CompletenessSection[]> = {
    profile: ['summary', 'contacts'],
    skills: ['skills'],
    experience: ['experience', 'education'],
    screening: ['screening'],
  };

  const s = $derived(t(messages, locale()));
  const completeness = $derived(profileCompleteness());
  const activeSectionId = $derived(activeRouteTab(page.url.pathname, SECTIONS, 'profile'));
  const tabs = $derived(
    SECTIONS.map((sec) => ({
      ...sec,
      label: s.tabs[sec.id],
      href: resolve(sec.href),
      attention:
        completeness && TAB_SECTIONS[sec.id].some((section) => !completeness[section])
          ? s.completeness.incomplete
          : undefined,
    })),
  );

  let status = $state<'loading' | 'error' | 'ready'>('loading');

  // What the cards here show and edit. Another tab may have changed it since this one read it.
  // The cards follow their stores, so a copy held from before is read again when the section
  // opens and when the reader returns to this tab. Someone else may have signed in by then, and
  // have no profile yet: a new load creates it.
  const ANSWERS = [profileStore, resumeStore, screeningStore];
  async function reread(stores = ANSWERS) {
    await Promise.all(stores.map((store) => store.refresh()));
    if (profileStore.loaded && profileStore.profile === null) void load();
  }

  async function load() {
    status = 'loading';
    const held = ANSWERS.filter((store) => store.loaded);
    void screeningStore.ensureLoaded();
    void experienceBankStore.ensureLoaded();
    try {
      // The résumé is part of the gate, not a side load: the contact editors (CV summary,
      // contacts, education) fill their boxes from it, so one opened without it would show
      // saved answers as missing. ensureLoaded swallows a failure, so `loaded` is what says
      // whether it arrived.
      await Promise.all([profileStore.ensureLoaded(), resumeStore.ensureLoaded()]);
      if (!profileStore.loaded || !resumeStore.loaded) {
        status = 'error';
        return;
      }
      if (profileStore.profile === null) {
        await profileStore.createIfMissing();
      }
      status = 'ready';
      void reread(held);
    } catch {
      status = 'error';
    }
  }

  function onVisibilityChange() {
    if (document.visibilityState === 'visible' && status === 'ready') void reread();
  }

  // (Re)load once the session resolves — and only then: a load goes back to the spinner and
  // unmounts the editors with whatever they hold. The session is read again while they are open
  // (saving the timezone here does it), which changes `page.data` and not whether someone is
  // signed in. And `load` reads every store's `loaded` flag on its way in, so it is not tracked:
  // that would re-run it each time a load finished.
  const signedIn = $derived(isAuthenticated());
  $effect(() => {
    if (signedIn) void untrack(() => load());
  });

  // Honour the URL's anchor once the gate opens. The browser and the router both resolve a
  // `#id` at navigation time, and until `status` is 'ready' this layout renders a spinner —
  // so a RELOAD or a shared link to /my/profile#account-cv would consume the anchor against
  // nothing and land at the top, which is exactly the "clicking it does nothing" this card's
  // anchors exist to fix. Following a link from inside the app is unaffected: the tree is
  // already up, so this fires on a target the browser has just scrolled to anyway.
  //
  // Runs once per hash, not per render: `scrolledToHash` is compared before scrolling, so an
  // unrelated profile refresh cannot yank the reader back to an anchor they scrolled away
  // from. `untrack` keeps that read from making this effect its own trigger.
  let scrolledToHash = $state<string | null>(null);
  $effect(() => {
    const hash = page.url.hash.slice(1);
    if (status !== 'ready' || !hash || hash === untrack(() => scrolledToHash)) return;
    let release: (() => void) | undefined;
    // The section that owns the anchor renders in the same tick this effect runs, so wait
    // for the DOM to catch up rather than querying a target that does not exist yet.
    void tick().then(() => {
      const target = document.getElementById(hash);
      if (!target) return;
      scrolledToHash = hash;
      release = scrollAndHold(target);
    });
    return () => release?.();
  });

  // The sections load their own data after the gate opens, so the page is still growing when
  // the first scroll is computed — and a scroll clamped to the shorter page stops short of
  // its target (measured: /my/profile#account-location stopped ~770px short). So scroll
  // again whenever the target moves on the page or the page's height changes, until the
  // reader scrolls on their own or a few seconds pass. Checked per frame rather than with a
  // ResizeObserver: the body is pinned to the window's height and the content overflows
  // it, so no single box both grows and covers what loads above the target. Returns the
  // release, for when the anchor or the page goes away first.
  const HOLD_MS = 3000;
  const READER_SCROLLS = ['wheel', 'touchstart', 'keydown', 'pointerdown'] as const;
  function scrollAndHold(target: HTMLElement): () => void {
    const until = performance.now() + HOLD_MS;
    let last = '';
    let frame = requestAnimationFrame(function check() {
      const place = `${target.getBoundingClientRect().top + scrollY}|${document.documentElement.scrollHeight}`;
      if (place !== last) {
        last = place;
        target.scrollIntoView({ behavior: scrollBehavior(), block: 'start' });
      }
      if (performance.now() < until) frame = requestAnimationFrame(check);
      else release();
    });
    for (const type of READER_SCROLLS) addEventListener(type, release, { passive: true });
    function release() {
      cancelAnimationFrame(frame);
      for (const type of READER_SCROLLS) removeEventListener(type, release);
    }
    return release;
  }
</script>

<svelte:head>
  <title>Profile — freehire</title>
</svelte:head>

<svelte:document onvisibilitychange={onVisibilityChange} />

<!-- The account shell (my/+layout) owns the container, auth gate, and noindex. The
     heading sits above the gate so the section is titled while it is still loading and
     whether or not a profile exists yet, the way every other /my section titles itself. -->
<div class="mb-4 flex flex-col gap-1 lg:mb-6">
  <div class="flex items-center gap-3">
    <AccountPageHeading class="min-w-0 flex-1">{s.title}</AccountPageHeading>
    <PlanBadge tier={currentUser()?.tier} />
  </div>
  <p class="text-sm text-muted-foreground max-lg:sr-only">{s.description}</p>
</div>

{#if status === 'loading'}
  <States state="loading" />
{:else if status === 'error'}
  <States state="error" message={s.loadError} onRetry={() => void load()} />
{:else}
  <!-- Above the tab strip: what is left to set up belongs to the account rather than to
       whichever section happens to be open — a card inside a section would be
       re-announced on every tab switch. It is one folded line; the Talent Network
       invitation rides inside it while steps remain, and stands alone once they don't. -->
  <div class="mb-6">
    <AccountSetupCard>
      {#snippet extra()}
        <div class="mt-4 [&>*]:mb-0">
          <TalentNetworkInvite />
        </div>
      {/snippet}
    </AccountSetupCard>
  </div>

  <!-- No separate "n/m sections" count: the tab dots already mark the empty sections, and
       a third progress meter beside the setup checklist read as clutter. -->
  <TabStrip {tabs} active={activeSectionId} label="Profile sections" panelId={PANEL_ID} class="mb-6" />

  <div id={PANEL_ID} role="tabpanel" aria-labelledby={tabStripId(PANEL_ID, activeSectionId)} tabindex="0">
    {@render children()}
  </div>
{/if}
