<script lang="ts">
  import { EyeOff } from '@lucide/svelte';

  let { onUndo }: { onUndo: () => void } = $props();
</script>

<!-- Stays for as long as the job is hidden, not only after the click: a reader who comes back
     to it later sees why it is gone from the feed, and can take that back here. -->
<div role="status" class="flex items-center gap-2 text-sm text-muted-foreground">
  <EyeOff class="size-4 shrink-0" aria-hidden="true" />
  <span>Job hidden</span>
  <button
    type="button"
    class="font-medium text-brand-strong underline underline-offset-4 hover:opacity-80"
    onclick={onUndo}
  >
    Undo hide
  </button>
</div>
