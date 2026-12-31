<script lang="ts">
  import AccountPageHeading from '#lib/components/AccountPageHeading.svelte';
  import { Building2, Mail, ShieldAlert } from '@lucide/svelte';
  import { page } from '$app/state';
  import { api, ApiError } from '#lib/api.js';
  import { isAuthenticated } from '#lib/auth.svelte.js';
  import { employerAccount } from '#lib/employerAccount.svelte.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { format, t } from '#lib/i18n/t.js';
  import { messages } from './EmployerView.messages';
  import type { EmployerCompany } from '#lib/types.js';
  import { Button, Input } from '#lib/ui/index.js';
  import States from './States.svelte';
  import EmployerDashboard from './EmployerDashboard.svelte';

  // Which pane of the claimed company's dashboard this route shows; an account that has
  // not claimed a company sees the claim flow on either.
  let { section }: { section: 'profile' | 'vacancies' | 'applications' } = $props();

  const s = $derived(t(messages, locale()));

  // The load, distinguishing "no account" (company === null) from "still loading"
  // (status === 'loading') from a genuine fetch failure — three different renders.
  let status = $state<'loading' | 'ready' | 'error'>('loading');
  let company = $state<EmployerCompany | null>(null);

  async function load() {
    status = 'loading';
    try {
      company = await api.getEmployerCompany();
      status = 'ready';
    } catch {
      status = 'error';
    }
  }
  $effect(() => {
    if (isAuthenticated()) void load();
  });

  // ── Claim form ─────────────────────────────────────────────────────────
  let companyName = $state('');
  // `?company=<slug>` (the "I'm the employer" link on a company page) names a
  // company the catalogue lists: claim that exact one by slug instead of a typed name, so
  // the claim lands on the company the crawled vacancies belong to. A slug that does not
  // resolve falls back to the typed form.
  const claimSlug = $derived(page.url.searchParams.get('company') ?? '');
  let claimTarget = $state<{ slug: string; name: string } | null>(null);
  // True while the slug is being looked up: submitting then would send the typed name and
  // could reserve a different company than the one the link named.
  let lookingUp = $state(false);
  $effect(() => {
    const slug = claimSlug;
    claimTarget = null;
    lookingUp = !!slug;
    if (!slug) return;
    api
      .getCompany(slug, 1, 0)
      .then((d) => {
        if (slug === claimSlug) claimTarget = { slug, name: d.company.name };
      })
      .catch(() => {})
      .finally(() => {
        if (slug === claimSlug) lookingUp = false;
      });
  });
  let workEmail = $state('');
  let claiming = $state(false);
  let claimError = $state<string | null>(null);

  const canClaim = $derived(!claiming && !lookingUp && (!!claimTarget || !!companyName.trim()) && !!workEmail.trim());

  async function submitClaim(e: SubmitEvent) {
    e.preventDefault();
    if (!canClaim) return;
    claiming = true;
    claimError = null;
    try {
      company = await api.claimCompany(
        claimTarget ? { slug: claimTarget.slug } : { name: companyName.trim() },
        workEmail.trim(),
      );
      employerAccount.markAccount();
    } catch (err) {
      claimError = err instanceof ApiError ? err.message : s.loadError;
    } finally {
      claiming = false;
    }
  }

  // ── Confirm step ───────────────────────────────────────────────────────
  let code = $state('');
  let confirming = $state(false);
  let confirmError = $state<string | null>(null);

  async function submitConfirm(e: SubmitEvent) {
    e.preventDefault();
    if (confirming || !code.trim() || !company) return;
    confirming = true;
    confirmError = null;
    try {
      company = await api.confirmEmployerClaim(code.trim());
      code = '';
    } catch (err) {
      confirmError = err instanceof ApiError ? err.message : s.loadError;
    } finally {
      confirming = false;
    }
  }

  // A code expires, and mail lands in spam — without a resend the claim would be stuck
  // with no way to confirm it and no way to claim again.
  let resending = $state(false);
  let resent = $state(false);

  async function resendCode() {
    if (resending) return;
    resending = true;
    resent = false;
    confirmError = null;
    try {
      company = await api.resendEmployerClaimCode();
      resent = true;
    } catch (err) {
      confirmError = err instanceof ApiError ? err.message : s.loadError;
    } finally {
      resending = false;
    }
  }

  // The phase this view renders — derived once from company rather than branched inline
  // in the markup, so the markup below reads as one switch.
  const phase = $derived.by(() => {
    if (!company) return 'claim' as const;
    if (company.status === 'active') return 'dashboard' as const;
    if (company.status === 'revoked') return 'revoked' as const;
    // status === 'pending': still owes the mailed code, or is waiting on a moderator.
    return company.email_confirmed ? ('pending' as const) : ('confirm' as const);
  });
</script>

<svelte:head>
  <title>{s.headTitle}</title>
