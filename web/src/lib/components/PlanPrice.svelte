<script lang="ts">
  import { priceTag } from '#lib/planPrice.js';
  import type { PublicPrice } from '#lib/types.js';

  // A plan card's price. A longer price is headlined by what it comes to a month, with the
  // monthly price struck through beside it, so the saving reads without arithmetic; what is
  // actually charged, and how often, goes underneath.
  const { price, monthly }: { price: PublicPrice; monthly: PublicPrice | null } = $props();

  const tag = $derived(priceTag(price, monthly));
</script>

<p class="text-3xl font-semibold tracking-tight">
  {#if tag.regular}
    <!-- A strikethrough says nothing to a screen reader, so the words do. -->
    <span class="sr-only">Instead of</span>
    <s class="text-xl font-normal text-muted-foreground">{tag.regular}</s>
  {/if}
  {tag.amount}
  <span class="text-base font-normal text-muted-foreground">/ {tag.per}</span>
</p>
{#if tag.billed}
  <p class="text-sm text-muted-foreground">
    {tag.billed}
    {#if tag.saving}
      <!-- The saving is the reason to pick this price, so it gets the accent, not a fade. -->
      <span class="ml-1 rounded-full bg-brand-muted px-1.5 py-0.5 text-xs font-semibold text-brand-strong"
        >Save {tag.saving}</span
      >
    {/if}
  </p>
{/if}
