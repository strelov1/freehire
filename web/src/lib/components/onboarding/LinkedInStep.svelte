<script lang="ts">
  import type { Snippet } from 'svelte';
  import { onMount } from 'svelte';
  import { ClipboardPaste, ExternalLink, LogIn, UserRound } from '@lucide/svelte';
  import { isAuthenticated } from '#lib/auth.svelte.js';
  import { loadOAuthProviders } from '#lib/oauthProviders.js';
  import { Button, Input, ProviderIcon } from '#lib/ui/index.js';
  import FlowStep from './FlowStep.svelte';

  // Onboarding's first step: sign in with LinkedIn (which creates the account and comes back
  // here), then the profile link, whose public page fills the profile in place of a CV. A
  // visitor signed in already starts at the link. Skipping either leads to the CV step
  // (`children`); with LinkedIn sign-in off, the CV step is all there is.
  let {
    here,
    url = $bindable(''),
    skipped,
    linkError,
    onskip,
    onimport,
    children,
  }: {
    /** This page, for the sign-in to come back to. */
    here: string;
    /** The profile link as typed; the page keeps it, so a failed import can be retried. */
    url?: string;
    skipped: boolean;
    /** Why the last import failed, if it did. */
    linkError: string | null;
    onskip: () => void;
    onimport: (url: string) => void;
    children: Snippet;
  } = $props();

  let enabled = $state(false);
  // Pasting from the clipboard is offered only where the browser can read it on a click.
  let canPaste = $state(false);
  onMount(() => {
    canPaste = typeof navigator.clipboard?.readText === 'function';
    void loadOAuthProviders().then((names) => (enabled = names.includes('linkedin')));
  });

  // A profile address, however it was copied; the server is the one that checks it.
  const PROFILE = /linkedin\.com\/in\/[^/?#\s]+/i;

  function submit(e: SubmitEvent) {
    e.preventDefault();
    const link = url.trim();
    if (link) onimport(link);
  }

  // A profile link pasted into the field imports at once: there is nothing left to type.
  function pasted(e: ClipboardEvent) {
    const text = e.clipboardData?.getData('text').trim() ?? '';
    if (!PROFILE.test(text)) return;
    e.preventDefault();
    url = text;
    onimport(text);
  }

  // The member copied their address on LinkedIn: take it from the clipboard and import.
  async function pasteFromClipboard() {
    const text = await navigator.clipboard.readText().then(
      (t) => t.trim(),
      () => null, // permission refused: the field still takes a paste
    );
    // Refused, or while it was read the member skipped LinkedIn or typed a link of their own.
    if (text === null || skipped || url.trim() !== '') return;
    url = text;
    if (PROFILE.test(text)) onimport(text);
  }
</script>

{#if !enabled || skipped}
  {#if enabled}
    <FlowStep icon={LogIn} title="LinkedIn skipped" state="done" />
  {/if}
  {@render children()}
{:else if !isAuthenticated()}
  <FlowStep icon={LogIn} title="Sign in with LinkedIn" subtitle="One click, no password. Your profile comes next.">
    <div class="flex flex-col items-center gap-1 py-2">
      <!-- LinkedIn's own blue, not the brand green: the button reads as the provider's sign-in. -->
      <Button
        variant="primary"
        class="bg-linkedin text-white hover:bg-linkedin-strong hover:opacity-100"
        href={`/api/v1/auth/oauth/linkedin/start?returnTo=${encodeURIComponent(here)}`}
      >
        <ProviderIcon provider="linkedin" class="size-4" />
        Continue with LinkedIn
      </Button>
      <Button variant="ghost" size="sm" onclick={onskip}>Skip</Button>
    </div>
  </FlowStep>
{:else}
  <FlowStep icon={LogIn} title="Signed in" state="done" />
  <FlowStep
    icon={UserRound}
    title="Bring your LinkedIn profile"
    subtitle="Open your profile, copy its address and paste it here: we read your experience, education and about from its public page."
  >
    <!-- LinkedIn sends a signed-in member from /in/me/ to their own profile, whose address they
         copy back here; sign-in with LinkedIn does not share that address. -->
    <!-- eslint-disable svelte/no-navigation-without-resolve -- an external page -->
    <Button
      variant="outline"
      class="self-start"
      href="https://www.linkedin.com/in/me/"
      target="_blank"
      rel="noopener noreferrer"
    >
      <ExternalLink class="size-4" />
      Open my LinkedIn profile
    </Button>
    <!-- eslint-enable svelte/no-navigation-without-resolve -->
    <form class="flex flex-col gap-2" onsubmit={submit} data-testid="onboarding-linkedin">
      <label for="onboarding-linkedin-url" class="flex items-center gap-1.5 text-sm font-medium">
        <ProviderIcon provider="linkedin" />
        Your LinkedIn profile link
      </label>
      <div class="flex gap-2">
        <Input
          id="onboarding-linkedin-url"
          class="flex-1"
          type="text"
          inputmode="url"
          autocomplete="url"
          placeholder="linkedin.com/in/your-name"
          bind:value={url}
          onpaste={pasted}
        />
        {#if canPaste && url.trim() === ''}
          <Button type="button" variant="primary" onclick={pasteFromClipboard}>
            <ClipboardPaste class="size-4" />
            Paste
          </Button>
        {:else}
          <Button type="submit" variant="primary" disabled={url.trim() === ''}>Import</Button>
        {/if}
      </div>
      {#if linkError}
        <p class="text-sm text-destructive" role="alert">{linkError}</p>
      {/if}
    </form>
    <Button variant="ghost" size="sm" class="self-center" onclick={onskip}>Skip, I'll upload a CV</Button>
  </FlowStep>
{/if}
