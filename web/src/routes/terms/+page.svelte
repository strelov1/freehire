<script lang="ts">
  import { page } from '$app/state';
  import { resolve } from '$app/paths';
  import Seo from '#lib/components/Seo.svelte';

  const repoUrl = 'https://github.com/strelov1/freehire';
  const telegramUrl = 'https://t.me/freehiredev';
  const contactEmail = 'hello@freehire.me';

  const canonical = $derived(`${page.url.origin}/terms`);

  // Static effective date — bump whenever the terms change.
  const lastUpdated = 'October 28, 2026';
</script>

<Seo
  title="Terms of Service — freehire"
  description="Terms for using freehire: your account, acceptable use, job listings, AI features and liability."
  {canonical}
/>

<div class="mx-auto w-full max-w-3xl px-4 py-6">
  <div class="flex flex-col gap-8">
    <header class="flex flex-col gap-3">
      <p class="font-mono text-xs text-muted-foreground">// legal</p>
      <h1 class="text-4xl font-semibold leading-[1.0] tracking-tighter sm:text-5xl">Terms of Service</h1>
      <p class="text-sm text-muted-foreground">Last updated: {lastUpdated}</p>
    </header>

    <p class="text-base leading-relaxed text-muted-foreground">
      freehire (<a href="https://freehire.me" class="font-medium text-foreground underline-offset-4 hover:underline">
        freehire.me
      </a>), including our mobile app, is a free, open-source IT job aggregator. By using it, you agree to these terms.
    </p>

    <p class="text-sm leading-relaxed text-muted-foreground">
      freehire is operated by ILYA STRELOV TECNOLOGIA DA INFORMACAO LTDA (CNPJ 58.774.293/0001-44), Florianópolis,
      Brazil.
    </p>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">The service</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        We aggregate job postings from public company career boards and other public sources, and normalise and
        deduplicate them. You can search, filter, save and track them. You can also run optional AI features: CV
        matching and match analysis.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Your account</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        You are responsible for activity on your account and for keeping your credentials secure. You can delete your
        account at any time in account settings or the app. See
        <a href={resolve('/delete-account')} class="font-medium text-foreground underline-offset-4 hover:underline">
          Account Deletion
        </a>
        for how.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Acceptable use</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Don't misuse the service: no scraping beyond our documented API (and within it, the data licence below), no
        attempts to bypass rate limits or authentication, no uploading unlawful content, no harassing or defrauding
        anyone. We may suspend or terminate accounts that break these rules.
      </p>
      <p class="text-sm leading-relaxed text-muted-foreground">
        In interview buddies, don't send spam, harass or threaten members, or use chat to scam people. You can block or
        report a conversation.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Job listings</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Job postings come from third-party sources. We don't control their content or accuracy, or guarantee a listing
        is still open. Applying is between you and the employer, and we're not a party to it.
      </p>
    </section>

    <section id="data-licence" class="flex scroll-mt-20 flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Data licence for API plans</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        While your account holds an
        <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- resolve() is applied; the rule cannot see through the appended section anchor -->
        <a href={resolve('/pricing') + '#api'} class="font-medium text-foreground underline-offset-4 hover:underline">
          API plan
        </a>, you may store data you read through our API and show it in your own product, including a commercial one.
        You may keep its history for analysis over time and use it to build, train and evaluate statistical or
        machine-learning models. You may not resell or redistribute the raw data, whether as a download, a dataset, or
        an API or feed whose purpose is to hand the postings on to other services. When the plan ends, stop showing the
        postings in your product. You may keep what you stored for your own internal analysis. What you derived from the
        data (aggregated figures, trends, indicators and the models you trained) stays yours. You may keep using it,
        commercially too, as long as it does not reproduce the postings themselves.
      </p>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Without a plan, the API is for personal and non-commercial use: your own job search, research, or a tool you run
        for yourself. Showing our postings in a product or service you offer to others, paid or not, needs a plan. The
        postings still belong to the employers who published them. These terms grant no rights that an employer or
        original source has not given us.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">AI features</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Match analysis, CV matching and similar features use a language model and can be wrong. They're a research aid,
        not career or legal advice. Use your own judgment before acting on them.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">No warranty, limited liability</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        The service is provided "as is," without warranties of any kind. To the extent permitted by law, we're not
        liable for indirect, incidental, or consequential damages arising from your use of it.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Changes</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        We may update these terms as the product changes. Material changes will appear here with a new "last updated"
        date.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Contact</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Questions about these terms? Reach us at
        <a href="mailto:{contactEmail}" class="font-medium text-foreground underline-offset-4 hover:underline">
          {contactEmail}
        </a>, on
        <a href={telegramUrl} class="font-medium text-foreground underline-offset-4 hover:underline">Telegram</a>, or
        via <a href={repoUrl} class="font-medium text-foreground underline-offset-4 hover:underline">GitHub</a>.
      </p>
    </section>
  </div>
</div>
