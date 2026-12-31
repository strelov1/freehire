<script lang="ts">
  import { resolve } from '$app/paths';
  import { CHECKED, checkedLabel } from '#lib/compare.js';

  // Said near the top of every comparison page: who wrote it, when the facts were read and
  // where to report a mistake. A comparison written by one of the products compared is
  // only worth reading if it says so before the reader has to wonder.
  let { subject, checked = CHECKED }: { subject: string; checked?: string } = $props();
</script>

<p class="max-w-2xl text-sm leading-relaxed text-muted-foreground">
  We make freehire, so read this as one side's account. The facts about {subject} come from official pages, or from the
  third parties we name, all read on {checkedLabel(checked)}. The numbers in the tables lead to
  <a href="#sources" class="underline">the sources</a>. If something is wrong or out of date,
  <a href={resolve('/support')} class="underline">tell us</a> and we will fix it.
</p>
