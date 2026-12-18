<script lang="ts">
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { ApiError, api } from '#lib/api.js';
  import Seo from '#lib/components/Seo.svelte';
  import { Button, FormField } from '#lib/ui/index.js';

  const contactEmail = 'hello@freehire.me';
  // The server owns the price (JOB_REMOVAL_PRICE_CENTS, 10000 by default); Stripe shows the
  // amount actually charged before the payer confirms.
  const price = '$100';
  const canonical = $derived(`${page.url.origin}/job-removal`);
  const link = 'font-medium text-foreground underline-offset-4 hover:underline';
  const input =
    'w-full rounded-lg border border-input bg-transparent px-3 py-2 text-sm focus-visible:border-ring focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

  // Stripe returns the browser here with ?removal=success|cancel.
  const returned = $derived(page.url.searchParams.get('removal'));

  let job = $state(page.url.searchParams.get('job') ?? '');
  let busy = $state(false);
  let error = $state<string | null>(null);

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (busy || !job.trim()) return;
    busy = true;
    error = null;
    try {
      const { url } = await api.createJobRemoval(job.trim());
      // Stripe Checkout is another origin: a full navigation, not a router move.
      window.location.assign(url);
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Something went wrong. Please try again.';
      busy = false;
    }
  }
</script>

<Seo
  title="Remove a Job Posting — freehire"
  description={`Remove a job posting from freehire for good: paste its link and pay ${price} once. It is taken down automatically as soon as the payment goes through.`}
  {canonical}
/>

<div class="mx-auto w-full max-w-3xl px-4 py-6">
  <div class="flex flex-col gap-8">
    <header class="flex flex-col gap-3">
      <p class="font-mono text-xs text-muted-foreground">// legal</p>
      <h1 class="text-4xl font-semibold leading-none tracking-tighter sm:text-5xl">Remove a job posting</h1>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Paste the link to a posting on freehire and pay {price} once. As soon as the payment goes through, the posting is
        taken down automatically: its page answers "not found", it leaves search, and it does not come back even if the original
        site lists it again. No email back and forth.
      </p>
    </header>

    {#if returned === 'success'}
      <p role="status" class="rounded-lg border border-border p-4 text-sm">
        Payment received. The posting is being removed and will be gone within a few minutes. Stripe has emailed you a
        receipt.
      </p>
    {:else if returned === 'cancel'}
      <p role="status" class="rounded-lg border border-border p-4 text-sm text-muted-foreground">
        The payment was cancelled and nothing was charged. The posting is still listed.
      </p>
    {/if}

    <form class="flex flex-col gap-4" onsubmit={submit}>
      <FormField
        label="Link to the posting on freehire"
        hint="For example https://freehire.me/jobs/senior-engineer-acme-ab12cd34"
        required
      >
        {#snippet children({ id, describedBy })}
          <input
            {id}
            name="job"
            type="text"
            inputmode="url"
            autocomplete="off"
            placeholder="https://freehire.me/jobs/…"
            aria-describedby={describedBy}
            bind:value={job}
            class={input}
          />
        {/snippet}
      </FormField>
      {#if error}<p role="alert" class="text-sm text-destructive">{error}</p>{/if}
      <div>
        <Button type="submit" variant="primary" disabled={busy || !job.trim()}>
          {busy ? 'Opening payment…' : `Remove for ${price}`}
        </Button>
      </div>
      <p class="text-xs text-muted-foreground">
        One payment removes one posting. Payment is handled by Stripe; you will see the posting's title on the payment
        page before you confirm.
      </p>
    </form>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">How your posting got here</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        freehire shows publicly available job postings. Many of them are added by our users, who save the vacancies they
        find, track their applications, and share them with each other. Every posting links back to its original source,
        where candidates apply.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Free: postings close on their own</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        freehire updates postings automatically. When a vacancy is taken down at its source, we detect it and mark it as
        closed here too. If you only want your posting to stop appearing as open, unpublish it at the source — it drops
        out of freehire's listings within a short time. A closed posting stays visible as closed, with its history,
        which is how we flag <a href={resolve('/features/ghost-jobs')} class={link}>ghost jobs</a>.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Free: personal data and fake postings</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        If a posting shows personal data — someone's contact details, for example — or is a fake posted in your
        company's name, you do not need to pay. Email us at
        <a href="mailto:{contactEmail}" class={link}>{contactEmail}</a>
        with a link to the posting and what is wrong, and we will fix or remove it.
      </p>
    </section>
  </div>
</div>
