<script lang="ts">
  import type { Snippet } from 'svelte';
  import { onMount } from 'svelte';
  import { LogIn } from '@lucide/svelte';
  import { isAuthenticated } from '#lib/auth.svelte.js';
  import { loadOAuthProviders } from '#lib/oauthProviders.js';
  import { Button, ProviderIcon } from '#lib/ui/index.js';
  import FlowStep from './FlowStep.svelte';

  // Onboarding's first step for a visitor without an account: sign in with LinkedIn, which
  // creates the account and comes back here for the CV, or skip it. The CV step (`children`)
  // follows once this one is done; with LinkedIn sign-in off, it is all there is.
  let {
    here,
    skipped,
    onskip,
    children,
  }: {
    /** This page, for the sign-in to come back to. */
    here: string;
    skipped: boolean;
    onskip: () => void;
    children: Snippet;
  } = $props();

  let enabled = $state(false);
  onMount(() => void loadOAuthProviders().then((names) => (enabled = names.includes('linkedin'))));
</script>

{#if enabled && !skipped && !isAuthenticated()}
  <FlowStep icon={LogIn} title="Sign in with LinkedIn" subtitle="One click, no password. Your CV comes next.">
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
  {#if enabled}
    <FlowStep icon={LogIn} title={isAuthenticated() ? 'Signed in' : 'LinkedIn skipped'} state="done" />
  {/if}
  {@render children()}
{/if}
