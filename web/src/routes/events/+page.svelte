<script lang="ts">
  import EventsListPage from '#lib/components/EventsListPage.svelte';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();
</script>

<EventsListPage {data} />
