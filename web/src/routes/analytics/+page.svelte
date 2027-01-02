<script lang="ts">
  import { page } from '$app/state';
  import AnalyticsView from '#lib/components/AnalyticsView.svelte';
  import Seo from '#lib/components/Seo.svelte';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  const canonical = $derived(`${page.url.origin}/analytics`);
</script>

<Seo
  title="Job market and salary analytics · freehire"
  description="How many tech vacancies match your criteria, by region, stack, seniority and work mode, with median advertised salaries."
  {canonical}
/>

<div class="mx-auto w-full max-w-6xl px-4 py-6">
  <h1 class="mb-4 text-xl font-semibold tracking-tight">Job market and salary analytics</h1>
  <AnalyticsView initial={data.initial} initialSalary={data.initialSalary} />
</div>
