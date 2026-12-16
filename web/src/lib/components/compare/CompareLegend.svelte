<script lang="ts">
  import { MARKS } from '#lib/compare.js';
  import CompareMark from './CompareMark.svelte';
</script>

<dl class="flex flex-wrap gap-x-5 gap-y-2 text-xs text-muted-foreground">
  {#each MARKS as m (m.mark)}
    <div class="flex items-center gap-1.5">
      <dt><CompareMark mark={m.mark} /></dt>
      <dd>{m.meaning}</dd>
    </div>
  {/each}
</dl>
