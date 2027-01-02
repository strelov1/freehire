<script lang="ts">
  import { resolve } from '$app/paths';
  import { Button } from '#lib/ui/index.js';
  import Disclosure from '#lib/components/ghost/Disclosure.svelte';
  import GateMatrix from '#lib/components/ghost/GateMatrix.svelte';
  import GhostChecklist from '#lib/components/GhostChecklist.svelte';
  import Prevalence from '#lib/components/ghost/Prevalence.svelte';
  import SignalDiagram from '#lib/components/ghost/SignalDiagram.svelte';
  import { NumberedGrid, SectionLabel } from '#lib/ui/index.js';
  import { CRITERIA } from '#lib/ghost.js';
  import type { Ghost } from '#lib/generated/contracts.js';
  import { GHOST_FAQ } from '#lib/ghostFaq.js';
  import { GHOST_SIGNALS } from '#lib/ghostSignals.js';

  // The page a reader reaches from the "How this works" link on a marked job. They arrive
  // mid-question, having just seen a badge they did not understand, and the two things
  // they want are which criteria fired and why the warning is not stronger. Both are now
  // drawn rather than described: the criteria carry a diagram each, and the level rule is
  // a matrix plus a preview the reader can drive.
  //
  // The signals still render from the same array the product's checklist reads, so this
  // page cannot fall behind the vocabulary — ghostSignals.test.ts fails if a criterion
  // joins without an explanation, and the diagram registry fails to COMPILE if it joins
  // without an illustration. See hire-features-landing-space.
  // Two structural criteria and nothing from applicants — the commonest thing a reader
  // arrives having just seen, and the state the matrix says cannot go further on its own.
  const example: Ghost = {
    level: 'possible',
    criteria: ['evergreen_posting', 'ats_absent'],
    criteria_total: CRITERIA.length,
    ats_checked_at: new Date(Date.now() - 2 * 86_400_000).toISOString(),
  };

  const groups = $derived([
    {
      heading: 'The shape of the posting',
      items: GHOST_SIGNALS.filter((s) => s.tier === 'structural'),
    },
    {
      heading: 'What happened to applicants',
      items: GHOST_SIGNALS.filter((s) => s.tier === 'outcome'),
    },
  ]);
</script>

