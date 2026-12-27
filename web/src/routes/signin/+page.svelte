<script lang="ts">
  // The dedicated credential page: register, sign in, and password recovery, all in
  // one place — every "sign in" entry point in the app funnels here rather than
  // opening a dialog over whatever page it was clicked from. Reached via `signinUrl()`
  // (#lib/signin), which every caller uses so the query params below can't drift:
  // the onboarding flow's "Save my matches" (`returnTo` /onboarding, which carries the
  // visitor's draft into the new account); every guarded route's server-side load
  // (`redirect(302, ...)` when signed out); TopBar's global handler for a failed OAuth
  // callback (`?error=oauth`, appended by the backend to whatever `returnTo` an OAuth
  // attempt started with — see below); and explicit "Sign in" links/buttons.
  //
  // Which of the four screens is showing lives in the URL hash (#register, #login,
  // #forgot, #reset) as well as in `mode` — every switch writes both, so the address
  // bar always names the screen actually on it. That's what makes "the register
  // form" or "the reset-password form" a real, sharable/bookmarkable/refreshable
  // URL instead of only reachable by clicking through from #login.
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import { gotoPath } from '#lib/gotoPath.js';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { X } from '@lucide/svelte';
  import { api, ApiError, isCrossSiteRefusal } from '#lib/api.js';
  import { credentialErrorMessage } from '#lib/credentialErrorMessage.js';
  import { login, register } from '#lib/auth.svelte.js';
  import { loadOAuthProviders, PROVIDER_LABELS } from '#lib/oauthProviders.js';
  import { safeRedirect } from '#lib/safeRedirect.js';
  import { focusTrap } from '#lib/actions/focusTrap.js';
  import AuthBrandPanel from '#lib/components/AuthBrandPanel.svelte';
  import EmailCodeSignIn from '#lib/components/EmailCodeSignIn.svelte';
  import BrandMark from '#lib/components/BrandMark.svelte';
  import { Alert, Button, ProviderIcon, buttonVariants, cn } from '#lib/ui/index.js';

  // Validated the same way every other returnTo in the app is (safeRedirect:
  // same-origin relative path only), since it arrives as a query param a visitor's
  // browser holds.
  const returnTo = $derived(safeRedirect(page.url.searchParams.get('returnTo')) ?? '/');

  // Where the close button (and Escape) go — deliberately a SEPARATE param from
  // `returnTo`, for a caller whose success destination is not where a visitor who gives
  // up should land. Falls back to `returnTo` for any caller that only ever had one
  // destination (closing the page from the onboarding flow returns to its results).
  const cancelTo = $derived(safeRedirect(page.url.searchParams.get('cancelTo')) ?? returnTo);

  type Mode = 'register' | 'login' | 'forgot' | 'reset';

  // The hash names the screen once landed here (see the header comment), but a
  // fragment never reaches the server — so a caller-requested mode arrives as
  // `?mode=login` instead (see signinUrl()'s own doc comment), which IS visible at
  // SSR time and is what keeps the server-rendered screen from ever showing the
  // wrong form. The hash still wins when both are present (an in-page switch, or a
  // visitor who edited the URL by hand). `?error=oauth` (a failed OAuth callback —
  // see TopBar.svelte's global handler) is always a sign-IN attempt too.
  function initialMode(): Mode {
    switch (page.url.hash.slice(1)) {
      case 'login':
        return 'login';
      case 'forgot':
        return 'forgot';
      case 'reset':
        return 'reset';
      case 'register':
        return 'register';
    }
    if (page.url.searchParams.get('mode') === 'login') return 'login';
    return page.url.searchParams.get('error') === 'oauth' ? 'login' : 'register';
  }
  let mode = $state<Mode>(initialMode());
  // Register and sign-in default to a mailed code (one field, no password); the password
  // form stays one click away for the accounts that have one.
  let byCode = $state(true);
  const codeForm = $derived((mode === 'register' || mode === 'login') && byCode);

  // Keeps the URL's hash pointing at whatever screen is actually showing —
  // `replaceState` so switching modes doesn't spam browser history, `reset: false`
  // since the hash names a screen, not an in-page anchor to jump to.
  function syncHash(next: Mode) {
    // eslint-disable-next-line svelte/no-navigation-without-resolve -- a hash-only change on this same page, not a route
    void goto(`#${next}`, { replaceState: true, reset: false });
  }

  // Without cookies nobody stays signed in: the server accepts the code, the browser drops the
  // session, and the visitor is a guest again with no word of why. Asked by writing one, because
  // `navigator.cookieEnabled` answers true in Chromium even where this site's are blocked.
  let cookiesBlocked = $state(false);
  function keepsCookies(): boolean {
    try {
      document.cookie = 'hire_cookie_check=1; Path=/; SameSite=Lax';
      const kept = document.cookie.includes('hire_cookie_check=1');
      document.cookie = 'hire_cookie_check=; Path=/; Max-Age=0';
      return kept;
    } catch {
      return false;
    }
  }

  onMount(() => {
    // Canonicalizes the URL on arrival too: a visit with no hash (or a stray one)
    // still ends up on the hash matching the screen it actually shows.
    syncHash(mode);
    cookiesBlocked = !keepsCookies();
  });

  let email = $state('');
  let password = $state('');
  let code = $state('');
  // Seeded from `?error=oauth`, not read reactively: the query param is only ever
  // meant to prime the FIRST render, and clearing it must not make it reappear if a
  // later `switchMode()` re-reads it.
  let error = $state<string | null>(
    page.url.searchParams.get('error') === 'oauth' ? 'Sign-in failed. Please try again.' : null,
  );
  let notice = $state<string | null>(null);
  let submitting = $state(false);

  const providerLabels = PROVIDER_LABELS;
  let providers = $state<string[]>([]);
  void loadOAuthProviders().then((names) => (providers = names));

  const titles: Record<Mode, string> = {
    register: 'Create your account',
    login: 'Sign in',
    forgot: 'Reset your password',
    reset: 'Set a new password',
  };
  const isRecovery = $derived(mode === 'forgot' || mode === 'reset');

  function subtitleFor(m: Mode): string {
    if (m === 'register') return 'Free. Your CV, matches and alerts in one place.';
    if (m === 'login') return 'Welcome back.';
    if (m === 'reset') return notice ?? 'Enter the code we sent and a new password.';
    return "We'll email you a code to reset your password.";
  }
  const subtitle = $derived(subtitleFor(mode));

  function messageFor(e: unknown): string {
    if (e instanceof ApiError) {
      if (mode === 'register' && e.status === 409) return 'That email is already registered — sign in instead.';
      if (e.status === 429) return 'A code was just sent — check your inbox.';
      if (e.status === 503) return 'Email delivery is unavailable right now.';
      if (isRecovery && e.status === 400) return 'That code is not valid or has expired, or the password is too short.';
      // The server refuses any sign-in that names another site in Origin/Referer — or
      // whose own Sec-Fetch-Site header says cross-site — before it reads the
      // credentials (login-CSRF defence). A person can only hit this from a stale tab
      // on a foreign origin or a blocked privacy extension, so say where to sign in
      // from instead of apologizing for a fault.
      if (isCrossSiteRefusal(e))
        return 'For safety, authentication requests from other sites are refused. Open freehire in its own tab and try again.';
    }
    return credentialErrorMessage(e) ?? 'Something went wrong. Please try again.';
  }

  // Ask for a reset code. The server answers the same way whether or not the address
  // has an account, so the UI must not imply that a code is on its way to a real one.
  async function requestReset() {
    error = null;
    submitting = true;
    try {
      await api.forgotPassword(email);
      notice = 'If that address has an account, a code is on its way. It expires in 15 minutes.';
      mode = 'reset';
      syncHash('reset');
    } catch (err) {
      error = messageFor(err);
    } finally {
      submitting = false;
    }
  }

  // Set the new password, then sign in with it: the reset revokes every session, so
  // there is nothing to carry over.
  async function completeReset() {
    error = null;
    submitting = true;
    try {
      await api.resetPassword(email, code.trim(), password);
      await login(email, password);
      void gotoPath(returnTo);
    } catch (err) {
      error = messageFor(err);
    } finally {
      submitting = false;
    }
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (mode === 'forgot') return requestReset();
    if (mode === 'reset') return completeReset();
    error = null;
    submitting = true;
    try {
      await (mode === 'register' ? register : login)(email, password);
      void gotoPath(returnTo);
    } catch (err) {
      error = messageFor(err);
    } finally {
      submitting = false;
    }
  }

  // Every mode change clears whatever the previous step was saying, so a stale error
  // or notice never bleeds into the next screen — and updates the hash to match.
  function switchMode(next: Mode) {
    mode = next;
    error = null;
    notice = null;
    syncHash(next);
  }

  function leave() {
    void gotoPath(cancelTo);
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') leave();
  }

  const inputClass =
    'rounded-md border border-border bg-background px-4 py-3 text-base focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

  // The size every full-width button in this column shares — the provider buttons
  // and the submit button — so the choices read as equally weighted. Named once so
  // the two cannot drift apart; only their fill and weight differ.
  const buttonSizeClass = 'h-12 rounded-lg px-5 text-base';
