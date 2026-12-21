<script lang="ts">
  import { api, ApiError } from '#lib/api.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { t } from '#lib/i18n/t.js';
  import { Button } from '#lib/ui/index.js';
  import { errorMessage } from '#lib/utils.js';
  import { messages } from './CancelInterviewButton.messages.js';

  // Cancels a meeting booked through the candidate's link. The slot reopens and the
  // recruiter is told by mail. The two-step ask is inline: a confirm dialog for a reversible
  // action is heavier than the action, but a bare click that cancels an interview is not.
  let { interviewId, oncancelled }: { interviewId: number; oncancelled: () => void } = $props();

  const s = $derived(t(messages, locale()));
  let asking = $state(false);
  let busy = $state(false);
  let failed = $state('');

  async function cancel() {
    busy = true;
    failed = '';
    try {
      await api.cancelBookingLinkInterview(interviewId);
      oncancelled();
    } catch (e) {
      // The server's "not found" is true and useless to a reader: the meeting began or
      // is already cancelled, which is what this says.
      failed = e instanceof ApiError && e.status === 404 ? s.failed : errorMessage(e, s.failed);
      asking = false;
    } finally {
      busy = false;
    }
  }
</script>

<!-- A failure is said and the controls stay: a refused request is retried from here, and
     clearing it is the next attempt's first move. -->
{#if failed}
  <p role="alert" class="text-sm text-destructive">{failed}</p>
{/if}
{#if asking}
  <span class="flex flex-wrap items-center gap-2">
    <span class="text-sm text-muted-foreground">{s.sure}</span>
    <Button variant="ghost" size="sm" class="text-destructive" disabled={busy} onclick={cancel}>
      {busy ? s.cancelling : s.confirm}
    </Button>
    <Button variant="ghost" size="sm" disabled={busy} onclick={() => (asking = false)}>{s.keep}</Button>
  </span>
{:else}
  <Button variant="ghost" size="sm" class="text-destructive" onclick={() => ((asking = true), (failed = ''))}
    >{s.cancel}</Button
  >
{/if}
