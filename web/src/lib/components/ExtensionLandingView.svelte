<script lang="ts">
  import FaqSection from './FaqSection.svelte';
  import ExtensionPanelPreview from './ExtensionPanelPreview.svelte';
  import { resolve } from '$app/paths';
  import { Button, NumberedGrid, ProviderIcon, SectionLabel } from '#lib/ui/index.js';
  import { EXTENSION_FAQ } from '#lib/extensionFaq.js';
  import { EXTENSION_CLAIMS, EXTENSION_FIREFOX_URL, EXTENSION_STORE_URL } from '#lib/extensionLinks.js';

  // The three claims the panel makes, in the order it makes them on a posting:
  // it reads, it scores, it fills.

  // Autofill, as the panel actually performs it (extension/AGENTS.md). Step 03 is
  // the one that matters and the one a screenshot cannot show: the fills are
  // walked, not batched, so the audit happens while it types instead of after.
  const autofill = [
    {
      n: '01',
      title: 'Maps the real form',
      body: 'It reads every question from the live page, custom dropdowns included, and shows a checklist with a count of required ones.',
    },
    {
      n: '02',
      title: 'Answers from your profile',
      body: 'Values come from your freehire profile. Nothing is invented, and unanswered questions stay visible.',
    },
    {
      n: '03',
      title: 'Fills it in front of you',
      body: 'One question at a time, with a pause between them. The page scrolls to each field and outlines it, so you check as it goes.',
    },
    {
      n: '04',
      title: 'Stops before Submit',
      body: 'The panel never presses it. You read the form and send it.',
    },
  ];

  // Named as examples, never as an allowlist: the form reader works off the DOM,
  // so an unknown career page is the same case as a known vendor.
  const vendors = ['Greenhouse', 'Lever', 'Workday', 'Ashby', 'iCIMS', 'SmartRecruiters', 'Recruitee'];

  // The bounds, each of which is a property of the code rather than a policy.
  const bounds = [
    {
      key: 'panel',
      title: 'Only while the panel is open',
      body: 'Page reads travel over a channel that closes with the side panel.',
    },
    {
      key: 'scheme',
      title: 'Web pages only, checked first',
      body: 'Tabs that are not http or https are refused by their address, before the page is touched.',
    },
    {
      key: 'account',
      title: 'Yours to read and delete',
      body: 'A read page stays in that conversation on your freehire account. You can read or delete it on the web. Deleting it makes the panel start a fresh one.',
    },
  ];

  const start = [
    {
      n: '01',
      title: 'Add it to your browser',
      body: 'Install from the Chrome Web Store or Firefox Add-ons. Open the panel from the toolbar icon.',
    },
    {
      n: '02',
      title: 'Sign in with freehire',
      body: 'Sign in once with a free account. There is no key to copy.',
    },
    {
      n: '03',
      title: 'Open it on a posting',
      body: 'On any site, the match card appears and you can ask the agent about the job.',
    },
  ];
</script>

