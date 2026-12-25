## 1. Recognizer

- [x] 1.1 Add the `careers.telekom.com` case to `recognizeCustomCareerHost` with the
      live-verification facts in the doc comment (2026-12-03: `job_source: "eightfold"`,
      tenant domain spelled in apply URLs, careers-host edge 403s every `/api` path,
      growthhub answers list + both detail generations).
- [x] 1.2 Gate on the posting path (`telekomJobPath`: `/en|de/jobs/<slug>-<10+ digit id>`),
      declining listing, landing and foreign-locale pages.
- [x] 1.3 Positive test cases: the submitted posting link resolves to
      `(eightfold, telekom-growthhub.eightfold.ai/telekom-growthhub.com)`; the German-locale
      spelling of the same posting resolves to the same board and canonical.
- [x] 1.4 Negative test cases: the listing `/en/jobs`, a query-parametered listing link, a
      foreign locale, a posting path without a numeric id, and the corporate
      `www.telekom.com` host are all declined.
- [x] 1.5 The tenant's vendor-host link resolves to the same board (no duplicate board).

## 1b. Link import

- [x] 1b.1 Board coverage matches a 10+ digit id at the END of a slug segment
      (`<slug>-563465375027473`), so an imported careers.telekom.com link finds and hydrates
      its posting; a short slug suffix is not taken as an id.

## 2. Adapter

- [x] 2.1 No adapter change: the board string is the `"<host>/<domain>"` form
      `parseEightfoldBoard` already requires, and the tenant answers on the newer pcsx
      generation whose auto-detection `listPositions` handles. The adapter test suite
      already covers pcsx tenants.

## 3. Validation

- [x] 3.1 `go test ./internal/ingest/atsboard/...` green.
- [x] 3.2 `go vet` and `gofmt -w` clean.
- [x] 3.3 Live checks against the tenant: pcsx search pages 1–2 (twice), pcsx
      position_details, legacy v2 detail, listing URL 200; `domain=growthhub.telekom.com`
      (wrong key) 404.
