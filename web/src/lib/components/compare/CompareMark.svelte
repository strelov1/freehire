<script lang="ts">
  import { Check, CircleDollarSign, CircleQuestionMark, Minus } from '@lucide/svelte';
  import { MARK_LABEL, type Mark } from '#lib/compare.js';

  // How a feature is available, as an icon AND a word: a table read by colour or shape
  // alone fails anyone who cannot tell them apart, and the word is what a screen reader
  // announces before the cell's text.
  let { mark }: { mark: Mark } = $props();
</script>

<span class="inline-flex items-center gap-1 text-xs font-medium {mark === 'free' ? 'text-success-strong' : ''}">
  {#if mark === 'free'}
    <Check class="size-3.5 shrink-0" aria-hidden="true" />
  {:else if mark === 'paid'}
    <CircleDollarSign class="size-3.5 shrink-0" aria-hidden="true" />
  {:else if mark === 'no'}
    <Minus class="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
  {:else}
    <CircleQuestionMark class="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
  {/if}
  <span class={mark === 'no' || mark === 'unknown' ? 'text-muted-foreground' : ''}>{MARK_LABEL[mark]}</span>
</span>
