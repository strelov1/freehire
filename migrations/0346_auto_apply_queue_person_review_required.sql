-- Whether this attempt waits for the candidate's own approval in the browser, whatever
-- users.auto_apply_confirm_each says. Set when a connected agent (the MCP server, or an API
-- key driving the assistant) starts or retries the attempt: an agent may prepare an
-- application, but only the person, shown the tailored CV, the answers and the employer,
-- may let it be sent. Off for attempts the person starts from the website.

ALTER TABLE public.auto_apply_queue ADD COLUMN IF NOT EXISTS person_review_required boolean NOT NULL DEFAULT false;

-- How many times an agent's retry has taken back the person's approval. Each such retry starts
-- a new review, so the ready-for-review notification is keyed by it and the person hears again.
ALTER TABLE public.auto_apply_queue ADD COLUMN IF NOT EXISTS review_cycle bigint NOT NULL DEFAULT 0;
