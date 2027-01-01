<script lang="ts">
  import { page } from '$app/state';
  import { resolve } from '$app/paths';
  import { isAuthenticated } from '#lib/auth.svelte.js';
  import Seo from '#lib/components/Seo.svelte';
  import SupportPanel from '#lib/components/SupportPanel.svelte';

  const repoUrl = 'https://github.com/strelov1/freehire';
  const issuesUrl = 'https://github.com/strelov1/freehire/issues';
  const telegramUrl = 'https://t.me/freehiredev';
  const contactEmail = 'hello@freehire.me';

  const canonical = $derived(`${page.url.origin}/support`);

  const link = 'font-medium text-foreground underline-offset-4 hover:underline';

  // The help assistant runs on the session cookie, so it is offered to a signed-in visitor only.
  let helpOpen = $state(false);
</script>

<Seo
  title="Support — freehire"
  description="Help with freehire on the web and mobile app: profile match, subscription, account deletion and how to reach us."
  {canonical}
/>

<div class="mx-auto w-full max-w-3xl px-4 py-6">
  <div class="flex flex-col gap-8">
    <header class="flex flex-col gap-3">
      <p class="font-mono text-xs text-muted-foreground">// support</p>
      <h1 class="text-4xl font-semibold leading-none tracking-tighter sm:text-5xl">Support</h1>
    </header>

    <p class="text-base leading-relaxed text-muted-foreground">
      Something not working as expected? Write to
      <a href="mailto:{contactEmail}" class={link}>{contactEmail}</a>. A person reads it.
    </p>

    {#if isAuthenticated()}
      <div class="flex flex-col items-start gap-2 rounded-lg border border-border p-4 text-sm text-muted-foreground">
        <p>
          <span class="text-foreground">Ask the help assistant.</span> It answers right away, sees your plan and limits,
          and hands off to a person when it cannot help.
        </p>
        <button
          type="button"
          onclick={() => (helpOpen = true)}
          class="rounded-md bg-primary px-3 py-1.5 text-sm font-medium text-primary-foreground transition-colors hover:bg-primary/90"
        >
          Open the help assistant
        </button>
      </div>
      <SupportPanel open={helpOpen} onClose={() => (helpOpen = false)} />
    {/if}

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Get in touch</h2>
      <ul class="flex flex-col gap-2 text-sm leading-relaxed text-muted-foreground">
        <li>
          <span class="text-foreground">Email</span>: <a href="mailto:{contactEmail}" class={link}>{contactEmail}</a>.
          Best for your account, data or payments.
        </li>
        <li>
          <span class="text-foreground">GitHub issues</span>:
          <a href={issuesUrl} class={link}>report a bug or request a feature</a>. Public, and the fastest route to a
          fix.
        </li>
        <li>
          <span class="text-foreground">Telegram</span>: <a href={telegramUrl} class={link}>@freehiredev</a>, for
          questions and release notes.
        </li>
      </ul>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">The profile match</h2>
      <div class="flex flex-col gap-3 text-sm leading-relaxed text-muted-foreground">
        <p>
          <span class="text-foreground">Why does a job show no match percentage?</span> The match compares the job with
          the skills in your profile, so sign in and add at least one skill. A job with no recognised skills says so
          instead of showing 0%.
        </p>
        <p>
          <span class="text-foreground">What does "Close" mean?</span> A skill you lack that is adjacent to one you
          have. The chip names both: <code class="rounded bg-muted px-1 py-0.5 text-xs">azure · aws</code> means "the
          job wants Azure; you have AWS". A close match counts half of an exact one.
        </p>
        <p>
          <span class="text-foreground">The match is wrong about a skill I have.</span> Tap the chip and add the skill
          to your profile. It counts immediately on every job. A chip also lets you mark a skill you would rather not be
          shown.
        </p>
        <p>
          <span class="text-foreground">What are the "Requirements" under the match?</span> Rule-based checks against
          your CV: years of experience, education, languages, work authorisation. They are advisory and never hide a job
          or push it down the list.
        </p>
      </div>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Jobs and postings</h2>
      <div class="flex flex-col gap-3 text-sm leading-relaxed text-muted-foreground">
        <p>
          <span class="text-foreground">What does "Open 75d" mean on a card?</span> How long the posting has been open,
          when that is longer than its date suggests. freehire also marks reposts and postings with several live copies.
          These usually mean the role is not really being filled.
        </p>
        <p>
          <span class="text-foreground">A job I applied to is gone.</span> A posting closes when its source removes it.
          It leaves search and shows as closed. Jobs you saved or tracked stay in your tracker with their details.
        </p>
        <p>
          <span class="text-foreground">The apply button opens someone else's site.</span> That is the employer's own
          application form. With Pro, background auto-apply can fill in and submit the form on some application systems.
          Some employers publish on freehire and take applications here.
        </p>
      </div>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Account and subscription</h2>
      <div class="flex flex-col gap-3 text-sm leading-relaxed text-muted-foreground">
        <p>
          <span class="text-foreground">I cannot sign in.</span> If you signed up with Google, GitHub, LinkedIn or
          Apple, use that button. The account has no password until you set one. If you set one, use "Forgot password".
          Still stuck? Email us from the address on the account.
        </p>
        <p>
          <span class="text-foreground">How do I cancel Pro?</span> Cancel it where you bought it. An iPhone app
          subscription is cancelled in
          <a href="https://apps.apple.com/account/subscriptions" class={link}>Apple's subscription settings</a>; a web
          one on your <a href={resolve('/my/plan')} class={link}>plan page</a>. Cancelling stops the renewal. The plan
          stays active until the paid period ends.
        </p>
        <p>
          <span class="text-foreground">A charge I do not recognise.</span> Apple, not us, handles refunds for in-app
          purchases: <a href="https://reportaproblem.apple.com" class={link}>reportaproblem.apple.com</a>. For a web
          card payment, email us and we will sort it out.
        </p>
        <p>
          <span class="text-foreground">How do I delete my account?</span> Use the app or website: see
          <a href={resolve('/delete-account')} class={link}>deleting your account</a>. It is permanent, with no grace
          period or recovery.
        </p>
      </div>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">The mobile app</h2>
      <div class="flex flex-col gap-3 text-sm leading-relaxed text-muted-foreground">
        <p>
          <span class="text-foreground">Notifications are not arriving.</span> Allow notifications for freehire in your
          device settings and check that the device is listed on your account. Signing out removes its registration.
        </p>
        <p>
          <span class="text-foreground">The app and the website disagree.</span> They share one account and database, so
          it is almost always a stale screen. Pull to refresh. If it persists, tell us what each one showed.
        </p>
      </div>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Also useful</h2>
      <ul class="flex flex-col gap-2 text-sm leading-relaxed text-muted-foreground">
        <li><a href={resolve('/privacy')} class={link}>Privacy Policy</a>: what we collect and why.</li>
        <li><a href={resolve('/terms')} class={link}>Terms of Service</a>.</li>
        <li><a href={resolve('/delete-account')} class={link}>Deleting your account</a>: how, and what it removes.</li>
        <li>
          <a href={resolve('/how-it-works')} class={link}>How freehire works</a>: where jobs come from and how we
          deduplicate them.
        </li>
        <li><a href={repoUrl} class={link}>Source code</a>: what freehire does with your data.</li>
      </ul>
    </section>
  </div>
</div>
