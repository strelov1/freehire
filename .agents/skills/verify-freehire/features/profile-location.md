# Place: onboarding and the Location card

A new account describes the job it wants, answers "Where", and finds that answer on the
Location card of `/my/profile`, where it can be changed. Each change saves itself.

## Sub-features

- `where`: the onboarding panel offers Remote, the country it read, Anywhere and No preference.
- `reach`: with no work format picked, or with Remote, the card shows where the person would
  take work. With only On-site or Hybrid it asks about relocation instead.
- `base`: "Where you're based" suggests countries and cities. Typing saves nothing. A picked
  suggestion or a place typed in full is saved; any other text goes back to the saved place.

## How to get to it (user POV)

- Register at `/signin#register`; a new account lands on `/onboarding`.
- `/my/profile#account-location` for the card.

## Driving it with Playwright

Preconditions: baseline, with `VERIFY_LLM=stub` on `stack.sh up` or `verify.sh`.

- **Onboard.** Fill `getByLabel('Paste your CV, or describe the job you want')`, click button
  `Show jobs`, then the answer in `getByRole('group', { name: 'Where' })`, then button
  `Save and go to my feed`. The stub reads only the words in `llm-stub.py`.
- **Card.** Inside `#account-location`: formats, regions and picked countries are buttons with
  `aria-pressed`, the base is the first `combobox`, its suggestions are options inside
  `[role=listbox]`. The timezone block is in there too, with a heading of its own.
- **Proof.** On the running stack:
  `.agents/skills/verify-freehire/run-journey.sh .agents/skills/verify-freehire/journeys/profile-location.spec.ts`.
  The saved block is `location_preferences` of `GET /api/v1/me/profile`.

## Gotchas

- `goto` to a hash on the page already open does not reload it: use `page.reload()` for the
  second read.
- The base field searches 250 ms after the last key. Leaving it earlier still saves a place
  typed in full, once the search answers.
- Another profile tab and back opens the card anew. What it only remembered is gone then: an
  answer that the formats hide, a place taken out, a save that failed.
- At 375px the onboarding panel keeps the "Where" answers behind **Edit**.
- The alert made on sign-up is a saved search: `GET /api/v1/me/searches`.
- Two tabs of one Playwright context stay visible, so neither fires `visibilitychange` on its own:
  dispatch it on `document` for the tab the person comes back to.
