<script lang="ts">
  import { onMount } from 'svelte';
  import { ArrowRight, Check } from '@lucide/svelte';
  import { track } from '#lib/analytics.js';
  import { api } from '#lib/api.js';
  import { promptLogin, promptSignIn } from '#lib/signin.js';
  import type { CatalogScale } from '#lib/types.js';
  import { Button, Dialog } from '#lib/ui/index.js';

  let {
    company,
    directApply,
    url,
    onclose,
  }: { company: string; directApply: boolean; url: string; onclose: () => void } = $props();

  let open = $state(true);
  $effect(() => {
    if (!open) onclose();
  });

  // The second press of a double click, a double tap or a held Enter on Apply lands on
  // whatever the dialog put there, choosing for the reader. So it takes no click at first,
  // the backdrop's included.
  const SETTLE_MS = 400;
  function swallow(event: Event) {
    event.preventDefault();
    event.stopPropagation();
  }
  onMount(() => {
    const settle = () => window.removeEventListener('click', swallow, true);
    window.addEventListener('click', swallow, true);
    const timer = setTimeout(settle, SETTLE_MS);
    return () => {
      clearTimeout(timer);
      settle();
    };
  });

  // `undefined` while loading, which holds the tiles' place; `null` when there is nothing
  // true to show. An inexact snapshot zeroes figures, so it is not shown either.
  let scale = $state<CatalogScale | null | undefined>(undefined);
  onMount(() => {
    api
      .catalogScale()
      .then((figures) => {
        scale = figures.exact && figures.unique_open_jobs > 0 && figures.companies > 0 ? figures : null;
      })
      .catch(() => (scale = null));
  });

  const compact = new Intl.NumberFormat('en-US', { notation: 'compact', maximumFractionDigits: 1 });
  const tiles = $derived([
    { value: scale?.unique_open_jobs.toLocaleString('en-US'), label: 'open jobs' },
    { value: scale && compact.format(scale.companies), label: 'companies' },
    { value: '$0', label: 'the whole catalogue' },
  ]);

  const BENEFITS = [
    'See how well you match this job',
    'Get alerts for new jobs by email or Telegram',
    'Track every application in one place',
  ];

  function choose(choice: 'signin' | 'signup' | 'continue') {
    track(`signin_gate_${choice}`);
    open = false;
    // "Sign up" enters /onboarding first, which returns to this posting; it can be skipped
    // straight to the sign-up form.
    if (choice === 'signup') promptSignIn();
    else if (choice === 'signin') promptLogin();
    // The navigation the Apply click was holding back.
    else if (url) window.open(url, '_blank', 'noopener,noreferrer');
  }
</script>

<!-- A sheet at the bottom of a phone, a centred card from sm up. -->
<Dialog
  bind:open
  title={company.trim() ? `Apply to ${company}` : 'Apply for this job'}
  description={
    directApply
      ? 'Sign in to apply — your CV goes straight to the employer.'
      : 'Create a free account, or go straight there.'
  }
  class="mb-0 w-full max-w-full rounded-b-none wrap-anywhere sm:mb-auto sm:max-w-md sm:rounded-b-xl"
>
  <div class="flex flex-col gap-4">
    {#if scale !== null}
      <dl class="figures grid grid-cols-3 gap-2 text-center">
        {#each tiles as tile (tile.label)}
          <div class="flex flex-col-reverse justify-end rounded-lg border border-border px-1 py-2">
            <dt class="text-xs text-muted-foreground">{tile.label}</dt>
            <dd class="text-sm font-bold whitespace-nowrap tabular-nums sm:text-base">{tile.value ?? '\u00a0'}</dd>
          </div>
        {/each}
      </dl>
    {/if}

    <ul class="extra flex flex-col gap-2 text-sm">
      {#each BENEFITS as benefit (benefit)}
        <li class="flex items-start gap-2">
          <Check class="mt-0.5 size-4 shrink-0 text-brand-strong" aria-hidden="true" />
          {benefit}
        </li>
      {/each}
    </ul>

    <div class="extra flex flex-wrap items-center justify-between gap-x-3 gap-y-1 rounded-lg bg-secondary px-3 py-2">
      <span class="text-sm font-semibold">Search jobs inside your AI agent.</span>
      <img
        src="/brands/agent-logos.svg"
        alt="Claude, ChatGPT, Claude Code, Codex, Antigravity CLI, Grok Build and Grok Bot"
        width="213"
        height="53"
        class="h-8 w-auto"
      />
    </div>

    <div class="flex flex-col gap-2">
      <Button variant="primary" size="lg" class="w-full" onclick={() => choose('signup')}>Sign up free</Button>
      {#if !directApply}
        <Button variant="outline" size="lg" class="w-full" onclick={() => choose('continue')}>
          Continue to employer
          <ArrowRight class="size-4" aria-hidden="true" />
        </Button>
      {/if}
    </div>

    <p class="text-center text-sm text-muted-foreground">
      Already have an account?
      <Button
        variant="ghost"
        size="sm"
        class="h-auto px-1 py-0.5 text-foreground underline"
        onclick={() => choose('signin')}
      >
        Sign in
      </Button>
    </p>
  </div>
</Dialog>

<style>
  /* On a short screen the dialog scrolled its close button away and hid the way to the
     employer below the fold, so what only persuades goes first. */
  @media (max-height: 37.5rem) {
    .extra {
      display: none;
    }
  }

  /* A phone on its side. */
  @media (max-height: 28rem) {
    .figures {
      display: none;
    }
  }
</style>
