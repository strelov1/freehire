<script lang="ts">
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { ArrowLeft, Mail } from '@lucide/svelte';
  import { track } from '#lib/analytics.js';
  import Seo from '#lib/components/Seo.svelte';
  import { gmailHref, mailtoHref } from '#lib/followup.js';
  import { Button, FormField, Input, Table, tableVariants } from '#lib/ui/index.js';

  const path = resolve('/recruiters/leads');
  const recipient = 'hello@freehire.me';
  const subject = 'Client leads for my agency';
  const requestHref = `mailto:${recipient}?subject=${encodeURIComponent(subject)}`;
  // A separate subject, so a question is never mistaken for a request that accepted the rules.
  const questionHref = `mailto:${recipient}?subject=${encodeURIComponent('Question about client leads')}`;

  // The request quotes this date, so the email records which version of the rules the
  // agency accepted. Bump it whenever the rules below change.
  const rulesVersion = 'December 30, 2026';

  const table = tableVariants();

  const sample = [
    {
      company: 'Beacon AI',
      size: 'About 20 people',
      role: 'Senior Software Engineer, Backend',
      place: 'San Carlos, hybrid',
      reason: 'Reposted 4 times since September',
    },
    {
      company: 'Kodiak',
      size: 'About 270 people',
      role: 'Senior AI Infrastructure Engineer, Model Training',
      place: 'Mountain View, CA',
      reason: 'Hiring since July, reposted last week',
    },
    {
      company: 'Rad AI',
      size: 'About 240 people',
      role: 'Principal Software Engineer, Full Stack',
      place: 'San Francisco, on site',
      reason: 'Open 118 days',
    },
    {
      company: 'MaintainX',
      size: 'About 600 people',
      role: 'Principal Full-Stack Developer, Core',
      place: 'San Francisco',
      reason: 'Open 75 days',
    },
    {
      company: 'Funnel Leasing',
      size: 'About 180 people',
      role: 'Manager, Software Engineering, Mobile Apps',
      place: 'United States',
      reason: 'Open 54 days',
    },
  ];

  const checks = [
    { title: 'Direct employer', body: 'We leave out staffing agencies, outsourcing companies, and government.' },
    {
      title: 'A size you can sell to',
      body: 'We look for small and mid-size companies and leave out large enterprises.',
    },
    { title: 'Still open', body: 'We check the role on the employer’s own site on the day we send the list.' },
  ];

  const questions = [
    {
      question: 'Do I get contacts?',
      answer:
        'Where we find one, yes: the name, job title, and work email of a person who recruits at that company. Where we find nobody, the contact is left empty and you still get the company and the role.',
    },
    {
      question: 'Where does the data come from?',
      answer:
        'Roles come from employers’ own hiring systems. freehire keeps the history of each role, so we can see how long it has been open and when it was posted again. Contacts come from a provider of business contact data, which we name in the email with your leads.',
    },
    {
      question: 'What happens after I email?',
      answer:
        'We reply with 10 leads from the current list. If they are useful, we agree by email when your weekly list starts.',
    },
    {
      question: 'What if a lead is wrong?',
      answer:
        'Tell us if a role turns out to be closed, or if an agency or a large enterprise slips in. We replace that lead.',
    },
  ];

  const rules = [
    'Use the contacts for business-to-business outreach only. Never contact anyone as a consumer.',
    'Contact a person, by any channel, only about matters related to their professional role.',
    'In your first message, say who you are, say that you obtained the person’s work details through our data provider, and offer a simple, free way to object to further contact. We name the provider in the email with your leads.',
    'When someone objects, stop without delay and keep your own list of people not to contact. When we or the provider tell you that a person has opted out, stop using their details without delay, and within 30 days at the latest.',
    'If a contact includes a phone number, check the do-not-call registers that apply before you call, and get consent where the law requires it.',
    'Do not resell the contacts or share them outside your agency.',
    'Do not use the contacts for consumer marketing, for automated calls or messages without the consent the law requires, for harassment, or for any unlawful purpose.',
    'Do not use the contacts to infer or process special categories of personal data, such as health, religion, or political views, or to build a profile of a person’s private life.',
    'You are an independent controller of the contacts you receive. You alone are responsible for following data protection and direct marketing law, including the GDPR, the national laws that implement it, and the rules on phone and email outreach.',
    'We keep a record of which contacts you received, and we give it to the provider if they ask for it.',
    'Any breach of these rules is a material breach. We can suspend or end your access immediately, you must then stop using the contacts, and we keep every other remedy we have.',
  ];

  let agency = $state('');
  let email = $state('');
  let roles = $state('');

  function openDraft(event: SubmitEvent) {
    event.preventDefault();
    const draft = {
      recipient,
      subject,
      body: [
        `Agency: ${agency.trim()}`,
        `Work email: ${email.trim()}`,
        `Roles we place: ${roles.trim()}`,
        `On behalf of the agency, I accept the rules for using the contacts, version of ${rulesVersion}: ${page.url.origin}${path}#contact-rules`,
      ].join('\r\n'),
    };
    track('client_leads_draft');
    // A browser with no registered mail app does nothing at all on a mailto link.
    if (event.submitter?.id === 'leads-gmail') window.open(gmailHref(draft), '_blank', 'noopener');
    else location.assign(mailtoHref(draft));
  }
