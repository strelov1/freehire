<script lang="ts">
  // The superscript numbers after a claim, each a link to its entry in the sources list
  // (CompareSources renders the ids `{anchor}-{n}` these point at).
  let { sources, numbers, anchor }: { sources: string[]; numbers: Record<string, number>; anchor: string } = $props();

  // In rising order, the way footnotes read, whatever order the claim lists its sources in.
  const cited = $derived(sources.flatMap((source) => numbers[source] ?? []).sort((a, b) => a - b));
</script>

<sup class="text-xs text-muted-foreground">
  {#each cited as n, i (n)}
    {#if i > 0},{/if}<a href="#{anchor}-{n}" class="hover:underline" aria-label="Source {n}">{n}</a>
  {/each}
</sup>
