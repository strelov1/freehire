<script lang="ts">
  import type { FaqItem } from '#lib/seo.js';

  // Every answer visible, never folded: the page's FAQPage JSON-LD is built from the same
  // items, and structured data may only describe what a reader can see.
  let { items }: { items: FaqItem[] } = $props();
</script>

<dl class="grid gap-px overflow-hidden rounded-xl border border-border bg-border sm:grid-cols-2">
  {#each items as item (item.question)}
    <!-- An odd last answer spans both columns, so no empty cell shows the hairline background. -->
    <div class="bg-background p-6 sm:p-7 sm:last:odd:col-span-2">
      <dt class="text-lg font-semibold tracking-tight">{item.question}</dt>
      <dd class="mt-2 text-sm leading-relaxed text-muted-foreground">{item.answer}</dd>
    </div>
  {/each}
</dl>
