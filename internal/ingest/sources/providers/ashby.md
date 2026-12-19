# Ashby

The posting API can keep returning jobs after an employer disables its public
career site. When every job in a nonempty listing links to the requested board
on `jobs.ashbyhq.com`, the adapter checks `https://jobs.ashbyhq.com/<board>`
once. A missing Ashby site tells us nothing about links on custom domains or
other boards, so those listings skip the check.

Only a hosted-site 404 without a challenge marker raises `kit.ErrBoardGone`.
This fails the crawl and prevents it from refreshing dead postings. Challenges,
timeouts and other statuses leave the API listing usable. Caller cancellation
stops the fetch.

The first 404 records evidence. Closing indexed jobs requires repeated failures,
a recently successful sibling board and `close-chronic-boards --apply-board-gone`.
A successful crawl resets the evidence and can reopen eligible jobs.