<div class="flex flex-col">
  <!-- Hero. Left: the pitch. Right: the panel, docked to a posting. -->
  <section class="dot-grid -mx-4 grid items-center gap-12 px-4 pb-16 pt-8 lg:grid-cols-[1.05fr_0.95fr]">
    <div>
      <SectionLabel text="Browser extension" />
      <h1 class="mt-6 max-w-2xl text-balance text-4xl font-semibold leading-[1.0] tracking-tighter sm:text-6xl">
        Apply where you already are.
      </h1>
      <p class="mt-7 max-w-xl text-lg leading-relaxed text-muted-foreground">
        A job-application agent in your browser's side panel. It reads the posting, shows where you fall short and fills
        the application form from your profile, on any site.
      </p>
      <div class="mt-8 flex flex-wrap gap-2">
        {#each EXTENSION_CLAIMS as claim (claim)}
          <span class="rounded-full bg-secondary px-3 py-1 text-sm font-medium text-secondary-foreground">
            {claim}
          </span>
        {/each}
      </div>
      <div class="mt-9 flex flex-wrap items-center gap-3">
        <Button href={EXTENSION_STORE_URL} target="_blank" variant="primary" size="lg">
          <ProviderIcon provider="chrome" class="size-4" />
          Add to Chrome
        </Button>
        <Button href={EXTENSION_FIREFOX_URL} target="_blank" variant="outline" size="lg">
          <ProviderIcon provider="firefox" class="size-4" />
          Add to Firefox
        </Button>
        <Button href={resolve('/jobs')} variant="outline" size="lg">Browse jobs</Button>
      </div>
      <p class="mt-4 max-w-xl text-sm text-muted-foreground">
        Free to install. A free account gets the match card and autofill of standard fields such as name, email and
        phone. Pro adds the AI agent, which reads the page and fills what else your profile can answer. Works in Chrome,
        Chromium browsers with a side panel, and Firefox.
      </p>
    </div>

    <ExtensionPanelPreview />
  </section>

  <!-- The match card. -->
  <section class="border-t border-border py-16 sm:py-20">
    <SectionLabel text="Before you spend the hour" />
    <div class="mt-6 grid gap-10 lg:grid-cols-2 lg:items-center">
      <div>
        <h2 class="max-w-md text-3xl font-semibold tracking-tight sm:text-4xl">
          Know whether you fit, before you apply.
        </h2>
        <p class="mt-5 max-w-md leading-relaxed text-muted-foreground">
          The panel scores the posting against your profile and lists the requirements your history covers and misses.
          It is a coverage count you can check line by line.
        </p>
        <p class="mt-5 max-w-md leading-relaxed text-muted-foreground">
          Postings outside the catalogue get a score too. Saving and the full match analysis need a catalogue entry, so
          they are hidden there.
        </p>
        <div class="mt-8 flex flex-wrap gap-3">
          <Button href={EXTENSION_STORE_URL} target="_blank" variant="primary" size="lg">
            <ProviderIcon provider="chrome" class="size-4" />
            Add to Chrome
          </Button>
          <Button href={EXTENSION_FIREFOX_URL} target="_blank" variant="outline" size="lg">
            <ProviderIcon provider="firefox" class="size-4" />
            Add to Firefox
          </Button>
          <Button href={resolve('/features/tailor')} variant="ghost" size="lg">Then tailor the CV</Button>
        </div>
      </div>

      <!-- The card, at reading size. -->
      <figure class="overflow-hidden rounded-xl border border-border bg-card shadow-sm">
        <figcaption class="flex items-center gap-2 border-b border-border px-4 py-2.5 text-xs text-muted-foreground">
          <span class="size-2.5 rounded-full bg-muted-foreground/30"></span>
          freehire · side panel
        </figcaption>
        <div class="p-5">
          <div class="flex items-baseline gap-3">
            <p class="text-4xl font-semibold tabular-nums">78%</p>
            <p class="text-sm text-muted-foreground">19 of 25 skills covered</p>
          </div>
          <div class="mt-5">
            <SectionLabel text="You have" />
            <div class="mt-2.5 flex flex-wrap gap-1.5">
              {#each ['Distributed systems', 'Kafka', 'Postgres', 'AWS', 'Go'] as skill (skill)}
                <span
                  class="rounded-md border border-success-strong/50 px-2 py-0.5 font-mono text-xs text-success-strong"
                >
                  {skill}
                </span>
              {/each}
            </div>
          </div>
          <div class="mt-5">
            <SectionLabel text="They want, you don't" />
            <div class="mt-2.5 flex flex-wrap gap-1.5">
              {#each ['Scala', 'JVM tuning'] as skill (skill)}
                <span class="rounded-md border border-warning/50 px-2 py-0.5 font-mono text-xs text-warning-strong">
                  {skill}
                </span>
              {/each}
            </div>
          </div>
          <p class="mt-5 border-t border-border pt-4 text-sm leading-relaxed text-muted-foreground">
            The JVM line is the one a screener will catch. Everything else lines up.
          </p>
        </div>
      </figure>
    </div>
  </section>

  <!-- Autofill. -->
  <section class="border-t border-border py-16 sm:py-20">
    <SectionLabel text="Autofill" />
    <div class="mt-6 max-w-2xl">
      <h2 class="text-3xl font-semibold tracking-tight sm:text-4xl">It reads the form and fills it in. You send it.</h2>
      <p class="mt-5 leading-relaxed text-muted-foreground">
        Stop retyping your phone number. The panel fills the form slowly enough for you to watch.
      </p>
    </div>
    <NumberedGrid items={autofill} class="mt-10 sm:grid-cols-2" />

    <div class="mt-10 grid gap-10 lg:grid-cols-2 lg:items-center">
      <!-- The checklist, as the panel keeps it. -->
      <figure class="overflow-hidden rounded-xl border border-border bg-card shadow-sm">
        <figcaption
          class="flex items-center justify-between border-b border-border px-4 py-2.5 text-xs text-muted-foreground"
        >
          <span>Application form</span>
          <span class="tabular-nums">32 of 33 required answered</span>
        </figcaption>
        <ul class="divide-y divide-border text-sm">
          {#each
            [
              ['Full name', 'Alex Moreau'],
              ['Email', 'alex@example.com'],
              ['Years of experience', '8'],
              ['Work authorisation', 'EU citizen'],
              ['Notice period', '1 month'],
            ] as [label, value] (label)
          }
            <li class="flex items-baseline gap-3 px-4 py-2.5">
              <span class="text-success-strong">✓</span>
              <span class="w-40 shrink-0 text-muted-foreground">{label}</span>
              <span class="truncate">{value}</span>
            </li>
          {/each}
          <li class="flex items-baseline gap-3 bg-warning/5 px-4 py-2.5">
            <span class="text-warning-strong">•</span>
            <span class="w-40 shrink-0 text-muted-foreground">Why this company?</span>
            <span class="truncate text-muted-foreground italic">yours to write</span>
          </li>
        </ul>
      </figure>

      <div>
        <h3 class="text-2xl font-semibold tracking-tight">It knows what is not an application.</h3>
        <p class="mt-4 leading-relaxed text-muted-foreground">
          It fills only pages that look like a real application, for example with a CV upload. Newsletter boxes and
          job-alert signups stay empty.
        </p>
        <p class="mt-4 leading-relaxed text-muted-foreground">
          The checklist appears on more pages, such as a screening step with no upload. Nothing is typed there.
        </p>
      </div>
    </div>
  </section>

  <!-- The agent. -->
  <section class="border-t border-border py-16 sm:py-20">
    <SectionLabel text="The agent" />
    <div class="mt-6 grid gap-10 lg:grid-cols-2 lg:items-center">
      <div>
        <h2 class="max-w-md text-3xl font-semibold tracking-tight sm:text-4xl">Ask about the page in front of you.</h2>
        <p class="mt-5 max-w-md leading-relaxed text-muted-foreground">
          Ask whether the job is a fit and the agent reads the tab itself. There is no "read this page" button.
        </p>
        <p class="mt-5 max-w-md leading-relaxed text-muted-foreground">
          The conversation names every read as it happens. Addresses appear without query or fragment, where session
          tokens live.
        </p>
      </div>

      <!-- A turn, as the panel renders one. -->
      <figure class="overflow-hidden rounded-xl border border-border bg-card shadow-sm">
        <figcaption class="flex items-center gap-2 border-b border-border px-4 py-2.5 text-xs text-muted-foreground">
          <span class="size-2.5 rounded-full bg-muted-foreground/30"></span>
          freehire · Chat
        </figcaption>
        <div class="flex flex-col gap-3 p-4 text-sm">
          <p class="ml-auto max-w-[85%] rounded-lg bg-secondary px-3 py-2 leading-relaxed">
            is this a fit? and what would they push back on?
          </p>
          <p class="font-mono text-xs text-brand">
            ⏺ read_current_page <span class="text-muted-foreground">— careers.example.com</span>
          </p>
          <p class="leading-relaxed">
            Close. They want <span class="rounded bg-secondary px-1">Scala on the JVM</span> and you have neither, which
            is the one gap a screener will catch. The rest lines up: distributed systems, streaming data, AWS.
          </p>
          <p class="font-mono text-xs text-brand">
            ⏺ read_profile <span class="text-muted-foreground">— your CV</span>
          </p>
          <p class="leading-relaxed">
            Your Kafka work is the closest thing you have to their throughput requirement. Lead with it, and say plainly
            that the JVM is a gap you would close.
          </p>
          <div class="mt-1 flex items-center gap-2 border-t border-border pt-3 text-xs text-muted-foreground">
            <span class="flex-1 rounded-lg border border-border px-3 py-2">Message the agent…</span>
            <span class="flex size-8 items-center justify-center rounded-full bg-brand text-brand-foreground">↑</span>
          </div>
        </div>
      </figure>
    </div>
  </section>

  <!-- Where it works. -->
  <section class="border-t border-border py-16 sm:py-20">
    <SectionLabel text="Where it works" />
    <div class="mt-6 max-w-2xl">
      <h2 class="text-3xl font-semibold tracking-tight sm:text-4xl">On the page you are on.</h2>
      <p class="mt-5 leading-relaxed text-muted-foreground">
        The panel works on the open tab, not a list of known sites. It reads the live page, so unfamiliar career pages
        work like familiar vendors.
      </p>
    </div>
    <div class="mt-8 flex flex-wrap gap-2">
      {#each vendors as vendor (vendor)}
        <span class="rounded-full border border-border bg-background px-3.5 py-1.5 text-sm font-medium">
          {vendor}
        </span>
      {/each}
      <span class="rounded-full bg-secondary px-3.5 py-1.5 text-sm font-medium text-secondary-foreground">
        + any company career page
      </span>
    </div>
  </section>

  <!-- The bounds. -->
  <section class="border-t border-border py-16 sm:py-20">
    <SectionLabel text="What it can and cannot see" />
    <div class="mt-6 max-w-2xl">
      <h2 class="text-3xl font-semibold tracking-tight sm:text-4xl">Nothing is read in the background.</h2>
      <p class="mt-5 leading-relaxed text-muted-foreground">
        Be suspicious of extensions that can see every page. These three limits are built in.
      </p>
    </div>
    <div class="mt-10 grid gap-px overflow-hidden rounded-xl border border-border bg-border sm:grid-cols-3">
      {#each bounds as bound (bound.key)}
        <div class="bg-background p-6 sm:p-7">
          <h3 class="text-lg font-semibold tracking-tight">{bound.title}</h3>
          <p class="mt-2 text-sm leading-relaxed text-muted-foreground">{bound.body}</p>
        </div>
      {/each}
    </div>
    <p class="mt-6 max-w-3xl text-sm leading-relaxed text-muted-foreground">
      The extension sends data only to freehire. There is no analytics endpoint and no second host in the manifest.
    </p>
  </section>

  <!-- Getting started. -->
  <section class="border-t border-border py-16 sm:py-20">
    <SectionLabel text="Getting started" />
    <NumberedGrid items={start} class="mt-10 sm:grid-cols-3" />
  </section>

  <!-- FAQ. Visible answers and the FAQPage JSON-LD share EXTENSION_FAQ. -->
  <FaqSection items={EXTENSION_FAQ} title="Frequently asked questions." />

  <!-- Closing CTA. -->
  <section class="border-t border-border py-16 sm:py-20">
    <div class="flex flex-col items-start gap-4 rounded-xl border border-border bg-secondary/40 p-6 sm:p-8">
      <h2 class="text-2xl font-semibold tracking-tight">Put it beside the next posting you open.</h2>
      <p class="max-w-xl leading-relaxed text-muted-foreground">
        Free to install. Works on pages freehire does not track too.
      </p>
      <div class="flex flex-wrap gap-3">
        <Button href={EXTENSION_STORE_URL} target="_blank" variant="primary" size="lg">
          <ProviderIcon provider="chrome" class="size-4" />
          Add to Chrome
        </Button>
        <Button href={EXTENSION_FIREFOX_URL} target="_blank" variant="outline" size="lg">
          <ProviderIcon provider="firefox" class="size-4" />
          Add to Firefox
        </Button>
        <Button href={resolve('/jobs')} variant="outline" size="lg">Browse jobs</Button>
      </div>
    </div>
  </section>
</div>
