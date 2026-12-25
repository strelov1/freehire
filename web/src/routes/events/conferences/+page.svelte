<script lang="ts">
  import EventsListPage from '#lib/components/EventsListPage.svelte';
  import { eventLanding } from '#lib/techEvents.js';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();
</script>

<EventsListPage {data} landing={eventLanding('/events/conferences')} />