</script>

<Seo
  title="Client leads for software recruiting agencies — freehire"
  description="Every Monday, 50 US companies that are hiring software engineers, with the reason to call and a contact where we find one. Get 10 leads free."
  canonical={page.url.origin + path}
/>

<div class="mx-auto w-full max-w-6xl px-4 pb-16 pt-6 sm:pb-24">
  <a
    href={resolve('/recruiters')}
    class="inline-flex min-h-11 items-center gap-2 text-sm font-medium underline-offset-4 hover:underline focus-visible:underline"
  >
    <ArrowLeft class="size-4" aria-hidden="true" />
    For recruiters
  </a>

  <div class="flex flex-col gap-16 pt-8 sm:gap-24 lg:pt-14">
    <div class="grid items-start gap-y-8 lg:grid-cols-2 lg:gap-x-16">
      <div class="flex flex-col gap-6">
        <h1 class="text-balance text-4xl font-semibold leading-none tracking-tight sm:text-6xl">
          50 new client prospects for your agency, every Monday
        </h1>
        <p class="max-w-xl text-lg leading-relaxed text-muted-foreground">
          US companies hiring software engineers right now, taken from their own career pages. You see how long each
          role has been open and whether it was posted again, so you know who to call first. Where we find one, you also
          get the work email of a person who recruits there.
        </p>
      </div>

      <section
        id="free-leads"
        class="min-w-0 scroll-mt-24 rounded-xl bg-muted p-6 sm:p-8"
        aria-labelledby="free-leads-title"
      >
        <h2 id="free-leads-title" class="text-2xl font-semibold tracking-tight">Get 10 leads free</h2>
        <p id="leads-email-hint" class="mt-2 text-sm leading-relaxed text-muted-foreground">
          Both buttons open a draft with these details. Review it and send it. If the first one opens nothing, use
          Gmail.
        </p>
        <form
          class="mt-6 flex flex-col items-start gap-5"
          action={requestHref}
          method="post"
          enctype="text/plain"
          onsubmit={openDraft}
          aria-describedby="leads-email-hint"
        >
          <FormField label="Agency name" class="w-full">
            {#snippet children({ id })}
              <Input
                {id}
                name="Agency"
                autocomplete="organization"
                placeholder="Your agency"
                bind:value={agency}
                required
                pattern=".*\S.*"
                maxlength={80}
                class="w-full bg-background"
              />
            {/snippet}
          </FormField>
          <FormField label="Work email" class="w-full">
            {#snippet children({ id })}
              <Input
                {id}
                name="Work email"
                type="email"
                autocomplete="email"
                placeholder="you@agency.com"
                bind:value={email}
                required
                class="w-full bg-background"
              />
            {/snippet}
          </FormField>
          <FormField label="Roles you place" class="w-full">
            {#snippet children({ id })}
              <Input
                {id}
                name="Roles we place"
                placeholder="Backend engineers, US remote"
                bind:value={roles}
                required
                pattern=".*\S.*"
                maxlength={120}
                class="w-full bg-background"
              />
            {/snippet}
          </FormField>
          <label class="flex items-start gap-2 text-sm">
            <input
              type="checkbox"
              name="On behalf of the agency, I accept the rules for using the contacts"
              value="version of {rulesVersion}"
              required
              class="mt-0.5 size-4 shrink-0 accent-current"
            />
            <span>
              I accept the
              <a href="#contact-rules" class="font-medium underline underline-offset-4">rules for using the contacts</a>
            </span>
          </label>
          <div class="flex flex-wrap items-center gap-3">
            <Button type="submit" variant="primary" size="lg">
              Open email draft <Mail class="size-4" aria-hidden="true" />
            </Button>
            <Button type="submit" id="leads-gmail" size="lg">Open in Gmail</Button>
          </div>
        </form>
        <p class="mt-5 border-t border-border pt-4 text-sm leading-relaxed text-muted-foreground">
          No card needed. $99 a month if you stay, cancel any time. Questions first? Write to
          <a href={questionHref} class="font-medium text-foreground underline underline-offset-4">{recipient}</a>.
        </p>
      </section>
    </div>

    <section aria-labelledby="sample-heading">
      <h2 id="sample-heading" class="text-balance text-3xl font-semibold tracking-tight sm:text-4xl">
        A sample from December 30, 2026
      </h2>
      <Table class="mt-7">
        {#snippet header()}
          <tr>
            <th scope="col" class={table.th()}>Company</th>
            <th scope="col" class={table.th()}>Open role</th>
            <th scope="col" class={table.th()}>Why call now</th>
          </tr>
        {/snippet}
        {#each sample as lead (lead.company)}
          <tr class={table.tr()}>
            <th scope="row" class="{table.td()} text-left font-normal">
              <span class="block font-semibold">{lead.company}</span>
              <span class="text-muted-foreground">{lead.size}</span>
            </th>
            <td class={table.td()}>
              <span class="block">{lead.role}</span>
              <span class="text-muted-foreground">{lead.place}</span>
            </td>
            <td class={table.td()}>{lead.reason}</td>
          </tr>
        {/each}
      </Table>
      <p class="mt-4 max-w-2xl text-sm leading-relaxed text-muted-foreground">
        Your spreadsheet also has a link to each role and, where we find one, a contact. We leave contacts out of this
        public sample.
      </p>
    </section>

    <section aria-labelledby="checks-heading">
      <h2 id="checks-heading" class="text-balance text-3xl font-semibold tracking-tight sm:text-4xl">
        Every lead passes three checks
      </h2>
      <dl class="mt-7 grid gap-x-8 gap-y-6 sm:grid-cols-3">
        {#each checks as check (check.title)}
          <div class="border-t border-border pt-4">
            <dt class="font-semibold">{check.title}</dt>
            <dd class="mt-2 text-sm leading-relaxed text-muted-foreground">{check.body}</dd>
          </div>
        {/each}
      </dl>
    </section>

    <section
      class="flex flex-col items-start gap-5 rounded-xl bg-muted p-6 sm:flex-row sm:items-center sm:justify-between sm:p-8"
      aria-labelledby="price-heading"
    >
      <div>
        <h2 id="price-heading" class="text-2xl font-semibold tracking-tight">$99 a month</h2>
        <p class="mt-1 text-sm leading-relaxed text-muted-foreground">
          50 leads every Monday in a spreadsheet, with no company repeated within three months. Month to month, with no
          setup fee.
        </p>
      </div>
      <Button href="#free-leads" size="lg">Start with 10 free leads</Button>
    </section>

    <section aria-labelledby="leads-questions-heading">
      <h2 id="leads-questions-heading" class="text-3xl font-semibold tracking-tight">Questions</h2>
      <dl class="mt-5 grid gap-x-10 sm:grid-cols-2">
        {#each questions as item (item.question)}
          <div class="border-t border-border py-4">
            <dt class="font-semibold">{item.question}</dt>
            <dd class="mt-2 text-sm leading-relaxed text-muted-foreground">{item.answer}</dd>
          </div>
        {/each}
      </dl>
    </section>

    <section id="contact-rules" class="max-w-3xl scroll-mt-24" aria-labelledby="contact-rules-heading">
      <h2 id="contact-rules-heading" class="text-3xl font-semibold tracking-tight">Rules for using the contacts</h2>
      <!-- The links open a new tab: leaving the page would empty the form above. -->
      <p class="mt-3 text-sm leading-relaxed text-muted-foreground">
        Version of {rulesVersion}. These rules are an agreement between your agency and ILYA STRELOV TECNOLOGIA DA
        INFORMACAO LTDA, the company that operates freehire. They apply together with our
        <a
          href={resolve('/terms')}
          target="_blank"
          rel="noopener noreferrer"
          class="font-medium text-foreground underline underline-offset-4"
        >
          Terms of Service
        </a>. If you were contacted and want your details removed, see our
        <a
          href={resolve('/privacy')}
          target="_blank"
          rel="noopener noreferrer"
          class="font-medium text-foreground underline underline-offset-4"
        >
          Privacy Policy
        </a>.
      </p>
      <ol class="mt-5 flex list-decimal flex-col gap-3 pl-5 text-sm leading-relaxed text-muted-foreground">
        {#each rules as rule (rule)}
          <li class="pl-1">{rule}</li>
        {/each}
      </ol>
    </section>
  </div>
</div>
