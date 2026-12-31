<script lang="ts">
  import { messages } from '#lib/components/ApiKeysView.messages.js';
  import ApiKeysView from '#lib/components/ApiKeysView.svelte';
  import ApiPlanPanel from '#lib/components/ApiPlanPanel.svelte';
  import ConnectedDevicesView from '#lib/components/ConnectedDevicesView.svelte';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { t } from '#lib/i18n/t.js';

  // The title shares the view's catalog rather than getting a second one — every
  // other string on this page is the view's.
  const s = $derived(t(messages, locale()));
</script>

<svelte:head>
  <title>{s.headTitle}</title>
</svelte:head>

<!-- The account shell (my/+layout) owns the container, auth gate, and noindex.
     Full column width, like every other section, so card edges do not move between pages.
     Connected devices (MCP OAuth grants, freehire#3114) sits below API keys:
     both are credentials an account owner manages from one place. -->
<div class="flex flex-col gap-10">
  <ApiKeysView />
  <ApiPlanPanel />
  <ConnectedDevicesView />
</div>
