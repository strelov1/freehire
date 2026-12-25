<script lang="ts">
  import type { Source } from '#lib/compare.js';

  // The numbered sources a comparison table's footnotes link to, named but not linked:
  // the site does not link out to other companies' pages. Each says whose page it is: a
  // company describing itself and a competitor describing it are not the same kind of
  // evidence.
  let { sources, anchor }: { sources: { n: number; source: Source }[]; anchor: string } = $props();
</script>

<ol class="flex flex-col gap-3">
  {#each sources as { n, source } (n)}
    <!-- scroll-mt clears the sticky top bar when a footnote jumps here. -->
    <li id="{anchor}-{n}" class="flex scroll-mt-20 gap-3 text-sm">
      <span class="w-5 shrink-0 text-right text-muted-foreground tabular-nums">{n}.</span>
      <div class="flex min-w-0 flex-col gap-0.5">
        <p>
          <span class="font-medium break-words">{source.title}</span>
          <span class="text-xs text-muted-foreground">
            · {source.firstParty ? "the company's own page" : 'a third party'}</span
          >
        </p>
        <p class="leading-relaxed text-muted-foreground">{source.note}</p>
      </div>
    </li>
  {/each}
</ol>