</script>

<!-- `noindex, nofollow`, and the second half is the one that matters. This page has
     nothing to index — but it is reached by a URL carrying `returnTo`, so a crawler
     walking the catalogue finds a distinct one on every job page, and the four OAuth
     buttons below are what it follows next. Measured 2026-09-20: 127,799 fetches of
     this page across 41,180 URLs, and 11,032 bot-initiated redirects into Google,
     LinkedIn, Apple and GitHub authorization.
     #lib/robots disallows /signin as well, and this tag is NOT a duplicate of it:
     the crawler that did most of the above never once fetched robots.txt in five
     days of 120k-200k requests a day, while it does fetch and parse this HTML.
     Written into the existing head rather than through <Seo>, which would also emit
     a canonical and an Open Graph card — the opposite of what this page wants. -->
<svelte:head>
  <title>{titles[mode]} · freehire</title>
  <meta name="robots" content="noindex, nofollow" />
</svelte:head>

<svelte:window onkeydown={onKeydown} />

<div
  class="fixed inset-0 z-50 flex bg-background"
  role="dialog"
  aria-modal="true"
  aria-label={titles[mode]}
  {@attach focusTrap()}
>
  <AuthBrandPanel />

  <div class="no-scrollbar relative flex flex-1 flex-col overflow-y-auto">
    <button
      type="button"
      onclick={leave}
      aria-label="Close"
      class="absolute right-5 top-5 flex size-8 items-center justify-center rounded-lg border border-border text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
    >
      <X class="size-4" />
    </button>

    <div class="m-auto flex w-full max-w-sm flex-col gap-6 px-5 py-16">
      <div class="lg:hidden">
        <a href={resolve('/')} class="flex items-center gap-2 text-sm font-semibold tracking-tight">
          <BrandMark />
          freehire
        </a>
      </div>

      <div>
        <h1 class="text-xl font-semibold tracking-tight">{titles[mode]}</h1>
        <p class="mt-1 text-sm text-muted-foreground">{subtitle}</p>
      </div>

      {#if cookiesBlocked}
        <Alert variant="destructive">
          Your browser blocks cookies, and signing in does not work without them. Allow cookies for this site, then
          reload the page.
        </Alert>
      {/if}

      {#if providers.length > 0 && !isRecovery}
        <div class="flex flex-col gap-3">
          {#each providers as provider (provider)}
            <!-- An API address, not a page: without the reload flag the router reports a 404 before it
                 lets the browser go there. -->
            <Button
              variant="outline"
              class={buttonSizeClass}
              href={`/api/v1/auth/oauth/${provider}/start?returnTo=${encodeURIComponent(returnTo)}`}
              data-sveltekit-reload
            >
              <ProviderIcon {provider} class="size-5" />
              Continue with {providerLabels[provider]}
            </Button>
          {/each}
        </div>
        <div class="flex items-center gap-3 text-xs text-muted-foreground">
          <span class="h-px flex-1 bg-border"></span>
          or
          <span class="h-px flex-1 bg-border"></span>
        </div>
      {/if}

      {#if codeForm}
        <EmailCodeSignIn
          submitLabel={mode === 'register' ? 'Create account with email' : 'Sign in with email'}
          onsignedin={() => void gotoPath(returnTo)}
        />
        {#if error}
          <p class="text-sm text-destructive">{error}</p>
        {/if}
      {:else}
        <form class="flex flex-col gap-3" onsubmit={submit}>
          <label class="flex flex-col gap-1 text-sm">
            <span class="text-muted-foreground">Email</span>
            <input type="email" bind:value={email} required autocomplete="email" class={inputClass} />
          </label>

          {#if mode === 'reset'}
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-muted-foreground">Code from the email</span>
              <input
                bind:value={code}
                inputmode="numeric"
                autocomplete="one-time-code"
                maxlength={6}
                required
                class={[inputClass, 'tracking-widest']}
              />
            </label>
          {/if}

          {#if mode !== 'forgot'}
            <label class="flex flex-col gap-1 text-sm">
              <span class="text-muted-foreground">{mode === 'reset' ? 'New password' : 'Password'}</span>
              <input
                type="password"
                bind:value={password}
                required
                minlength={mode === 'login' ? undefined : 8}
                autocomplete={mode === 'login' ? 'current-password' : 'new-password'}
                class={inputClass}
              />
            </label>
          {/if}

          {#if error}
            <p class="text-sm text-destructive">{error}</p>
          {/if}

          <button
            type="submit"
            disabled={submitting}
            class={cn(buttonVariants({ variant: 'cta' }), buttonSizeClass, 'mt-1 font-semibold disabled:opacity-60')}
          >
            {submitting ? 'Please wait…' : titles[mode]}
          </button>
        </form>
      {/if}

      {#if mode === 'register' || mode === 'login'}
        <p class="-mt-3 text-center text-sm">
          <button
            type="button"
            onclick={() => {
              byCode = !byCode;
              error = null;
            }}
            class="text-muted-foreground underline-offset-4 hover:underline"
          >
            {byCode ? 'Use a password instead' : 'Email me a code instead'}
          </button>
        </p>
      {/if}

      {#if mode === 'login' && !byCode}
        <p class="text-center text-sm">
          <button
            type="button"
            onclick={() => switchMode('forgot')}
            class="text-muted-foreground underline-offset-4 hover:underline"
          >
            Forgot your password?
          </button>
        </p>
      {/if}

      {#if isRecovery}
        <p class="text-center text-sm text-muted-foreground">
          <button
            type="button"
            onclick={() => switchMode('login')}
            class="font-medium text-foreground underline-offset-4 hover:underline"
          >
            Back to sign in
          </button>
        </p>
      {:else}
        <p class="text-center text-sm text-muted-foreground">
          {mode === 'register' ? 'Already have an account?' : "Don't have an account?"}
          <button
            type="button"
            onclick={() => switchMode(mode === 'register' ? 'login' : 'register')}
            class="font-medium text-foreground underline-offset-4 hover:underline"
          >
            {mode === 'register' ? 'Sign in' : 'Create one'}
          </button>
        </p>
      {/if}
    </div>
  </div>
</div>

<style>
  /* Same pattern as /onboarding's step content: scrolls without a visible
     scrollbar, so the form panel reads as a page rather than a scroll pane
     with a rail. */
  .no-scrollbar {
    scrollbar-width: none;
    -ms-overflow-style: none;
  }
  .no-scrollbar::-webkit-scrollbar {
    display: none;
  }
</style>
