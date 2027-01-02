<script lang="ts">
  // The experience bank's notice that the assistant recorded achievements the candidate has
  // not confirmed yet; clicking jumps to one.
  let { count, onJump }: { count: number; onJump: () => void } = $props();
</script>

<button
  type="button"
  onclick={onJump}
  class="rounded-lg bg-warning/5 px-4 py-3 text-left text-sm transition-colors hover:bg-warning/10"
>
  <strong class="font-medium">{count} not confirmed.</strong>
  The assistant inferred these from what you said. They will not appear on a CV until you confirm them. Click to jump to
  one, then confirm, edit or remove it.
</button>
