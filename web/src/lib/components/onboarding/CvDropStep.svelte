<script lang="ts">
  import { ArrowRight, FileUp } from '@lucide/svelte';
  import { resolve } from '$app/paths';
  import { RESUME_MAX_MB } from '#lib/api.js';
  import { isAuthenticated } from '#lib/auth.svelte.js';
  import { classifyInput } from '#lib/onboardingFlow.js';
  import { onboardingGate } from '#lib/onboardingGate.svelte.js';
  import { signinUrl } from '#lib/signin.js';
  import { Button } from '#lib/ui/index.js';

  // Onboarding's start: one field that takes whatever the visitor has — a PDF (picked here,
  // or dropped anywhere on the page, which the page handles), a pasted CV, or a phrase that
  // describes the search. A LinkedIn link cannot be read, so it gets a hint to export the
  // profile as a PDF instead. The page does the reading (`onfile`, `onwords`).
  let {
    text = $bindable(''),
    error,
    limited,
    here,
    returnTo,
    onfile,
    onwords,
    onskip,
  }: {
    /** The field as typed; the page keeps it, so a failed read can be retried. */
    text?: string;
    error: string | null;
    /** The last CV read hit the anonymous daily limit. */
    limited: boolean;
    /** This page, for a sign-in that should come back to it. */
    here: string;
    /** Where the visitor was headed before onboarding, if anywhere. */
    returnTo: string | null | undefined;
    onfile: (file: File) => void;
    /** Pasted CV text (`cv`) or a search phrase (`phrase`). */
    onwords: (text: string, kind: 'cv' | 'phrase') => void;
    onskip: () => void;
  } = $props();

  // Each names a skill, so the results show a fit, and leaves out a minimum pay, which keeps
  // only the jobs that state theirs: both fill the ten results on the live catalogue.
  const EXAMPLES = ['Senior Go engineer, remote', 'React developer, remote in Europe'];

  let fileInput = $state<HTMLInputElement>();
  const kind = $derived(classifyInput(text));

  function onPick(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const f = input.files?.[0];
    input.value = ''; // the same file can be picked again after an error
    if (f) onfile(f);
  }

  function submit(e: SubmitEvent) {
    e.preventDefault();
    if (kind === 'cv' || kind === 'phrase') onwords(text.trim(), kind);
  }

  function tryExample(example: string) {
    text = example;
    onwords(example, 'phrase');
  }

  // The field grows with what is pasted into it, up to a few lines; a CV scrolls inside.
  // Reading `text` re-runs the attachment on every change.
  function autosize(el: HTMLTextAreaElement) {
    void text;
    el.style.height = 'auto';
    el.style.height = `${Math.min(el.scrollHeight, 160)}px`;
  }
</script>

<form class="flex flex-col gap-3" onsubmit={submit}>
  <input type="file" accept="application/pdf,.pdf" class="hidden" bind:this={fileInput} onchange={onPick} />
  <div
    class="flex flex-col gap-2 rounded-xl border-2 border-dashed border-border bg-background p-2 transition-colors focus-within:border-brand"
  >
    <div class="flex items-start gap-2">
      <textarea
        bind:value={text}
        {@attach autosize}
        rows="1"
        aria-label="Paste your CV, or describe the job you want"
        placeholder="Paste your CV, or just type: “senior Go engineer, remote EU”"
        class="min-h-10 flex-1 resize-none bg-transparent px-2 py-2 text-base outline-none placeholder:text-muted-foreground sm:text-sm"
      ></textarea>
      <Button type="submit" variant="cta" class="shrink-0 gap-1.5" disabled={kind !== 'cv' && kind !== 'phrase'}>
        Show jobs <ArrowRight class="size-4" aria-hidden="true" />
      </Button>
    </div>
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-border px-1 pt-2">
      <Button variant="outline" size="sm" class="gap-1.5" onclick={() => fileInput?.click()}>
        <FileUp class="size-3.5" aria-hidden="true" /> Choose a PDF
      </Button>
      <span class="text-xs text-muted-foreground pointer-coarse:hidden">or drop it anywhere on this page</span>
      <span class="ml-auto text-xs text-muted-foreground">PDF up to {RESUME_MAX_MB}&nbsp;MB</span>
    </div>
  </div>

  {#if kind === 'linkedin'}
    <p class="text-sm text-muted-foreground text-pretty" role="status">
      We can't open LinkedIn links. On your LinkedIn profile choose
      <span class="font-medium text-foreground">More → Save to PDF</span>, then drop that PDF here — or paste the
      profile's text.
    </p>
  {:else if text.trim() === ''}
    <p class="flex flex-wrap items-baseline gap-x-3 gap-y-1 text-sm text-muted-foreground">
      Try:
      {#each EXAMPLES as example (example)}
        <button
          type="button"
          onclick={() => tryExample(example)}
          class="text-brand-strong underline decoration-dotted underline-offset-4 hover:decoration-solid"
        >
          {example}
        </button>
      {/each}
    </p>
  {/if}

  {#if error}
    <div class="flex flex-col gap-2 text-sm" role="alert">
      <p class="text-destructive">{error}</p>
      {#if limited && !isAuthenticated()}
        <p class="text-muted-foreground">
          Signed in, there is no daily limit — sign in and drop it again, or describe the job you want in a phrase.
        </p>
        <Button variant="outline" size="sm" class="self-start" href={signinUrl({ returnTo: here })}>
          Sign in or create an account
        </Button>
      {/if}
    </div>
  {/if}

  {#if !isAuthenticated()}
    <!-- Someone who already has an account came to sign in, not to be onboarded: their
         profile and CV are already stored, so the flow has nothing to add for them. -->
    <p class="flex flex-wrap gap-x-4 gap-y-1 text-sm text-muted-foreground">
      <span>
        Already have an account?
        <!-- eslint-disable svelte/no-navigation-without-resolve -- signinUrl() wraps resolve('/signin'); the rule can't see through the appended query -->
        <a
          href={signinUrl({ returnTo: returnTo ?? resolve('/'), mode: 'login' })}
          onclick={() => onboardingGate.skipAsGuest()}
          class="font-medium text-foreground underline-offset-4 hover:underline"
        >
          Sign in
        </a><!-- eslint-enable svelte/no-navigation-without-resolve -->
      </span>
      <button type="button" onclick={onskip} class="underline-offset-4 hover:text-foreground hover:underline">
        Create an account without a CV
      </button>
    </p>
  {/if}
</form>
