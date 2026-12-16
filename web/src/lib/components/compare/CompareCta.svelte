<script lang="ts">
  import { resolve } from '$app/paths';
  import { Button } from '#lib/ui/index.js';

  // The one call to action a comparison page ends on: try the free search, the part of
  // freehire every page agrees costs nothing. `jobs` is the live catalogue figure in words.
  let { jobs }: { jobs: string } = $props();
</script>

<div class="flex flex-col items-start gap-4 rounded-xl border border-border bg-secondary/40 p-6 sm:p-8">
  <h2 class="text-2xl font-semibold tracking-tight">Try the search. It is free.</h2>
  <p class="max-w-xl leading-relaxed text-muted-foreground">
    You do not need an account to search, filter or read a posting. Sign up when you want alerts or a tracker; both stay
    free.
  </p>
  <div class="flex flex-wrap gap-3">
    <Button href={resolve('/jobs')} variant="primary" size="lg">Search {jobs} jobs</Button>
    <Button href={resolve('/pricing')} variant="ghost" size="lg">See pricing</Button>
  </div>
</div>
