<script lang="ts">
  import { resolve } from '$app/paths';
  import { Button } from '#lib/ui/index.js';
  import { SectionLabel } from '#lib/ui/index.js';

  const repoUrl = 'https://github.com/strelov1/freehire';
  const telegramUrl = 'https://t.me/freehiredev';

  // A representative slice of the ~37 multi-tenant ATS whose company board we can read
  // straight from a pasted link. Not the full list on purpose — enough to be concrete.
  const supportedAts = [
    'Greenhouse',
    'Lever',
    'Ashby',
    'Workable',
    'Recruitee',
    'SmartRecruiters',
    'BambooHR',
    'Personio',
    'PeopleForce',
    'Gupy',
    'Freshteam',
    'JazzHR',
  ];

  // The three-step flow, kept honest — this is exactly what the backend does with a
  // pasted link (recognize the board from the URL, dedup against the catalogue, reward
  // a genuinely new board).
  const steps = [
    {
      n: '01',
      title: 'Paste a link',
      body: 'Send a vacancy or careers page link on your contributions page or in your linked Telegram chat.',
    },
    {
      n: '02',
      title: 'We read the board from the URL',
      body: 'We recognize the ATS and company board instantly, without fetching anything.',
    },
    {
      n: '03',
      title: 'New board? You’re rewarded',
      body: 'If we don’t track the company yet, we add its board and crawl all its openings.',
    },
  ];
</script>

<div class="flex flex-col gap-16">
  <!-- Hero -->
  <section class="dot-grid -mx-4 flex flex-col gap-7 px-4 pb-4 pt-2">
    <SectionLabel text="Contribute" />
    <h1 class="max-w-3xl text-balance text-4xl font-semibold leading-[1.0] tracking-tighter sm:text-6xl">
      A search engine is only as good as its coverage.
    </h1>
    <p class="max-w-xl text-lg leading-relaxed text-muted-foreground">
      freehire is a free, open-source tech job search engine. It aims to be
      <span class="text-foreground">complete</span>, with every open role in one searchable place. Help us find
      companies we miss.
    </p>
    <div class="flex flex-wrap items-center gap-3">
      <Button href={resolve('/my/contributions')} variant="primary" size="lg">Contribute a board</Button>
      <Button href={resolve('/companies')} variant="outline" size="lg">Browse companies</Button>
    </div>
  </section>

  <!-- Why coverage -->
  <section class="flex flex-col gap-6">
    <h2 class="text-2xl font-semibold tracking-tight">Coverage is the whole game</h2>
    <p class="max-w-2xl text-sm leading-relaxed text-muted-foreground">
      Every source feeds one deduplicated feed, searchable by stack, seniority and location. More boards means more of
      the market, and anyone can add them.
    </p>
  </section>

  <!-- Two ways -->
  <section class="flex flex-col gap-6">
    <h2 class="text-2xl font-semibold tracking-tight">Two ways to widen it</h2>
    <div class="grid gap-6 lg:grid-cols-2">
      <!-- Deep path -->
      <div class="flex flex-col gap-4 rounded-lg border border-border p-5">
        <div class="flex flex-col gap-1">
          <span class="font-mono text-sm text-muted-foreground">The open way</span>
          <h3 class="text-base font-semibold tracking-tight">Add a board slug, or a whole adapter</h3>
        </div>
        <p class="text-sm leading-relaxed text-muted-foreground">
          Add one line to a board file for a supported ATS, or write a small adapter on GitHub. See
          <a href={resolve('/for-companies')} class="font-medium text-foreground underline-offset-4 hover:underline">
            for companies
          </a>.
        </p>
        <div class="flex flex-wrap gap-3">
          <Button href={repoUrl} variant="outline" size="sm">View the source</Button>
          <Button href="{repoUrl}/issues/new" variant="ghost" size="sm">Request a platform</Button>
        </div>
      </div>

      <!-- Easy path -->
      <div class="flex flex-col gap-4 rounded-lg border border-border bg-secondary/40 p-5">
        <div class="flex flex-col gap-1">
          <span class="font-mono text-sm text-muted-foreground">The easy way</span>
          <h3 class="text-base font-semibold tracking-tight">Paste a link and get rewarded</h3>
        </div>
        <p class="text-sm leading-relaxed text-muted-foreground">
          Spot a company we’re missing? Drop its link. We reward new coverage.
        </p>
        <div class="flex flex-wrap gap-2">
          {#each supportedAts as ats (ats)}
            <span
              class="rounded-md border border-border bg-background/60 px-2 py-0.5 font-mono text-xs text-muted-foreground"
            >
              {ats}
            </span>
          {/each}
          <span class="rounded-md px-2 py-0.5 font-mono text-xs text-muted-foreground">+ more</span>
        </div>
      </div>
    </div>
  </section>

  <!-- How it works -->
  <section class="flex flex-col gap-6">
    <h2 class="text-2xl font-semibold tracking-tight">How contributing works</h2>
    <div class="grid gap-6 sm:grid-cols-3">
      {#each steps as s (s.n)}
        <div class="flex flex-col gap-2">
          <span class="font-mono text-sm text-muted-foreground">{s.n}</span>
          <h3 class="text-base font-semibold tracking-tight">{s.title}</h3>
          <p class="text-sm leading-relaxed text-muted-foreground">{s.body}</p>
        </div>
      {/each}
    </div>
    <p class="max-w-2xl text-sm leading-relaxed text-muted-foreground">
      We reward the <span class="text-foreground">company board</span>, not a vacancy, because we pull in all its jobs.
      A second link to a covered company earns nothing.
    </p>
  </section>

  <!-- What it is for -->
  <section class="flex flex-col gap-4 rounded-lg border border-border p-6">
    <h2 class="text-xl font-semibold tracking-tight">What it’s for</h2>
    <p class="max-w-2xl text-sm leading-relaxed text-muted-foreground">
      Each untracked board hides a whole company’s openings from everyone searching here, including you.
    </p>
  </section>

  <!-- Closing CTA -->
  <section class="flex flex-col items-start gap-4 rounded-lg border border-border bg-secondary/40 p-6">
    <h2 class="text-xl font-semibold tracking-tight">Found a company we’re missing?</h2>
    <p class="max-w-xl text-sm leading-relaxed text-muted-foreground">
      Paste a vacancy or careers page link. If we don’t track it yet, everyone gains.
    </p>
    <div class="flex flex-wrap gap-3">
      <Button href={resolve('/my/contributions')} variant="primary" size="lg">Contribute a board</Button>
      <Button href={telegramUrl} variant="outline" size="lg">Join on Telegram</Button>
    </div>
  </section>
</div>
