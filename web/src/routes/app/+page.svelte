<script lang="ts">
  import { page } from '$app/state';
  import Seo from '#lib/components/Seo.svelte';
  import { APP_STORE_ID, APP_STORE_URL } from '#lib/appLinks.js';
  import { Button, ProviderIcon } from '#lib/ui/index.js';

  const description =
    'Search tech jobs from company career pages, see how they match your skills, and track your applications with freehire for iPhone.';
</script>

<Seo
  title="freehire for iPhone — Tech job search and application tracker"
  {description}
  canonical="{page.url.origin}/app"
/>

<svelte:head>
  <meta name="apple-itunes-app" content="app-id={APP_STORE_ID}" />
</svelte:head>

<div class="mx-auto w-full max-w-6xl px-4">
  <section class="dot-grid grid items-center gap-10 py-12 sm:py-16 md:grid-cols-2">
    <div class="flex flex-col items-start gap-5 md:pl-8">
      <h1 class="text-balance text-4xl font-semibold tracking-tight sm:text-5xl">freehire for iPhone</h1>
      <p class="max-w-md text-lg leading-relaxed text-muted-foreground">{description}</p>
      <Button href={APP_STORE_URL} variant="cta" size="lg">
        <ProviderIcon provider="apple" class="size-5" />
        Download on the App Store
      </Button>
    </div>

    <div class="flex justify-center rounded-xl border border-border bg-muted/60 p-6 sm:p-8">
      <img
        src="/images/iphone-job-search.webp"
        alt="The freehire iPhone app showing tech jobs sorted by best match, with matched skills on each posting."
        width="528"
        height="1148"
        class="h-auto w-full max-w-56 rounded-3xl border border-border shadow-lg"
      />
    </div>
  </section>

  <section aria-label="What you can do in the app" class="grid gap-8 border-t border-border py-10 sm:grid-cols-3">
    <div>
      <h2 class="text-lg font-semibold tracking-tight">Find tech jobs</h2>
      <p class="mt-2 text-sm leading-relaxed text-muted-foreground">
        Filter job listings by tech stack, seniority, location, and work mode.
      </p>
    </div>
    <div>
      <h2 class="text-lg font-semibold tracking-tight">See where you match</h2>
      <p class="mt-2 text-sm leading-relaxed text-muted-foreground">
        Compare job requirements with your profile to see which skills line up.
      </p>
    </div>
    <div>
      <h2 class="text-lg font-semibold tracking-tight">Track applications</h2>
      <p class="mt-2 text-sm leading-relaxed text-muted-foreground">
        Save roles and follow each application through interviews and offers.
      </p>
    </div>
  </section>
</div>
