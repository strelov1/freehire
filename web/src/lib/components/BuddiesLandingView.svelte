<script lang="ts">
  import { resolve } from '$app/paths';
  import FaqSection from './FaqSection.svelte';
  import BuddiesHeroDemo from './BuddiesHeroDemo.svelte';
  import { Button, NumberedGrid, SectionLabel } from '#lib/ui/index.js';
  import { BUDDIES_FAQ } from '#lib/buddiesFaq.js';

  // Signed-in non-members see this page at /buddies itself, where the button joins in place;
  // the public feature page links there instead.
  let { onJoin }: { onJoin?: () => void } = $props();

  const facts = ['Free for everyone', 'Anonymous handle', 'Members only, no crawlers', 'You choose what shows'];

  const steps = [
    { n: '01', title: 'Join', body: 'One click. You get a random handle like amber-heron-42, with no name or photo.' },
    {
      n: '02',
      title: 'Meet people like you',
      body: 'Members are ranked by shared category, country, region and companies applied to in the last 90 days.',
    },
    {
      n: '03',
      title: 'Follow their progress',
      body: 'A daily feed of who applied where and reached interview or offer.',
    },
    {
      n: '04',
      title: "Ask the one who's been there",
      body: 'Invite a member with a first message of up to 500 characters. Declining is silent.',
    },
  ];

  const visibility = [
    {
      key: 'seen',
      title: 'Others see',
      items: [
        'Your handle',
        'Role titles, as you wrote them',
        'Category, seniority, skills and country',
        'Applications and interview or offer moves, with company and day',
      ],
      chip: 'border-success-strong/50 text-success-strong',
    },
    {
      key: 'hidden',
      title: 'Nobody sees',
      items: [
        'Your name or email',
        'Anything else in your CV',
        'Rejections and withdrawals',
        'The offer you accepted',
        'Postings pasted privately',
      ],
      chip: 'border-border text-muted-foreground',
    },
  ];

  const reasons = [
    {
      title: 'Rarely the same seat',
      body: 'People apply to different openings, levels and timelines, and companies often hire more than one.',
    },
    {
      title: 'Shared after the loop',
      body: 'Most useful news comes after your interview, when sharing it costs you nothing.',
    },
    {
      title: 'It runs both ways',
      body: "Share one loop and get others' notes on many, plus someone for mock interviews.",
    },
  ];

  const controls = [
    { title: 'Block', body: 'Ends the conversation for good and hides you from each other everywhere.' },
    { title: 'Report', body: 'Sends the conversation to our moderators.' },
    { title: 'Leave', body: 'Hides you and closes your chats. Return any time with the same handle.' },
  ];
</script>

