<script lang="ts">
  import { resolve } from '$app/paths';
  import { CHECKED, checkedLabel } from '#lib/compare.js';

  // Said near the top of every comparison page: who wrote it, when the facts were read and
  // where to report a mistake. A comparison written by one of the products compared is
  // only worth reading if it says so before the reader has to wonder.
  let { subject, checked = CHECKED }: { subject: string; checked?: string } = $props();
</script>

<p class="max-w-2xl text-sm leading-relaxed text-muted-foreground">
  We make freehire, so this is one side's account. Facts about {subject} come from official pages or named third
  parties, read on {checkedLabel(checked)}. Table numbers link to <a href="#sources" class="underline">the sources</a>.
  Spot a mistake? <a href={resolve('/support')} class="underline">Tell us</a> and we will fix it.
</p>
