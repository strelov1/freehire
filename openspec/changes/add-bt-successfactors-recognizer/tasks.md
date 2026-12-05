## 1. Recognizer

- [x] 1.1 Add the `jobs.bt.com` case to `recognizeCustomCareerHost` with the
      live-verification facts in the doc comment (2026-12-04: job_sitemap.xml lists the
      whole ~150-posting hub across BT/BTGroup/EE/Openreach; both posting-URL spellings
      return 200 with JobPosting microdata; asset id 44ea18da on rmkcdn.successfactors.com).
- [x] 1.2 Gate on the posting path (`btJobPath`:
      `/[tenant/]job/<slug>/<id>[-xx_XX]`), declining the `/search-jobs` listing, the bare
      host, and paths without a numeric posting id.
- [x] 1.3 Positive test cases: the submitted posting link resolves to
      `(successfactors, jobs.bt.com)`; the sitemap's tenant-less spelling and an
      Openreach-brand posting resolve to the same board and canonical.
- [x] 1.4 Negative test cases: the `/search-jobs` listing, the bare host, a posting path
      without a numeric id, the `/job/` directory segment alone, and a lookalike host are
      all declined.

## 2. Adapter

- [x] 2.1 No adapter change: the board string is the bare careers host
      `sources/successfactors.go` addresses boards by (it appends `/job_sitemap.xml`); the
      sitemap exists and the detail pages carry the JobPosting microdata its `detail`
      reader parses. `sfJobID` reads the numeric id from both spellings.

## 3. Validation

- [x] 3.1 `go test ./internal/ingest/atsboard/...` green.
- [x] 3.2 `go vet` and `gofmt -w` clean.
- [x] 3.3 Live checks against the board: job_sitemap.xml (full listing), posting pages in
      both spellings (`/BT/job/AI-Architect-Principal/64390-en_GB`,
      `/BT/job/Birmingham-AI-Architect-Principal-B4-6GA/1376892357/`) return 200 with
      JobPosting itemtype.