</svelte:head>

{#if status !== 'ready' || phase === 'pending' || phase === 'revoked'}
  <AccountPageHeading class="mb-6">
    {company ? format(s.dashboardTitle, { company: company.company_name }) : s.claimTitle}
  </AccountPageHeading>
{/if}

{#if !isAuthenticated()}
  <p class="py-12 text-center text-sm text-muted-foreground">{s.signedOut}</p>
{:else if status === 'loading'}
  <States state="loading" rows={3} />
{:else if status === 'error'}
  <States state="error" message={s.loadError} />
{:else if phase === 'claim'}
  <div class="flex flex-col gap-6">
    <header class="flex flex-col gap-2 border-b border-border pb-6">
      <p class="flex items-center gap-1.5 text-xs font-semibold text-brand-strong">
        <Building2 class="size-3.5" />
        {s.headTitle}
      </p>
      <AccountPageHeading>{s.claimTitle}</AccountPageHeading>
      <p class="max-w-2xl text-sm text-muted-foreground">{s.claimIntro}</p>
    </header>

    <form onsubmit={submitClaim} class="flex max-w-sm flex-col gap-4">
      {#if claimTarget}
        <p class="flex flex-col gap-1">
          <span class="text-sm font-medium">{s.companyNameLabel}</span>
          <span class="text-sm">{claimTarget.name}</span>
        </p>
      {:else}
        <label class="flex flex-col gap-1">
          <span class="text-sm font-medium">{s.companyNameLabel}</span>
          <Input bind:value={companyName} placeholder={s.companyNamePlaceholder} class="w-full" />
        </label>
      {/if}
      <label class="flex flex-col gap-1">
        <span class="flex items-center gap-1.5 text-sm font-medium">
          <Mail class="size-3.5 text-muted-foreground" />
          {s.workEmailLabel}
        </span>
        <Input bind:value={workEmail} type="email" placeholder={s.workEmailPlaceholder} class="w-full" />
        <span class="text-xs text-muted-foreground">{s.workEmailHint}</span>
      </label>
      {#if claimError}
        <p class="text-sm text-destructive">{claimError}</p>
      {/if}
      <Button type="submit" disabled={!canClaim}>
        {claiming ? s.claiming : s.claimSubmit}
      </Button>
    </form>
    <p class="max-w-sm text-xs text-muted-foreground">{s.claimTeamHint}</p>
  </div>
{:else if phase === 'confirm'}
  <div class="flex max-w-sm flex-col gap-6">
    <header class="flex flex-col gap-2 border-b border-border pb-6">
      <AccountPageHeading>{s.confirmTitle}</AccountPageHeading>
      <p class="text-sm text-muted-foreground">{format(s.confirmIntro, { email: company?.work_email ?? '' })}</p>
    </header>
    <form onsubmit={submitConfirm} class="flex flex-col gap-4">
      <label class="flex flex-col gap-1">
        <span class="text-sm font-medium">{s.codeLabel}</span>
        <Input bind:value={code} inputmode="numeric" maxlength={6} placeholder="123456" class="w-full" />
      </label>
      {#if confirmError}
        <p class="text-sm text-destructive">{confirmError}</p>
      {/if}
      {#if resent}
        <p class="text-sm text-muted-foreground">{s.resendSent}</p>
      {/if}
      <Button type="submit" disabled={confirming || !code.trim()}>
        {confirming ? s.confirming : s.confirmSubmit}
      </Button>
      <Button type="button" variant="ghost" onclick={resendCode} disabled={resending}>
        {resending ? s.resending : s.resendCode}
      </Button>
    </form>
  </div>
{:else if phase === 'pending'}
  <div class="flex items-start gap-3 rounded-lg border border-border bg-secondary/40 p-4 text-sm">
    <ShieldAlert class="mt-0.5 size-5 shrink-0 text-muted-foreground" />
    <div>
      <p class="font-medium">{s.pendingTitle}</p>
      <p class="text-muted-foreground">{format(s.pendingBody, { company: company?.company_name ?? '' })}</p>
    </div>
  </div>
{:else if phase === 'revoked'}
  <div class="flex items-start gap-3 rounded-lg border border-destructive/30 bg-destructive/5 p-4 text-sm">
    <ShieldAlert class="mt-0.5 size-5 shrink-0 text-destructive" />
    <div>
      <p class="font-medium">{s.revokedTitle}</p>
      <p class="text-muted-foreground">{format(s.revokedBody, { company: company?.company_name ?? '' })}</p>
    </div>
  </div>
{:else if company}
  <EmployerDashboard
    {company}
    tab={section}
    onProfileSaved={(updated) => {
      // A save that finishes after the member left must not bring the dashboard back.
      if (company) company = updated;
    }}
    onLeft={() => (company = null)}
  />
{/if}
