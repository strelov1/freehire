<script lang="ts">
  import { SectionLabel } from '#lib/ui/index.js';

  // The About page's values block — the promises behind the mission, shown only
  // on /about (HomeView carries the mission and renders on / too, so these live
  // in a standalone component to keep them off the landing page).
  const values = [
    {
      n: '01',
      title: 'For candidates, not recruiters.',
      body: 'When interests collide, the candidate wins. Paid placements are labelled “Sponsored”, and we never sell your data.',
    },
    {
      n: '02',
      title: 'The whole market, not a slice.',
      body: "We pull from company boards, ATS platforms and niche feeds. Nothing is hidden because it didn't pay to be shown.",
    },
    {
      n: '03',
      title: 'From board to you, in minutes.',
      body: "The site responds instantly and new postings arrive while fresh. We measure speed from the company's board to your notification.",
    },
    {
      n: '04',
      title: 'Open, so you can check.',
      body: 'freehire is open source and free to fork, so you can read the code instead of taking our word.',
    },
    {
      n: '05',
      title: 'Built to last, not to flip.',
      body: "We're not chasing an exit or a data sale. freehire is built to serve candidates for years.",
    },
  ];
</script>

<!-- Each value is a heading, so the five promises are reachable by heading navigation; a
     <dl> could not carry that, since a <dt> may not contain one. -->
<section class="border-t border-border py-16 sm:py-20">
  <SectionLabel as="h2" text="Values" />
  <ol class="mt-10 divide-y divide-border border-y border-border">
    {#each values as v (v.n)}
      <li class="grid gap-2 py-6 sm:grid-cols-[auto_1fr] sm:gap-8">
        <span class="font-mono text-sm text-muted-foreground" aria-hidden="true">{v.n}</span>
        <div>
          <h3 class="text-lg font-semibold tracking-tight">{v.title}</h3>
          <p class="mt-2 max-w-3xl text-sm leading-relaxed text-muted-foreground">{v.body}</p>
        </div>
      </li>
    {/each}
  </ol>
</section>