{#snippet join(consentId: string)}
  {#if onJoin}
    <Button variant="primary" size="lg" onclick={onJoin} aria-describedby={consentId}>Join interview buddies</Button>
  {:else}
    <Button href={resolve('/buddies')} variant="primary" size="lg">Join interview buddies</Button>
  {/if}
{/snippet}

{#snippet consent(id: string)}
  {#if onJoin}
    <p {id} class="max-w-xl text-xs text-muted-foreground text-pretty">
      Joining shows members the role titles in your CV, which can name your employer, so check them first. It also shows
      the companies and roles you apply to and your interview or offer moves, including applications you made before
      joining. Hide any application from the buddy feed with its switch in your tracker.
    </p>
  {/if}
{/snippet}

<div class="flex flex-col">
  <!-- Hero -->
  <section class="dot-grid -mx-4 grid items-center gap-10 px-4 pb-12 pt-6 lg:grid-cols-2">
    <div>
      <SectionLabel text="Interview buddies · free" />
      <h1 class="mt-5 max-w-2xl text-balance text-4xl font-semibold leading-none tracking-tighter sm:text-5xl">
        Find people interviewing where you are.
      </h1>
      <p class="mt-5 max-w-xl text-base leading-relaxed text-muted-foreground text-pretty sm:text-lg">
        Join anonymously, see who applies to the same companies and how far they got, and message whoever just had your
        interview.
      </p>
      <div class="mt-7 flex flex-wrap items-center gap-3">
        {@render join('buddies-consent-hero')}
        <a href="#how-it-works" class="text-sm font-medium text-muted-foreground hover:text-foreground">
          See how it works ↓
        </a>
      </div>
      <p class="mt-3 text-xs text-muted-foreground">Free · Anonymous · Leave any time</p>
      <div class="mt-2">{@render consent('buddies-consent-hero')}</div>
    </div>
    <BuddiesHeroDemo />
  </section>

  <!-- Fact strip -->
  <ul class="grid grid-cols-2 gap-px overflow-hidden rounded-xl border border-border bg-border sm:grid-cols-4">
    {#each facts as f (f)}
      <li class="bg-background px-4 py-3 text-center text-sm font-medium">{f}</li>
    {/each}
  </ul>

  <!-- How it works -->
  <section id="how-it-works" class="scroll-mt-20 py-16 sm:py-20">
    <SectionLabel text="How it works" />
    <h2 class="mt-6 max-w-2xl text-balance text-3xl font-semibold tracking-tight sm:text-4xl">
      From a handle to a conversation.
    </h2>
    <NumberedGrid items={steps} class="mt-10 sm:grid-cols-2" />
  </section>

  <!-- Why it works -->
  <section class="border-t border-border py-16 sm:py-20">
    <SectionLabel text="Why it works" />
    <h2 class="mt-6 text-balance max-w-2xl text-3xl font-semibold tracking-tight sm:text-4xl">
      Why help someone applying where you are?
    </h2>
    <div class="mt-10 grid gap-px overflow-hidden rounded-xl border border-border bg-border sm:grid-cols-3">
      {#each reasons as r (r.title)}
        <div class="bg-background p-6 sm:p-7">
          <h3 class="text-balance text-lg font-semibold tracking-tight">{r.title}</h3>
          <p class="mt-2 text-sm leading-relaxed text-muted-foreground text-pretty">{r.body}</p>
        </div>
      {/each}
    </div>
    <p class="mt-6 max-w-3xl text-sm text-muted-foreground text-pretty">
      Competing for the same seat? You choose who to talk to and what to share.
    </p>
  </section>

  <!-- Visibility -->
  <section class="border-t border-border py-16 sm:py-20">
    <SectionLabel text="What others see" />
    <h2 class="mt-6 text-balance max-w-2xl text-3xl font-semibold tracking-tight sm:text-4xl">
      Your progress is visible. You aren't.
    </h2>
    <div class="mt-10 grid gap-px overflow-hidden rounded-xl border border-border bg-border sm:grid-cols-2">
      {#each visibility as v (v.key)}
        <div class="bg-background p-6 sm:p-7">
          <h3 class="text-balance text-lg font-semibold tracking-tight">{v.title}</h3>
          <ul class="mt-4 flex flex-wrap gap-2">
            {#each v.items as item (item)}
              <li class="rounded-md border px-2 py-0.5 text-xs {v.chip}">{item}</li>
            {/each}
          </ul>
        </div>
      {/each}
    </div>
    <p class="mt-6 max-w-3xl text-sm text-muted-foreground text-pretty">
      Applications from before you joined show too. Hide any one with a switch on the job in your tracker.
    </p>
  </section>

  <!-- Control -->
  <section class="border-t border-border py-16 sm:py-20">
    <SectionLabel text="You stay in control" />
    <h2 class="mt-6 text-balance max-w-2xl text-3xl font-semibold tracking-tight sm:text-4xl">
      Leave, block or report at any time.
    </h2>
    <div class="mt-10 grid gap-px overflow-hidden rounded-xl border border-border bg-border sm:grid-cols-3">
      {#each controls as c (c.title)}
        <div class="bg-background p-6 sm:p-7">
          <h3 class="text-balance text-lg font-semibold tracking-tight">{c.title}</h3>
          <p class="mt-2 text-sm leading-relaxed text-muted-foreground text-pretty">{c.body}</p>
        </div>
      {/each}
    </div>
  </section>

  <!-- FAQ. Visible answers and the FAQPage JSON-LD share BUDDIES_FAQ. -->
  <FaqSection items={BUDDIES_FAQ} title="Questions people ask before joining." large />

  <!-- Closing CTA -->
  <section class="border-t border-border py-16 sm:py-20">
    <div class="flex flex-col items-start gap-4 rounded-xl border border-border bg-secondary/40 p-6 sm:p-8">
      <h2 class="text-balance text-2xl font-semibold tracking-tight">Stop interviewing alone.</h2>
      <p class="max-w-xl text-muted-foreground text-pretty">Free, anonymous, and you can leave any time.</p>
      {@render join('buddies-consent-closing')}
      {@render consent('buddies-consent-closing')}
    </div>
  </section>
</div>
