<script lang="ts">
  import { Info } from '@lucide/svelte';
  import { isTalentNetworkJob } from '#lib/talentNetworks.js';
  import type { Job } from '#lib/types.js';

  let { job }: { job: Job } = $props();
</script>

<!-- Where the posting comes from, as a plain fact (see talentNetworks.ts). -->
{#if isTalentNetworkJob(job)}
  <p class="flex items-start gap-2 text-sm text-muted-foreground">
    <Info class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
    <span>
      This posting comes from a talent network: people apply to join its pool, and it matches its members to client
      work.
    </span>
  </p>
{/if}
