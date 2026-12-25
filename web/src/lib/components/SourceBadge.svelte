<script module lang="ts">
  const kindLabels = new Map([
    ['ats', 'ATS'],
    ['aggregator', 'Aggregator'],
    ['company', 'Company'],
    ['social', 'Community'],
  ]);
</script>

<script lang="ts">
  import CeruleanAttribution from './CeruleanAttribution.svelte';
  import { sourceFamily, sourceLabel } from '#lib/sourceLabels.js';
  import { SOURCE_LOGO_DOMAINS, sourceLogoUrl } from '#lib/logo.js';
  import { EntityLogo } from '#lib/ui/index.js';

  let {
    source,
    sourceType,
    externalId,
    framed = true,
  }: {
    source: string;
    sourceType?: string;
    externalId?: string;
    framed?: boolean;
  } = $props();
  const family = $derived(sourceFamily(source.toLowerCase()));
  const label = $derived(sourceLabel(family));
  const kindLabel = $derived(sourceType ? kindLabels.get(sourceType) : undefined);
</script>

<span
  class={[
    'inline-flex max-w-full items-center gap-1.5 whitespace-nowrap text-xs font-medium text-muted-foreground',
    framed && 'rounded-md border border-border/70 bg-background px-1.5 py-0.5',
  ]}
>
  <EntityLogo
    name={label}
    src={sourceLogoUrl(label, SOURCE_LOGO_DOMAINS[family]) ?? undefined}
    shape="square"
    size="xs"
    class="shrink-0"
  />
  <span class="truncate">{label}</span>
  {#if kindLabel}
    <span class="shrink-0 border-l border-border pl-1.5 text-xs font-normal">{kindLabel}</span>
  {/if}
</span>
{#if source === 'cerulean' && externalId}
  <CeruleanAttribution {externalId} />
{/if}
