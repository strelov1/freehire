<script lang="ts">
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { ApiError, api } from '#lib/api.js';
  import Seo from '#lib/components/Seo.svelte';
  import { Button, FormField } from '#lib/ui/index.js';

  const contactEmail = 'hello@freehire.me';
  // Keep in step with removalCents in internal/identity/billing/job_removal.go.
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
  description={`Remove a job posting from freehire for good. Paste its link, pay ${price} once and it comes down automatically.`}
  {canonical}
/>

<div class="mx-auto w-full max-w-3xl px-4 py-6">
  <div class="flex flex-col gap-8">
    <header class="flex flex-col gap-3">
      <p class="font-mono text-xs text-muted-foreground">// legal</p>
      <h1 class="text-4xl font-semibold leading-none tracking-tighter sm:text-5xl">Remove a job posting</h1>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Paste a freehire posting link and pay {price} once. When the payment goes through, the posting comes down
        automatically. Its page answers "not found", it leaves search, and it stays removed even if the original site
        lists it again.
      </p>
    </header>

    {#if returned === 'success'}
      <p role="status" class="rounded-lg border border-border p-4 text-sm">
        Thank you. Once Stripe confirms the payment, we remove the posting within a few minutes, and Stripe emails the
        receipt.
      </p>
    {:else if returned === 'cancel'}
      <p role="status" class="rounded-lg border border-border p-4 text-sm text-muted-foreground">
        Checkout was cancelled. You can start again below.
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
        One payment removes one posting. Stripe handles payment and shows the posting's title before you confirm.
      </p>
    </form>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">How your posting got here</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        freehire shows publicly available job postings. Users add many of them by saving vacancies they find, tracking
        applications and sharing them. Most postings link to their original source, where candidates apply. Some
        employers publish here and take applications on freehire.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Free: postings close on their own</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        When a vacancy is taken down at its source, we detect that and mark it closed here. To stop your posting
        appearing as open, unpublish it at the source. It soon drops out of freehire's listings. It stays visible as
        closed, with its history, which is how we flag
        <a href={resolve('/features/ghost-jobs')} class={link}>ghost jobs</a>.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Free: personal data and fake postings</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        You do not need to pay if a posting shows personal data, such as contact details, or is a fake posted in your
        company's name. Email us at
        <a href="mailto:{contactEmail}" class={link}>{contactEmail}</a>
        with the posting link and what is wrong, and we will fix or remove it.
      </p>
    </section>
  </div>
</div>