<article class="flex flex-col gap-16">
  <!-- Hero. The limit on the claim sits here rather than in a section of its own: it is
       the feature's most important property, not a disclaimer, and a reader who stops
       after the first screen must still have read it. -->
  <header class="flex flex-col items-start gap-10 lg:flex-row lg:gap-16">
    <div class="flex max-w-2xl flex-col gap-6">
      <SectionLabel text="Ghost jobs" />
      <h1 class="text-3xl font-semibold tracking-tight sm:text-4xl">
        Some postings are not being filled. freehire flags them and shows why.
      </h1>
      <p class="text-base leading-relaxed text-muted-foreground">
        The page won't tell you, and applying costs an hour. freehire checks how the posting behaves and what happened
        to applicants.
      </p>

      <!-- Two lines, not a section. The limit on the claim is the feature's most
           important property and has to be above the mechanics, but it earns a couplet
           there — as a full section it was the third block of grey before the first CTA. -->
      <dl class="flex flex-col gap-1.5 border-l-2 border-border pl-4 text-sm leading-relaxed">
        <div>
          <dt class="inline font-medium">We check:</dt>
          <dd class="inline text-muted-foreground">
            how long the job has been up, reposts, whether the company's careers page lists it, and whether applicants
            got an answer.
          </dd>
        </div>
        <div>
          <dt class="inline font-medium text-muted-foreground">We never say:</dt>
          <dd class="inline text-muted-foreground">that a company isn't hiring. We can't see intent.</dd>
        </div>
      </dl>

      <div class="flex flex-wrap gap-3">
        <Button href={resolve('/jobs')} variant="primary" size="lg">Browse jobs</Button>
        <Button href={resolve('/my/tracking')} variant="ghost" size="lg">Track your applications</Button>
      </div>
    </div>

    <div class="shrink-0"><Prevalence /></div>
  </header>

  <!-- The four criteria, each with its own picture. -->
  <section class="flex flex-col gap-6">
    <SectionLabel text="What lights the mark" />
    <p class="max-w-2xl text-sm leading-relaxed text-muted-foreground">
      Two of them look at the <strong class="font-medium text-foreground">posting</strong>. Two look at what happened to
      <strong class="font-medium text-foreground">people who applied</strong>. Only the latter can show nobody is
      working on the job.
    </p>

    <div class="grid gap-x-6 gap-y-8 sm:grid-cols-2">
      {#each groups as group (group.heading)}
        <div class="flex flex-col gap-4">
          <h3 class="text-sm font-semibold tracking-tight">{group.heading}</h3>
          {#each group.items as s (s.code)}
            <!-- Diagram, name, one sentence, and the rest behind a control. The example
                 `fact` line used to sit here too and was the worst thing on the page: for
                 `ats_absent` it repeated the criterion's name verbatim, directly under the
                 criterion's name, directly under a diagram already showing it. It lives in
                 the disclosure now, where it belongs with the full account. -->
            <div class="flex flex-1 flex-col gap-3 rounded-lg border border-border p-4">
              <SignalDiagram code={s.code} />
              <div class="flex flex-col gap-1.5">
                <p class="text-sm font-medium">{s.label}</p>
                <p class="text-sm leading-relaxed text-muted-foreground">{s.gist}</p>
                <Disclosure summary="Why this counts" srSuffix={s.label} class="mt-1">
                  <div
                    class="mt-2 flex flex-col gap-2 border-l border-border pl-3 text-sm leading-relaxed text-muted-foreground"
                  >
                    <p class="font-mono text-xs">{s.fact}</p>
                    <p>{s.why}</p>
                  </div>
                </Disclosure>
              </div>
            </div>
          {/each}
        </div>
      {/each}
    </div>
  </section>

  <!-- How the level is decided. The matrix states the rule; the sandbox lets the reader
       try to break it and find they cannot. -->
  <!-- The matrix alone. A toggle-driven preview of the badge stood here and was cut: it
       was the heaviest thing on the page, and the table already says what it demonstrated
       — the strongest wording sits in one corner, and the posting alone cannot reach it. -->
  <section class="flex flex-col gap-6">
    <SectionLabel text="Why the level is what it is" />

    <GateMatrix />

    <!-- The real components, fed an illustrative payload — never a screenshot and never a
         copy of their markup, which goes stale the first time they are redesigned. This is
         what the toggle-driven version was built on; only the toggles are gone. -->
    <div class="flex max-w-xl flex-col gap-2 rounded-lg border border-border p-4">
      <span class="text-xs text-muted-foreground">This is what a marked job shows you</span>
      <GhostChecklist ghost={example} />
    </div>

    <p class="text-xs text-muted-foreground">
      These are observations about the posting, not a claim about the employer.
    </p>
  </section>

  <!-- How a person's experience becomes evidence. The waiting period and the anonymity
       gate are not restated here — the reports diagram above draws both, and saying it
       twice says it the second time more weakly. -->
  <section class="flex flex-col gap-5">
    <SectionLabel text="Your part" />
    <p class="max-w-2xl text-sm leading-relaxed text-muted-foreground">
      The strongest signal is yours: you applied and nobody answered. It reaches us two ways.
    </p>
    <NumberedGrid
      items={[
        {
          n: '01',
          title: 'Report it yourself',
          body: 'Pick Report → “No response” on the job and enter when you applied. The date separates real silence from impatience. Withdraw the report if the company answers.',
        },
        {
          n: '02',
          title: 'Or connect a mailbox',
          body: 'freehire then sees whether a reply arrives. Without a connected mailbox, silence is not counted.',
        },
      ]}
    />
    <div class="flex flex-wrap gap-3">
      <Button href={resolve('/features/inbox')} variant="outline">How the inbox works</Button>
    </div>
  </section>

  <!-- Honest limits of coverage — a different thing from the limit on the claim, which is
       in the hero where a reader cannot miss it. -->
  <section class="flex flex-col gap-4">
    <SectionLabel text="Where it is blind" />
    <ul class="flex max-w-3xl flex-col gap-3 text-sm leading-relaxed text-muted-foreground">
      <li>
        <strong class="font-medium text-foreground">We only check pages we crawl.</strong>
        If we don't crawl a careers page, that criterion is skipped. Not finding something isn't proof.
      </li>
      <li>
        <strong class="font-medium text-foreground">Age counts from when we first saw it.</strong>
        Refreshed dates don't fool us, but jobs older than our crawl look younger.
      </li>
      <li>
        <strong class="font-medium text-foreground">Agencies trip this honestly.</strong>
        Their clients' roles are missing from their own page, so one criterion is never enough.
      </li>
      <li>
        <strong class="font-medium text-foreground">A quiet company isn't a fake job.</strong>
        Recruiters go quiet for ordinary reasons, so silence counts only with a second person and a second signal.
      </li>
    </ul>
  </section>

  <!-- FAQ; shares GHOST_FAQ with the page's JSON-LD. Collapsed with <details>, so every
       answer is still in the served HTML and the structured data cannot disagree with it. -->
  <section class="flex flex-col gap-4">
    <SectionLabel text="Questions" />
    <div class="flex flex-col divide-y divide-border border-y border-border">
      {#each GHOST_FAQ as item (item.question)}
        <Disclosure summary={item.question} class="py-3">
          <p class="mt-2 max-w-3xl text-sm leading-relaxed text-muted-foreground">
            {item.answer}
          </p>
        </Disclosure>
      {/each}
    </div>
  </section>

  <section class="flex flex-col items-start gap-4 rounded-lg border border-border p-6">
    <h2 class="text-lg font-semibold tracking-tight">Stop applying into the void</h2>
    <p class="max-w-2xl text-sm leading-relaxed text-muted-foreground">
      Browsing needs no account. Tracking your applications sharpens the signal for you and others.
    </p>
    <div class="flex flex-wrap gap-3">
      <Button href={resolve('/jobs')} variant="primary">Browse jobs</Button>
      <Button href={resolve('/my/tracking')} variant="ghost">Your tracking board</Button>
    </div>
    <p class="text-sm text-muted-foreground">
      Checking a posting by hand?
      <a
        href={resolve('/blog/[slug]', { slug: '2026-12-18-how-to-tell-if-a-job-posting-is-still-real' })}
        class="font-medium text-foreground underline-offset-4 hover:underline"
      >
        The five-minute check
      </a>.
    </p>
  </section>
</article>
