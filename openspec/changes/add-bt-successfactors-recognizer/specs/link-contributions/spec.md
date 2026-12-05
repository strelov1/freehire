## ADDED Requirements

### Requirement: Recognize a BT Group jobs.bt.com posting link

The system SHALL recognize a posting link on `jobs.bt.com` — matched on the EXACT host —
shaped `/[tenant]/job/<slug>/<posting id>` with an optional brand-tenant segment (one of
the group's brands, e.g. `BT`, `BTGroup`, `EE`, `Openreach`, or absent), a free-form slug,
and a numeric posting id last, optionally suffixed with a locale (`-en_GB`), as a
`successfactors` board whose id is `jobs.bt.com` with canonical
`https://jobs.bt.com`: the careers host itself, the form the successfactors ingest adapter
addresses boards by (its listing is `https://jobs.bt.com/job_sitemap.xml` and its details
are the posting pages' schema.org JobPosting microdata). The site is a custom-domain SAP
SuccessFactors recruiting-marketing hub serving the group's brands, so every posting link
on the host SHALL map to that one board. Non-posting pages on the host (the `/search-jobs`
listing, the bare host, paths without a numeric posting id) SHALL be declined, and the
mapping covers no other host (lookalike hosts included).

#### Scenario: The submitted posting link is recognized

- **WHEN** a user submits `https://jobs.bt.com/BT/job/AI-Architect-Principal/64390-en_GB`
- **THEN** it derives source `successfactors`, board `jobs.bt.com`, canonical
  `https://jobs.bt.com`

#### Scenario: The tenant-less sitemap spelling maps to the same board

- **WHEN** a user submits
  `https://jobs.bt.com/job/Register-Your-Interest-Grads-&-Apprenticeships-2027/1370472257/`
- **THEN** it derives the same source, board, and canonical as the brand-tenant link

#### Scenario: A posting of another group brand maps to the same board

- **WHEN** a user submits
  `https://jobs.bt.com/Openreach/job/Birmingham-Solution-Architect-Robotics-B4-6GA/1371598957/`
- **THEN** it derives the same source, board, and canonical — one hub serves all brands

#### Scenario: The listing page is declined

- **WHEN** a user submits `https://jobs.bt.com/search-jobs`
- **THEN** nothing is derived and the link falls to manual review

#### Scenario: The bare host is declined

- **WHEN** a user submits `https://jobs.bt.com/`
- **THEN** nothing is derived and the link falls to manual review

#### Scenario: A posting path without a numeric id is declined

- **WHEN** a user submits `https://jobs.bt.com/BT/job/some-role/`
- **THEN** nothing is derived and the link falls to manual review

#### Scenario: The job directory segment alone is declined

- **WHEN** a user submits `https://jobs.bt.com/BT/job/`
- **THEN** nothing is derived and the link falls to manual review

#### Scenario: A lookalike host is not recognized

- **WHEN** a user submits
  `https://jobs.bt.com.evil.example/BT/job/AI-Architect-Principal/64390-en_GB`
- **THEN** nothing is derived — the mapping covers exactly `jobs.bt.com` — and the link
  falls to manual review
