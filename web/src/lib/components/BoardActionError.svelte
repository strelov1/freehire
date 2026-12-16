<script lang="ts">
  import { X as XIcon } from '@lucide/svelte';
  import { alertVariants, cn } from '#lib/ui/index.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { t } from '#lib/i18n/t.js';
  import { messages } from './JobBoard.messages';

  // A board write that failed and was rolled back, pinned above everything, the drawer
  // included: a stage picked there fails there.
  let { message, ondismiss }: { message: string; ondismiss: () => void } = $props();

  const s = $derived(t(messages, locale()));
</script>

<div class="fixed inset-x-0 bottom-safe z-toast flex justify-center px-4">
  <div class={cn(alertVariants({ variant: 'destructive' }), 'w-full max-w-md items-center bg-background shadow-lg')}>
    <p class="flex-1">{message}</p>
    <button
      type="button"
      onclick={ondismiss}
      aria-label={s.dismissError}
      class="flex size-11 shrink-0 items-center justify-center rounded transition-colors hover:bg-destructive/10 sm:size-auto sm:p-1"
    >
      <XIcon class="size-4" aria-hidden="true" />
    </button>
  </div>
</div>
