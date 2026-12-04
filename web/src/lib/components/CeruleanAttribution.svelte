<script lang="ts">
  let { externalId }: { externalId?: string } = $props();
  const url = $derived(
    externalId && /^[a-z0-9][a-z0-9_-]{0,199}$/.test(externalId)
      ? `https://ceruleanjobs.com/jobs/${externalId}/`
      : undefined,
  );
</script>

{#if url}
  <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- external posting required by the source's terms -->
  <a href={url} target="_blank" rel="noopener noreferrer" class="relative z-20 text-xs underline underline-offset-2"
    >View on Cerulean</a
  >
{/if}
