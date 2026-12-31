# The screening answer bank

## Scope
`internal/candidate/answerbank` — what the candidate answers to employers' screening
questions, accumulating across applications.

## Always true
- **The bank is a store, not a cache.** It accumulates; only its owner removes anything.
  No reconciler prunes it, no import replaces it — same rule as
  [the experience bank](../experience/AGENTS.md), and a sweeper here would silently discard
  answers the candidate expects to still hold.
- **Provenance is derived from the ENTRY POINT, never from the request body.** A caller
  naming itself is not evidence of who it is. Only `candidate` may be sent to an employer;
  anything unrecognised fails closed and is not sendable.
- **`List` shows everything, `Sendable` filters.** The management surface must show an
  agent's suggestion so the candidate can confirm it; the application path must not send
  one. Two methods, so the difference cannot be forgotten at a call site.
- **Keyed by topic, not by wording** (`internal/dict/answertopic`). Keying on wording is
  what fills a bank with near-duplicates and asks the same question once per employer.
- **Some answers are keyed by posting** (`SaveForPosting`): an answer that depends on the job
  (right to work in its country; a choice about salary or city, which asks whether theirs fits this
  posting), and a standard question (relocation, on-site, demographics, English
  level, "how did you hear"), never read from the general bank for a required field. Such an
  answer serves that one form (`atsapply.AnsweredPerPosting`). Deleting one from anywhere but the
  person's own chat holds the live application for them (`deleteBankedAnswer`: the MCP tool and
  `DELETE /me/answer-bank`).
- **It does not replace `screening_answers`.** Those six facts are typed because the product
  compares and validates them; this takes the open-ended remainder. See migration 0155.
