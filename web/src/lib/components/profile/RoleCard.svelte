<script lang="ts">
  // Role: specializations and level, editable inline — no separate "Role" tab to click
  // into (it's the one piece of the old identity header that doesn't carry enough content
  // to earn its own view, unlike Contacts/Location which do). Autosaves straight to
  // profileStore on every change, the same way the Skills view does.
  import { resolve } from '$app/paths';
  import { api } from '#lib/api.js';
  import { rankRoleMatches, type TitleReading } from '#lib/roleSearch.js';
  import { SPECIALIZATION_ALIASES } from '#lib/specializationAliases.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { format, t } from '#lib/i18n/t.js';
  import { messages } from '../ProfileForm.messages';
  import { CATEGORY_OPTIONS, SENIORITY_OPTIONS } from '#lib/facets.js';
  import { profileStore } from '#lib/profile.svelte.js';
  import { MAX_SPECIALIZATIONS } from '#lib/profileLimits.js';
  import { SaveStatus } from '#lib/saveStatus.svelte.js';
  import type { UserProfile } from '#lib/types.js';
  import SearchSelect from '../facets/SearchSelect.svelte';
  import SaveStatusLine from '../SaveStatus.svelte';
  import ProfileTitles from './ProfileTitles.svelte';
  import SeniorityPills from './SeniorityPills.svelte';

  let {
    profile,
    onProfileChanged,
  }: {
    profile: UserProfile;
    /** Fired after a Role change saves — the profile page's coverage reload and the
     *  profile-derived saved-search alert both need to stay in step with it, same as they
     *  did when Role lived behind ProfileForm's batched Save. */
    onProfileChanged?: () => void;
  } = $props();

  // Each half saves on its own, so each reports on its own label row. `specError` is the
  // limit check that stops a toggle before any write; a failed write is the status's.
  let specError = $state<string | null>(null);
  const s = $derived(t(messages, locale()));
  const specStatus = new SaveStatus();
  const levelStatus = new SaveStatus();

  // The title dictionary reads what is typed the way it files postings ("Senior Product
  // Manager" is Product at the senior level), so a full title finds its specialization even
  // when no label or alias spells it. Asked once typing settles; a failed read leaves the
  // label and alias matching on its own.
  let query = $state('');
  let reading = $state<(TitleReading & { q: string }) | null>(null);
  // The level of a picked title: picking clears the field, so it is kept until the next search.
  let pickedLevel = $state<string | null>(null);
  $effect(() => {
    const q = query.trim();
    if (!q) return;
    pickedLevel = null;
    if (q.length < 3) return;
    const controller = new AbortController();
    const timer = setTimeout(() => {
      api.readTitle(q, controller.signal).then(
        (r) => (reading = { ...r, q }),
        () => {},
      );
    }, 250);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  });
  const current = $derived(reading?.q === query.trim() ? reading : null);

  // The level the typed title states, offered beside the specialization it names.
  const offeredLevel = $derived.by(() => {
    const level = current?.seniority ?? pickedLevel;
    return level && !profile.seniorities.includes(level) ? level : null;
  });
  const levelLabel = (value: string) => SENIORITY_OPTIONS.find((o) => o.value === value)?.label ?? value;

  async function toggleSpecialization(value: string) {
    if (specStatus.saving) return;
    const has = profile.specializations.includes(value);
    if (!has && profile.specializations.length >= MAX_SPECIALIZATIONS) {
      specError = format(s.rolesLimit, { max: String(MAX_SPECIALIZATIONS) });
      return;
    }
    if (!has && current?.category === value) pickedLevel = current.seniority ?? null;
    specError = null;
    const next = has ? profile.specializations.filter((v) => v !== value) : [...profile.specializations, value];
    await specStatus.run(async () => {
      await profileStore.updateSpecializations(next);
      onProfileChanged?.();
    });
  }

  // Level is a free multi-select with no floor, unlike the specializations above: someone
  // who is between levels ("senior or lead") is stating both, and someone who wants to stop
  // stating one at all must be able to — a profile that cannot go back to silent would make
  // the wizard's answer permanent. The account-setup card simply re-opens its step when the
  // list empties, which is the honest reading of "no level stated".
  async function toggleSeniority(value: string) {
    if (levelStatus.saving) return;
    const next = profile.seniorities.includes(value)
      ? profile.seniorities.filter((v) => v !== value)
      : [...profile.seniorities, value];
    await levelStatus.run(async () => {
      await profileStore.updateSeniorities(next);
      onProfileChanged?.();
    });
  }
</script>

<!-- `account-role` is the anchor the account-setup checklist's role step links to (see
     accountCompleteness.ts). It sits on the whole card, not on either half, because that
     step asks for both together — "what you do, and at what level". `scroll-mt-20` clears
     the sticky `h-14` TopBar. -->
<div id="account-role" class="flex scroll-mt-20 flex-col gap-6">
  <div class="flex flex-col gap-2">
    <div class="flex items-baseline justify-between">
      <span class="text-sm font-medium">{s.roles}</span>
      <span class="flex items-baseline gap-3">
        <SaveStatusLine status={specStatus} />
        <span class="text-xs tabular-nums text-muted-foreground">
          {profile.specializations.length}/{MAX_SPECIALIZATIONS}
        </span>
      </span>
    </div>
    <div class={specStatus.saving ? 'pointer-events-none opacity-60' : ''}>
      <SearchSelect
        options={CATEGORY_OPTIONS}
        searchAliases={SPECIALIZATION_ALIASES}
        match={(options, filter) => rankRoleMatches(options, filter, SPECIALIZATION_ALIASES, current)}
        bind:filter={query}
        include={profile.specializations}
        placeholder={s.searchRoles}
        cap={6}
        onToggle={toggleSpecialization}
        clearOnSelect
      />
    </div>
    {#if offeredLevel}
      {@const level = offeredLevel}
      <div class="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <span>{s.titleLevel}</span>
        <button
          type="button"
          onclick={() => toggleSeniority(level)}
          disabled={levelStatus.saving}
          aria-label={format(s.addTitleLevel, { level: levelLabel(level) })}
          class="rounded-full border border-border bg-card px-2.5 py-0.5 font-medium text-foreground hover:bg-accent"
          >+ {levelLabel(level)}</button
        >
      </div>
    {/if}
    <p class="text-xs text-muted-foreground">{s.rolesHint}</p>
    {#if profile.specializations.length > 0}
      <a
        href={resolve(`/jobs?${new URLSearchParams({ category: profile.specializations.join(',') })}`)}
        class="text-sm text-primary underline underline-offset-4">{s.findRoleJobs}</a
      >
    {/if}
    {#if specError}
      <p class="text-xs text-destructive">{specError}</p>
    {/if}
  </div>

  <ProfileTitles {profile} />

  <!-- Level lives beside Roles rather than in its own card: it was previously askable only
       inside the onboarding wizard, so a profile whose level needed changing had no surface
       at all. The control itself is the wizard's own, shared (SeniorityPills). -->
  <div class="flex flex-col gap-2">
    <div class="flex flex-wrap items-baseline justify-between gap-2">
      <span class="text-sm font-medium">{s.level}</span>
      <SaveStatusLine status={levelStatus} />
    </div>
    <p class="text-xs text-muted-foreground">{s.levelHint}</p>
    <SeniorityPills selected={profile.seniorities} onToggle={toggleSeniority} busy={levelStatus.saving} />
  </div>
</div>
