<script lang="ts">
  // Passwordless sign-in: one email field, then the six-digit code the server mails. The
  // same two steps sign into an existing account or create a new one — the server never
  // says which until the code is spent, so the copy here must not either.
  import { api, ApiError, isCrossSiteRefusal } from '#lib/api.js';
  import { signInWithCode } from '#lib/auth.svelte.js';
  import { Button, Input, cn } from '#lib/ui/index.js';

  interface Props {
    /** The first step's button. */
    submitLabel?: string;
    /** `row` puts the field beside its button (a banner); `stack` is a full-width form. */
    layout?: 'row' | 'stack';
    /** Called once the session exists; `created` is true for a new account. */
    onsignedin: (created: boolean) => void | Promise<void>;
    class?: string;
  }
  let { submitLabel = 'Continue with email', layout = 'stack', onsignedin, class: className }: Props = $props();

  let email = $state('');
  let code = $state('');
  /** The address a code went to; set means the code step is showing. */
  let sentTo = $state<string | null>(null);
  let notice = $state<string | null>(null);
  let error = $state<string | null>(null);
  let busy = $state(false);

  function messageFor(e: unknown): string {
    if (isCrossSiteRefusal(e))
      return 'For safety, sign-in requests from other sites are refused. Open freehire in its own tab and try again.';
    if (e instanceof ApiError) {
      if (e.status === 400) return sentTo ? 'That code is wrong or has expired.' : 'Enter a valid email address.';
      if (e.status === 403) return 'This account is suspended.';
      if (e.status === 503) return 'Email delivery is unavailable right now. Try again later.';
    }
    return 'Something went wrong. Please try again.';
  }

  async function send(address: string) {
    error = null;
    busy = true;
    try {
      await api.requestSignInCode(address);
      notice = `We sent a 6-digit code to ${address}. It expires in 15 minutes.`;
      sentTo = address;
    } catch (e) {
      if (e instanceof ApiError && e.status === 429 && e.body?.code === 'too_many_codes') {
        // The hourly cap: a recent code may still work, but promise neither it nor a retry soon.
        notice = `Too many codes were sent to ${address} this hour. Enter a recent one, or try again in an hour.`;
        sentTo = address;
      } else if (e instanceof ApiError && e.status === 429) {
        // The cooldown: a code went out under a minute ago and still works.
        notice = `A code was already sent to ${address}. Check your inbox, or ask for a new one in a minute.`;
        sentTo = address;
      } else {
        error = messageFor(e);
      }
    } finally {
      busy = false;
    }
  }

  async function verify() {
    if (!sentTo) return;
    error = null;
    busy = true;
    try {
      const { created } = await signInWithCode(sentTo, code.trim());
      await onsignedin(created);
    } catch (e) {
      error = messageFor(e);
    } finally {
      busy = false;
    }
  }

  function onsubmit(e: SubmitEvent) {
    e.preventDefault();
    if (busy) return;
    void (sentTo ? verify() : send(email.trim()));
  }

  function changeEmail() {
    sentTo = null;
    code = '';
    notice = null;
    error = null;
  }

  const row = $derived(layout === 'row');
</script>

<form class={cn('flex flex-col gap-2', className)} {onsubmit}>
  {#if sentTo}
    <p class="text-sm text-muted-foreground" aria-live="polite">{notice}</p>
    <div class={cn('flex gap-2', row ? 'flex-wrap items-center' : 'flex-col')}>
      <label class={cn('flex flex-col gap-1 text-sm', row && 'min-w-0 flex-1')}>
        <span class="sr-only">Code from the email</span>
        <Input
          bind:value={code}
          inputmode="numeric"
          autocomplete="one-time-code"
          pattern={'[0-9]{6}'}
          maxlength={6}
          required
          placeholder="6-digit code"
          aria-label="Code from the email"
          class={cn('w-full tracking-widest', !row && 'h-12 px-4 text-base')}
        />
      </label>
      <Button type="submit" variant="cta" disabled={busy} class={cn(!row && 'h-12 text-base')}>
        {busy ? 'Please wait…' : 'Sign in'}
      </Button>
    </div>
    <div class="flex flex-wrap gap-x-4 gap-y-1 text-sm">
      <button
        type="button"
        class="text-muted-foreground underline-offset-4 hover:underline disabled:opacity-60"
        disabled={busy}
        onclick={changeEmail}
      >
        Use another email
      </button>
      <button
        type="button"
        class="text-muted-foreground underline-offset-4 hover:underline disabled:opacity-60"
        disabled={busy}
        onclick={() => sentTo && void send(sentTo)}
      >
        Send a new code
      </button>
    </div>
  {:else}
    <div class={cn('flex gap-2', row ? 'flex-wrap items-center' : 'flex-col')}>
      <label class={cn('flex flex-col gap-1 text-sm', row && 'min-w-0 flex-1')}>
        <span class={row ? 'sr-only' : 'text-muted-foreground'}>Email</span>
        <Input
          type="email"
          bind:value={email}
          required
          autocomplete="email"
          placeholder={row ? 'you@example.com' : undefined}
          class={cn('w-full', !row && 'h-12 px-4 text-base')}
        />
      </label>
      <Button type="submit" variant="cta" disabled={busy} class={cn(!row && 'h-12 text-base')}>
        {busy ? 'Please wait…' : submitLabel}
      </Button>
    </div>
  {/if}
  {#if error}
    <p class="text-sm text-destructive" role="alert">{error}</p>
  {/if}
</form>
