# wantapply-source Specification

## Purpose

Collect WantApply vacancies from its partner job feed, within the terms the feed sets.

## Requirements

### Requirement: Partner feed only

The `wantapply` source SHALL read `https://api.wantapply.com/api/v1/integrations/jobs` with the
key from `WANTAPPLY_API_KEY` in the `x-api-key` header, and SHALL NOT request WantApply's
websites. It SHALL be registered for crawling only when the key is set. The feed covers the global
and Cyprus sites, so no separate Cyprus source exists.

#### Scenario: No key

- **WHEN** `WANTAPPLY_API_KEY` is unset
- **THEN** the crawl registry omits `wantapply` and the taxonomy registry still classifies it as an aggregator

### Requirement: Complete feed or failure

A crawl SHALL succeed only after reading pages of schema version 1 up to a null `nextCursor`, with
job ids rising across the whole walk and every cursor equal to the last id of its page. Any other
answer, a missing `nextCursor`, a redirect, a failed request, an unusable job or a repeated posting SHALL fail the crawl without
returning a partial feed.

#### Scenario: A later page fails

- **WHEN** a later request fails after an earlier page was read
- **THEN** Fetch returns an error and no jobs

### Requirement: Published identity

A posting SHALL be identified by the slug of its `wantapplyUrl`, and Apply SHALL open that exact
URL without added parameters.

#### Scenario: A posting stored before the feed

- **WHEN** the feed lists `https://wantapply.com/backend-at-acme`
- **THEN** its `ExternalID` is `backend-at-acme`, the identity the site crawl stored it under

### Requirement: Summary instead of a description

The body SHALL be the feed's `summary` and salary text, escaped as plain text. A posting without a
summary SHALL carry a pointer to WantApply rather than an empty body, so that no stored full
description survives.

#### Scenario: No summary

- **WHEN** the feed answers `summary: null` for a stored posting
- **THEN** the stored description is replaced by the pointer and the posting stays visible

### Requirement: Removal and staleness

A posting absent from a complete refresh SHALL close in that run. When no refresh has succeeded for
30 minutes, the next run SHALL close every posting of the source even if it failed, so that nothing
is shown past the hour the feed allows. A posting the feed lists again SHALL reopen.
An unchanged feed SHALL NOT put the source on the quiet-board pause, which would outlast that limit.

#### Scenario: The feed is down

- **WHEN** crawls keep failing for an hour
- **THEN** the source's open postings are closed, and the next successful crawl reopens them

#### Scenario: The feed does not change

- **WHEN** consecutive crawls read the same postings
- **THEN** every scheduled run still refreshes them and none is closed
