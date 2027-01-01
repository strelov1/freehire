<!-- The Google data section of /privacy. The Google OAuth review reads it, so its wording follows the scopes
     the code asks for. -->
<section class="flex flex-col gap-3">
  <h2 class="text-xl font-semibold tracking-tight">Gmail and Google Calendar</h2>
  <p class="text-sm leading-relaxed text-muted-foreground">
    This applies only if you connect a Google account to the Inbox, your calendar or interview scheduling. It is off by
    default and separate from signing in with Google. You can disconnect at any time in your account settings, or revoke
    the grant in your
    <a
      href="https://myaccount.google.com/permissions"
      class="font-medium text-foreground underline-offset-4 hover:underline"
    >
      Google account permissions
    </a>.
  </p>
  <ul class="flex flex-col gap-3 text-sm leading-relaxed text-muted-foreground">
    <li>
      <span class="font-medium text-foreground">What we read</span> (<code class="font-mono text-foreground">
        gmail.readonly
      </code>). We do not read your whole mailbox. Each sync searches for messages from known applicant-tracking systems
      and job boards, or with common hiring phrases such as “next steps”, so some unrelated mail can match. When a
      message matches, we store its conversation, including your own replies (sender, recipients, subject, date, body),
      to run your application inbox and pipeline stages. To find those replies we list your sent messages and open only
      the ones in a hiring conversation. For background auto-apply we also read the security code that Greenhouse emails
      you and pass it to Browser Use. We send mail from your account only if you turn on interview scheduling (see
      below).
    </li>
    <li>
      <span class="font-medium text-foreground">Your calendar</span> (<code class="font-mono text-foreground">
        calendar.readonly
      </code>
      and <code class="font-mono text-foreground">calendar.events</code>). Google asks for both together. We read your
      calendar to show interviews next to your applications, and to check when you are busy, so recruiters and mentees
      see only free times. We write only events and Meet links for mentoring sessions and interviews booked through
      freehire, and remove them if cancelled.
    </li>
    <li>
      <span class="font-medium text-foreground">Interview scheduling</span> (<code class="font-mono text-foreground">
        gmail.send
      </code>). A limited pilot, off unless you turn it on. The agent replies from your address without asking you each
      time: it offers free times in the invitation's thread, sends up to two follow-ups, books the time the recruiter
      picks or proposes, and confirms it. It sends the message text to our language-model provider to do this. Turning
      it off stops this. The Google permission itself ends when you disconnect.
    </li>
    <li>
      <span class="font-medium text-foreground">Automated processing.</span> To match a message to an application and
      stage, we first try a fixed keyword vocabulary that runs only on our own servers. When it cannot decide, we send
      the sender, subject, first 4,000 characters of the body and the company names of your tracked applications to
      TypeSafe, and, if TypeSafe cannot answer, to our language-model provider. Message text also goes to that provider
      when you ask us to find an application's mail, draft a reply or ask the assistant about your inbox (see
      “Third-party services”). No human at freehire reads your mail unless you ask us to look at a specific message for
      support, or we are legally required to.
    </li>
    <li>
      <span class="font-medium text-foreground">Your Google token.</span> The refresh token that lets us sync is
      encrypted at rest with AES-256 and never shown to you or anyone else. Disconnecting revokes it with Google and
      deletes the messages synced from that account. Interviews already added to your applications stay with them.
    </li>
  </ul>
  <p class="text-sm leading-relaxed text-muted-foreground">
    freehire's use and transfer to any other app of information received from Google APIs will adhere to the
    <a
      href="https://developers.google.com/terms/api-services-user-data-policy"
      class="font-medium text-foreground underline-offset-4 hover:underline"
    >
      Google API Services User Data Policy
    </a>, including the Limited Use requirements. We do not sell this data, use it for advertising or to build
    advertising profiles, or use it to train or improve any generalised machine-learning model. We transfer it only to
    the processors named in this policy, only to provide the features you asked for.
  </p>
</section>
