# Ashby

## A hosted site that is off

The posting API keeps listing jobs after an employer turns its Ashby-hosted
career site off, and their `jobs.ashbyhq.com` links then answer 404, application
form included. Verified live in December 2026 on PostHog: the API listed 6 jobs,
`jobs.ashbyhq.com/PostHog` and every posting page answered 404, and all 6 were
open on posthog.com/careers.

Ashby's embed GraphQL names where such jobs went:
`organizationFromHostedJobsPageName` returns `customJobsPageUrl`
(`https://posthog.com/careers` for PostHog; null for Ramp and Notion, whose
hosted sites answer 200). The organisation itself is null for a board that no
longer exists. The board name matches case-insensitively. `ashby_jid=<id>` is
the parameter Ashby's embed opens a posting by; on PostHog the link answers 200
on its careers page, which lists every job.

So the adapter keeps every posting and only moves its link. For a listing whose
every link is on the board's own hosted pages, it looks the page up first (a
small JSON answer) and fetches the hosted root (100-400 KB of HTML) only when a
page is set. A 404 without a challenge marker sends each posting to
`<customJobsPageUrl>?ashby_jid=<id>`. Any other answer keeps the API's links for
that run, and the first run that finds the hosted site back restores them.

The moved link is for display only. Auto-apply's cloud agent opens the posting
on `jobs.ashbyhq.com`, rebuilt from the posting id (`agentTargetURL` in
`internal/api/atsapply`): the employer's careers page is not the posting the
applicant approved.

A hosted-site 404 stays out of `kit.ErrBoardGone`: the API still lists the jobs,
so failing the crawl would stop new postings while the old ones kept their dead
links until the chronic pass closed them (60 days by default). A board with the
site off and no `customJobsPageUrl` keeps its dead links: hiding them needs a
close reason that reverses when the site returns, which an adapter cannot set.
