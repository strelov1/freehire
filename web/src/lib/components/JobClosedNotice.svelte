<script lang="ts">
  import { resolve } from '$app/paths';
  import { CircleSlash, ExternalLink } from '@lucide/svelte';
  import { track } from '#lib/analytics.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import type { Job } from '#lib/types.js';
  import { formatDate } from '#lib/utils.js';

  // The closure notice under a closed posting's title, with the first few open postings
  // like it: about one in four visitors from ChatGPT lands on a posting that is gone, and a
  // link to a list below the whole description left them with nothing on the first screen.
  // `similar` is the page's full list, which it also renders at `#similar-jobs`.
  let { job, similar }: { job: Job; similar: Job[] } = $props();

  const SHOWN = 3;
  const open = $derived(similar.filter((other) => !other.closed_at));
</script>

<!-- Directly under the title, before anything that reads as a way in: a closed
     posting's first fact is that it is closed. It sat below the tab row once, under
     live Apply buttons that led to a dead page — the controls are withheld now (see
     `closed`), and the reader is offered open postings like it instead. -->
{#if job.closed_at}
  {@const closedOn = formatDate(job.closed_at, locale())}
  <div class="rounded-lg border border-border bg-secondary text-sm">
    <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 py-3">
      <p class="inline-flex items-center gap-2 font-medium">
        <CircleSlash class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <span>
          This posting is no longer listed as open{closedOn ? ` (closed ${closedOn})` : ''}.
        </span>
      </p>
      <!-- The posting's own page stays reachable: a reader who doubts the closure (or
           a crawl that read it wrong) has nowhere else to check, and the Apply buttons
           that used to carry this link are withheld. A quiet link, not a CTA, so it does
           not read as a way to apply; `nofollow` for the reason JobView's `applyCta` states. -->
      <div class="flex flex-wrap items-center gap-x-4 gap-y-1">
        {#if (job.apply_url || job.url) && !job.direct_apply}
          <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- the posting's own URL on its employer's site; there is no route to resolve --><a
            href={job.source_url || job.apply_url || job.url}
            target="_blank"
            rel="nofollow noopener noreferrer"
            class="inline-flex items-center gap-1.5 font-medium text-muted-foreground hover:text-foreground"
          >
            <ExternalLink class="size-4 shrink-0" aria-hidden="true" />
            View the original posting
          </a>
        {/if}
      </div>
    </div>
    {#if open.length > 0}
      <div class="border-t border-border px-4 py-3">
        <h2 class="font-semibold">Similar open jobs</h2>
        <ul class="mt-1 divide-y divide-border">
          {#each open.slice(0, SHOWN) as other (other.public_slug)}
            <li>
              <a
                href={resolve('/jobs/[slug]', { slug: other.public_slug })}
                onclick={() => track('job_closed_similar_click', { slug: job.public_slug, to: other.public_slug })}
                class="group block py-2"
              >
                <span class="block font-medium text-brand-strong group-hover:underline">{other.title}</span>
                <span class="block text-muted-foreground">
                  {[other.company, other.location].filter(Boolean).join(' · ')}
                </span>
              </a>
            </li>
          {/each}
        </ul>
        {#if open.length > SHOWN}
          <a href="#similar-jobs" class="mt-1 inline-block font-medium text-brand-strong underline underline-offset-4">
            See more similar jobs →
          </a>
        {/if}
      </div>
    {/if}
  </div>
{/if}
