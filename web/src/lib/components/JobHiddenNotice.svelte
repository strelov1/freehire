<script lang="ts">
  let { hiding, onUndo }: { hiding: boolean; onUndo: () => void } = $props();
</script>

<div role="status" class="flex items-center gap-3 text-sm text-muted-foreground">
  <span>Job hidden</span>
  <button
    type="button"
    class="font-medium text-brand hover:opacity-80 disabled:opacity-50"
    disabled={hiding}
    onclick={onUndo}>Undo hide</button
  >
</div>
