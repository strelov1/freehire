<script lang="ts">
  import { untrack } from 'svelte';
  import { track } from '#lib/analytics.js';
  import { LazyDialog } from '#lib/lazyDialog.svelte.js';
  import { promptSignIn } from '#lib/signin.js';

  // What a signed-out reader meets on Apply, on the job page and on a job card. The dialog
  // is imported on the click that sets `show`, so pages where nobody presses Apply do not
  // carry it. A vacancy published here (`directApply`) takes its application on this site,
  // so it offers no way around signing in; any other posting (`url`) does.
  let {
    show,
    company,
    directApply = false,
    url,
    onclose,
  }: { show: boolean; company: string; directApply?: boolean; url: string; onclose: () => void } = $props();

  const dialog = new LazyDialog(() => import('./ApplyGateDialog.svelte'));

  $effect(() => {
    if (!show) return;
    track('signin_gate_view');
    void untrack(dialog.show).then(() => {
      if (!dialog.failed) return;
      // Offline, or a deploy swapped the chunk away: go where the dialog would have led
      // rather than leave a click that did nothing.
      onclose();
      if (!directApply && url) window.open(url, '_blank', 'noopener,noreferrer');
      else promptSignIn();
    });
  });
</script>

{#if show && dialog.component}
  <dialog.component {company} {directApply} {url} {onclose} />
{/if}
