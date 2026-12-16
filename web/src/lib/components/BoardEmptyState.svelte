<script lang="ts">
  import { Plus } from '@lucide/svelte';
  import { resolve } from '$app/paths';
  import { Button, EmptyState } from '#lib/ui/index.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { t } from '#lib/i18n/t.js';
  import { messages } from './JobBoard.messages';

  // The board before it has a card. `element` hands the parent the focus target it falls back
  // to once the first card replaces this; `onadd` opens the add-application dialog.
  let { element = $bindable(), onadd }: { element?: HTMLDivElement; onadd: () => void } = $props();

  const s = $derived(t(messages, locale()));
</script>

<!-- A first visit, or every card removed. Empty columns with a 0 on each say nothing
     about what the board is for or how anything gets onto it. -->
<div bind:this={element} tabindex="-1" class="rounded-xl border border-dashed border-border outline-none">
  <EmptyState title={s.emptyTitle} description={s.emptyDescription}>
    {#snippet action()}
      <div class="flex flex-wrap items-center justify-center gap-2">
        <Button variant="primary" size="sm" href={resolve('/jobs')}>{s.emptyFindJobs}</Button>
        <Button variant="outline" size="sm" onclick={onadd} class="gap-1.5">
          <Plus class="size-4" aria-hidden="true" />
          {s.addApplication}
        </Button>
        <Button variant="outline" size="sm" href={resolve('/my/profile')}>{s.emptyUploadCv}</Button>
      </div>
    {/snippet}
  </EmptyState>
</div>
