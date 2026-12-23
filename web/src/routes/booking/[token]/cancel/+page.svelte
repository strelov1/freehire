<script lang="ts">
  import { api, ApiError } from '#lib/api.js';
  import Seo from '#lib/components/Seo.svelte';
  import { Button } from '#lib/ui/index.js';
  import type { PageData } from './$types';

  // A recruiter cancels from the link in their confirmation: /booking/<token>/cancel?b=&m=.
  // The link carries the booking and the signed manage token; no account. The page asks
  // once, then says what happened in terms a person who never saw the product understands.
  let { data }: { data: PageData } = $props();

  let busy = $state(false);
  let done = $state(false);
  let refused = $state(false);
  let failed = $state(false);

  async function cancel() {
    busy = true;
    failed = false;
    try {
      await api.cancelBookingLinkBooking(data.token, data.bookingId, data.manageToken);
      done = true;
    } catch (e) {
      // 403 is a mistyped or stale link; 404 a meeting already gone or begun. Both mean
      // the same thing to the reader: there is nothing left to cancel here.
      refused = e instanceof ApiError && (e.status === 403 || e.status === 404);
      failed = !refused;
    } finally {
      busy = false;
    }
  }
</script>

<Seo title="Cancel the meeting · freehire" description="Cancel a booked meeting." robots="noindex, nofollow" />

<div class="mx-auto flex w-full max-w-xl flex-col gap-6 px-4 py-6">
  <h1 class="text-2xl font-semibold">Cancel this meeting</h1>
  {#if done}
    <p role="status" class="text-sm">The meeting is cancelled. The candidate has been told.</p>
  {:else if refused}
    <p role="status" class="text-sm">
      This link no longer matches a meeting that can be cancelled. It may have started or already been cancelled.
    </p>
  {:else}
    <p class="text-muted-foreground text-sm">
      Cancelling frees the time in the candidate's calendar. They are told you did.
    </p>
    {#if failed}
      <p role="alert" class="text-destructive text-sm">Could not cancel right now. Please try again.</p>
    {/if}
    <div class="flex gap-3">
      <Button variant="secondary" disabled={busy} onclick={cancel}
        >{busy ? 'Cancelling…' : 'Yes, cancel the meeting'}</Button
      >
    </div>
  {/if}
</div>
