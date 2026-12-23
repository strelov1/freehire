-- WantApply's partner feed states no application deadline. The site crawl it replaced did, and
-- UpsertJob keeps a stored deadline when the crawl brings none, so a posting the feed still lists
-- would close as expired on its old date and no later refresh could reopen it. On prod 2026-12-23
-- all 1,649 open wantapply postings held such a deadline, 1,510 of them within 30 days.
--
-- Closed rows are cleared too: one the feed lists again must be able to reopen. Nothing is queued
-- for search here, because the next refresh rewrites every listed posting.
UPDATE jobs
SET application_deadline = NULL
WHERE source = 'wantapply' AND application_deadline IS NOT NULL;
