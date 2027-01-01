<script lang="ts">
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import Seo from '#lib/components/Seo.svelte';
  import GoogleDataSection from './GoogleDataSection.svelte';

  const repoUrl = 'https://github.com/strelov1/freehire';
  const telegramUrl = 'https://t.me/freehiredev';
  // Confirmed monitored. This is the address a data-subject request and the Google OAuth
  // review team both arrive at, so it has to stay a mailbox somebody actually reads —
  // the same string is published on /terms, /support and /delete-account.
  const contactEmail = 'hello@freehire.me';

  const canonical = $derived(`${page.url.origin}/privacy`);

  // Static effective date — freehire has no Date.now-driven content, and a hard
  // date is what a privacy policy needs. Bump this whenever the policy changes.
  const lastUpdated = 'January 1, 2027';
</script>

<Seo
  title="Privacy Policy — freehire"
  description="How freehire collects, uses and stores your data: accounts, job tracking, CV analysis, cookies and third-party services."
  {canonical}
/>

<div class="mx-auto w-full max-w-3xl px-4 py-6">
  <div class="flex flex-col gap-8">
    <header class="flex flex-col gap-3">
      <p class="font-mono text-xs text-muted-foreground">// legal</p>
      <h1 class="text-4xl font-semibold leading-[1.0] tracking-tighter sm:text-5xl">Privacy Policy</h1>
      <p class="text-sm text-muted-foreground">Last updated: {lastUpdated}</p>
    </header>

    <p class="text-base leading-relaxed text-muted-foreground">
      freehire (<a href="https://freehire.me" class="font-medium text-foreground underline-offset-4 hover:underline">
        freehire.me
      </a>) is a free, open-source IT job aggregator. We collect only what the product needs.
    </p>

    <p class="text-sm leading-relaxed text-muted-foreground">
      freehire is operated by ILYA STRELOV TECNOLOGIA DA INFORMACAO LTDA (CNPJ 58.774.293/0001-44), Florianópolis,
      Brazil, which is the controller of your personal data.
    </p>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">What we collect</h2>
      <ul class="flex flex-col gap-3 text-sm leading-relaxed text-muted-foreground">
        <li>
          <span class="font-medium text-foreground">Account data.</span> When you register, we store your email address.
          With password sign-in we also store a salted bcrypt hash of your password, never the plaintext. With Google,
          GitHub, LinkedIn or Apple sign-in we store your verified email, a provider identifier and, if you have no
          photo yet, your profile picture. We do not keep the provider's tokens, with one exception: Sign in with Apple
          in our iOS app stores an encrypted Apple token, which we use to revoke the sign-in when you delete your
          account. Connecting Gmail or Google Calendar is a separate opt-in that does store a token (see “Gmail and
          Google Calendar”).
        </li>
        <li>
          <span class="font-medium text-foreground">Job activity.</span> When you save, view, apply to or track a job,
          we store the job, timestamps, application stage and your notes to show your pipeline.
        </li>
        <li>
          <span class="font-medium text-foreground">CV / résumé.</span> If you upload a CV, we store the file and its
          extracted text. On upload we send the whole text, including your contact details, to our language-model
          provider to read your skills and experience from it. AI features you use, such as match analysis, CV
          tailoring, cover letters and the assistant, send relevant parts of your CV and job text to the provider too
          (see “Third-party services”).
        </li>
        <li>
          <span class="font-medium text-foreground">API keys.</span> We store only a SHA-256 hash of your personal API
          key. The key is shown once, at creation, and cannot be recovered.
        </li>
        <li>
          <span class="font-medium text-foreground">Technical data.</span> Request logs (IP address, user agent,
          timestamps) and, where you allow it, product-analytics cookies (see “Cookies”). We do not sell this data or
          build advertising profiles.
        </li>
      </ul>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">How we use it</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        We use your data to run the service: sign you in, keep your saved and tracked jobs, match jobs to your CV, send
        your digests, and keep the platform secure and working. We never sell the personal data you give us or use it
        for third-party advertising. Work contacts of people who recruit come from another company. We pass those on for
        a fee (see “Recruiter contacts”).
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Cookies</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Signing in sets one <code class="font-mono text-foreground">HttpOnly</code>,
        <code class="font-mono text-foreground">SameSite=Lax</code> session cookie with a signed token. It keeps you
        logged in, and JavaScript cannot read it. It is strictly necessary, so it is always set and needs no consent.
        Logging out clears it.
      </p>
      <p class="text-sm leading-relaxed text-muted-foreground">
        For product analytics we use Google Analytics and PostHog. Both set their own non-essential cookies, and PostHog
        may record a session replay with all inputs masked. If you visit from the EU, EEA or UK, they load only after
        you accept them in the cookie banner. If you reject, nothing loads. You can change your choice any time under
        “Cookie settings” in the footer.
      </p>
      <p class="text-sm leading-relaxed text-muted-foreground">
        If your browser's time zone is outside the EU, EEA and UK, Google Analytics also tells Google Ads when a visit
        from one of our ads ends in a sign-up or a purchase. This shows which ads are worth paying for. For a time zone
        inside the EU, EEA or UK this measurement stays off. We do not use remarketing or ad personalisation.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Job listings</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        We aggregate jobs from public company career boards and other public sources, then normalise and deduplicate
        them. We do not own this content. A role closes in our catalogue once it disappears from its original source.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Applying on freehire</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Some employers publish vacancies directly on freehire and take applications here. When you apply, we email that
        employer your chosen CV, your answers to their questions, your note and your email address, so they can reply.
        Nothing is sent until you press Send, and only that vacancy's employer receives it. We record the application so
        you cannot send it twice and it shows in your tracking. We also remember your answers to prefill your next
        application, and delete them on request (see Your rights below).
      </p>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Background auto-apply (paid plans) is different. Once you start it, AI tailors your CV to the job and drafts
        answers to open questions from your profile, and we submit the employer's form for you. If no question needs
        your own answer, it is sent without you seeing that CV or those answers first. You can require your approval for
        every application. Applications started by a connected AI agent always wait for your approval. The employer
        receives your CV, contact details and answers.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Recruiter contacts</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Members on a paid plan can ask who recruits for a job's company. We show up to three people whose job title says
        they recruit there, with name, title and work email. A business-contact data provider compiles these from public
        sources such as company websites. We do this in our legitimate interest in helping candidates reach the person
        hiring. We ask members to write personally, not to mass-mail.
      </p>
      <p class="text-sm leading-relaxed text-muted-foreground">
        We also sell a
        <a href={resolve('/recruiters/leads')} class="font-medium text-foreground underline-offset-4 hover:underline">
          weekly list to recruiting agencies
        </a>: US companies that are hiring and, where we find one, the name, title and work email of a person who
        recruits there, from the same provider. We do this in our legitimate interest, and the agencies', in reaching
        companies that may need hiring help. Every agency first accepts our rules: contact that person only about their
        work, say where the address came from, and stop when asked. The agency is responsible for how it uses the
        contact.
      </p>
      <p class="text-sm leading-relaxed text-muted-foreground">
        We keep a job's contacts for 30 days so other members see the same answer. We also record each time an address
        is shown, and to which member, for 12 months, to answer requests about it. We keep a copy of each list we send,
        with the receiving agency's name, while the agency may still use it, so we can pass on removal requests.
      </p>
      <p class="text-sm leading-relaxed text-muted-foreground">
        If you are one of these people, write to
        <a href="mailto:{contactEmail}" class="font-medium text-foreground underline-offset-4 hover:underline">
          {contactEmail}
        </a>
        to ask where your address came from or to have it removed. A removed address is never shown or sent again, even
        from contacts already found. We tell every agency that received it to stop using it.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Third-party services</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">We use these processors to run freehire:</p>
      <ul class="flex flex-col gap-2 text-sm leading-relaxed text-muted-foreground">
        <li>
          <span class="font-medium text-foreground">A language-model provider.</span>
          It reads your CV when you upload it, CV and job text when you use an AI feature, and audio you record for
          dictation or voice mode. If you connected Gmail, it also reads mail as described under “Gmail and Google
          Calendar”. It processes the text to answer that one request and is contractually barred from training on it.
        </li>
        <li>
          <span class="font-medium text-foreground">TypeSafe (Jev).</span>
          It answers narrow multiple-choice questions for us. It sorts hiring mail in your inbox that our rules could
          not place, receiving the sender, subject, first 4,000 characters of the body and the company names of your
          tracked applications. For Autofill in the extension, it receives your profile fields, including name, email,
          phone and screening answers. For auto-apply, it receives facts from your experience. It processes all this in
          the United States. Under its published terms, it does not train or fine-tune its models on our requests.
        </li>
        <li>
          <span class="font-medium text-foreground">Browser Use.</span>
          It runs the browser that background auto-apply uses. It receives your CV, contact details and answers, and, if
          you connected Gmail, the security code Greenhouse emails you.
        </li>
        <li>
          <span class="font-medium text-foreground">Stripe, Apple and RevenueCat.</span>
          They process payments. We never see your card number.
        </li>
        <li>
          <span class="font-medium text-foreground">Hetzner, Cloudflare and Amazon Web Services.</span>
          Hetzner hosts our servers and stores CV files, traffic to freehire.me passes through Cloudflare, and Amazon
          sends our email.
        </li>
        <li>
          <span class="font-medium text-foreground">Telegram and Expo.</span>
          They deliver the notifications you turn on.
        </li>
        <li>
          <span class="font-medium text-foreground">Product analytics (Google Analytics, PostHog).</span>
          These measure aggregate usage to improve the product. They load only with your consent where required (see
          “Cookies”). PostHog runs on its EU instance.
        </li>
        <li>
          <span class="font-medium text-foreground">OAuth providers (Google, GitHub, LinkedIn, Apple).</span>
          They verify your identity and email, only if you sign in with them.
        </li>
        <li>
          <span class="font-medium text-foreground">ChatGPT Actions.</span>
          If you connect freehire to a custom GPT, ChatGPT sends your search and tracking requests to our API with your
          API key. OpenAI's privacy policy also governs your use of ChatGPT.
        </li>
      </ul>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Browser extension</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        The freehire Chrome extension adds a job-application agent in a side panel next to any page. Before you sign in,
        it only records that the panel was opened.
      </p>
      <ul class="flex flex-col gap-3 text-sm leading-relaxed text-muted-foreground">
        <li>
          <span class="font-medium text-foreground">Session token.</span> Signing in stores your freehire session token
          in <code class="font-mono text-foreground">chrome.storage.local</code>, scoped to your browser profile,
          alongside the random analytics id described below and a reference to your current conversation and its page.
        </li>
        <li>
          <span class="font-medium text-foreground">Page content.</span> While the panel is open, and only to do what
          you asked, it can read the page's URL, title and visible text (up to 5,000 characters), or the fields of a
          job-application form you asked it to fill. The extension sends this only to freehire.me. To answer you, we
          pass it to our language-model provider and, for Autofill, to TypeSafe. It stays in that conversation's
          transcript, which you can read and delete from your account. The panel always names a read. Browser-internal
          pages, other extensions' pages and local files are never read.
        </li>
        <li>
          <span class="font-medium text-foreground">Profile data for Autofill.</span> Autofill sends the relevant fields
          from your freehire profile (name, email, phone, CV fields) to the page. You review and submit the form
          yourself.
        </li>
        <li>
          <span class="font-medium text-foreground">Usage analytics.</span> The extension sends anonymous events to
          Google Analytics: panel opened, sign-in, chat message sent, Autofill run, answers saved, job marked as
          applied, plan limit reached, upgrade link clicked. Some add a detail, such as the feature name or a count.
          They carry a random id minted for this browser profile, not your freehire account. No event includes a page
          address, page content, message or profile field.
        </li>
      </ul>
      <p class="text-sm leading-relaxed text-muted-foreground">
        We do not sell this data or use it for anything unrelated to running the extension's job-application agent, in
        line with the Chrome Web Store's limited-use requirements.
      </p>
    </section>

    <GoogleDataSection />

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">CV link tracking</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Link tracking is off for every CV unless you switch it on, one CV at a time.
      </p>
      <p class="text-sm leading-relaxed text-muted-foreground">
        When it is on, links in that CV's PDF point at freehire and forward to the real destination. Following one
        records the time, browser and operating system family, device type, and the host of the page the visitor came
        from, not its full address. It also records a keyed hash of the visitor's IP address and browser identity, to
        tell repeat visits from separate people. We do not store the IP address itself, and the hash is keyed with a
        secret so it cannot be turned back into an address.
      </p>
      <p class="text-sm leading-relaxed text-muted-foreground">
        We delete these records after 180 days, and immediately if you delete the CV. Your own clicks are marked as
        yours and left out of the counts. A recorded open means the link was fetched. Company mail systems follow links
        automatically, so it does not prove a person read your CV.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Interview buddies</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        If you join interview buddies, other members see your anonymous card, the companies and job titles you apply to,
        and when you move to the interview or offer stage. This includes applications made before you joined. They never
        see your name or employer. You can hide any application. We store buddy messages so you can read them in your
        account. Moderators can read a conversation only when someone reports it. Deleting your account deletes your
        buddy membership, conversations, messages, blocks and hidden application marks.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Email engagement</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Links in our announcements and saved-search digests can pass through a redirect, so we can tell whether a letter
        was delivered and a link in it clicked. We use this to judge which letters are useful and when to send them. We
        do not use tracking images to see whether a letter was opened. Account, security and application mail is not
        tracked this way.
      </p>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Each event records the campaign, event type and time against a message identifier, without your address or
        account. We keep it for 90 days, after which only daily totals remain. Amazon Web Services processes these
        events as our email provider. The unsubscribe link in any of these letters stops them.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Retention</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        We keep account and activity data while your account exists. When you delete your account, we delete or
        anonymise your personal data, except where the law requires us to keep it. We keep request logs for a limited
        period for security and debugging.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Your rights</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        You can access, correct, export or delete your personal data at any time, mostly in your account settings, or by
        contacting us. You can also revoke API keys and unlink sign-in providers. In the EU/EEA or UK you have GDPR
        rights, including the right to lodge a complaint with a supervisory authority.
      </p>
    </section>

    <section class="flex flex-col gap-3">
      <h2 class="text-xl font-semibold tracking-tight">Contact</h2>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Questions or requests about your data? Reach us at
        <a href="mailto:{contactEmail}" class="font-medium text-foreground underline-offset-4 hover:underline">
          {contactEmail}
        </a>, on
        <a href={telegramUrl} class="font-medium text-foreground underline-offset-4 hover:underline">Telegram</a>, or
        via <a href={repoUrl} class="font-medium text-foreground underline-offset-4 hover:underline">GitHub</a>.
        freehire is open source, and the
        <a href={repoUrl} class="font-medium text-foreground underline-offset-4 hover:underline">source code</a> shows
        how we handle data.
      </p>
    </section>
  </div>
</div>
