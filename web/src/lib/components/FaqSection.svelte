<script lang="ts">
  import type { FaqItem } from '#lib/seo.js';
  import { SectionLabel } from '#lib/ui/index.js';

  // `large` is the roomier setting: a wider heading and full-size answers.
  let { items, title, large = false }: { items: FaqItem[]; title: string; large?: boolean } = $props();
</script>

<section class="border-t border-border py-16 sm:py-20">
  <SectionLabel text="FAQ" />
  <h2 class={['mt-6 text-3xl font-semibold tracking-tight sm:text-4xl', large ? 'text-balance max-w-2xl' : 'max-w-md']}>
    {title}
  </h2>
  <dl class="mt-10 grid gap-px overflow-hidden rounded-xl border border-border bg-border sm:grid-cols-2">
    {#each items as item (item.question)}
      <!-- An odd last answer fills its row: half a row left empty reads as a slab of border
           colour in a hairline grid. -->
      <div class="bg-background p-6 sm:odd:last:col-span-2 sm:p-7">
        <dt class={['text-lg font-semibold tracking-tight', large && 'text-balance']}>{item.question}</dt>
        <dd class={['mt-2 leading-relaxed text-muted-foreground', large ? 'text-pretty' : 'text-sm']}>{item.answer}</dd>
      </div>
    {/each}
  </dl>
</section>
