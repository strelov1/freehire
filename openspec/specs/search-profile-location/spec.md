# search-profile-location Specification

## Purpose
Where the search profile says the user is and how they work, and the derived geography the profile read exposes. Split out of search-profiles.

## Requirements

### Requirement: Location & work-mode preferences

A profile SHALL be able to carry an optional `location_preferences` block recording both where the user **is** and where and how they **want** to work. The block is composed of the parts below — freely combinable and stored whole (as one value); every part and every field within it is optional, and a profile with no location preferences SHALL be represented by the block being absent (`null`). The block SHALL be:

- `work_modes`: a set of accepted work arrangements, each drawn from the controlled work-mode vocabulary (`enrich.WorkModeValues`: `remote`/`hybrid`/`onsite`), deduplicated.
- `remote`: the remote reach — `{ regions, countries }` — where `regions` is drawn from the controlled region vocabulary (`enrich.RegionValues`) and `countries` is a set of ISO 3166-1 alpha-2 codes; an empty reach means "worldwide". With no work mode accepted by name, any mode is accepted, and the reach bounds work of every mode.
- `base`: the user's current single location — `{ country, city }` — where `country` is an ISO 3166-1 alpha-2 code and `city` is free text. `base` is a **fact about the user**, not a preference: it states where they are, and is meaningful for every work arrangement. It MUST NOT be conditioned on which work modes the user accepts, and MUST NOT be dropped on save for a user who accepts only remote work — a remote worker's country still governs their right to work, their taxation, and their overlap with a team.
- `relocation`: willingness to move — `{ open, regions, countries, cities }` — where `open` is a boolean and the target `regions`/`countries`/`cities` are the acceptable destinations; `open` with empty targets means "anywhere".

On save the system SHALL validate and normalize the block: work modes and regions matched case-insensitively and rejected if outside their controlled vocabularies; countries lowercased and rejected if not a well-formed ISO 3166-1 alpha-2 shape (exactly two ASCII letters — shape, not assignment, so the full range of codes a user may pick is accepted); every code/token trimmed and deduplicated; cities trimmed, empty entries dropped, deduplicated, and capped. An invalid value SHALL reject the whole save (the profile is unchanged); nothing out-of-vocabulary is ever stored.

#### Scenario: Save a profile with combined location preferences
- **WHEN** an authenticated user saves a profile with `location_preferences` of `work_modes` `[remote, onsite]`, `remote.regions` `[latam]`, `base` `{country: br, city: "Florianópolis"}`, and `relocation` `{open: true, cities: ["Berlin"]}`
- **THEN** the system stores the block whole and a subsequent fetch returns exactly those preferences

#### Scenario: Location preferences are optional
- **WHEN** an authenticated user saves a profile with valid `specializations` and `skills` and no `location_preferences`
- **THEN** the system stores the profile with an absent (`null`) location block and the save succeeds

#### Scenario: Out-of-vocabulary work mode or region is rejected
- **WHEN** an authenticated user saves `location_preferences` whose `work_modes` or any `regions` entry is not in the controlled vocabulary
- **THEN** the system responds `400`, stores nothing, and leaves any existing profile unchanged

#### Scenario: Malformed country code is rejected
- **WHEN** an authenticated user saves `location_preferences` with a `countries` or `base.country` value that is not a two-letter code (e.g. an alpha-3 code like `usa`)
- **THEN** the system responds `400` and stores nothing

#### Scenario: Countries and cities are normalized
- **WHEN** an authenticated user saves `location_preferences` with country codes in mixed case and cities with surrounding whitespace or duplicates
- **THEN** the system stores country codes lowercased and deduplicated, and cities trimmed, non-empty, and deduplicated

#### Scenario: A remote-only user keeps their base location
- **WHEN** an authenticated user whose `work_modes` are `[remote]` alone saves `location_preferences` with `base` `{country: co, city: "Manizales"}`
- **THEN** the system stores that base and a subsequent fetch returns it — it is not dropped for want of an on-site or hybrid work mode

### Requirement: The profile asks where the user is, independently of how they work

The profile edit UI SHALL present the "where you're based" control to every signed-in
user, unconditionally — it MUST NOT be revealed or hidden by which work modes the user
has accepted, and a base entered by a user who accepts only remote work MUST reach the
save request rather than being discarded with the hidden sub-form.

Where the system has derived a location from the user's CV and the user has not yet
stated a base, the control SHALL be pre-filled with the derived value so the user
confirms a fact already on their CV rather than retyping it. The pre-fill is a default
for an unstated field only: it MUST NOT overwrite a base the user has already saved, and
the saved value is whatever the user submits.

#### Scenario: A remote-only user is asked where they are based

- **WHEN** a signed-in user opens the profile editor and accepts only remote work
- **THEN** the "where you're based" control is visible and editable, and saving stores the
  country and city entered

#### Scenario: The base control is pre-filled from the derived geography

- **WHEN** a signed-in user with no saved base, whose CV derives exactly one country, opens
  the profile editor
- **THEN** the base country control is pre-filled with the derived country, and saving
  without further edits stores it as their stated base

#### Scenario: A CV that names several countries offers no base

- **WHEN** a signed-in user with no saved base, whose CV derives two countries and one city,
  opens the profile editor
- **THEN** the control is empty, and no base is saved with their other answers

#### Scenario: A stated base is not overwritten by the derivation

- **WHEN** a signed-in user who has already saved a base, if only its country or its city, opens
  the profile editor and their CV derives a different place
- **THEN** the control shows what they saved and nothing of the derived place

#### Scenario: A place the editor has not shown is not saved

- **WHEN** a CV that names Germany is read after a signed-in user opened the editor, and they then
  accept remote work there
- **THEN** no base is saved with it, and the control then offers Germany

#### Scenario: A place taken out stays out while the editor is open

- **WHEN** a signed-in user whose CV names Germany takes the place out of the control, and then
  changes another answer without leaving the editor
- **THEN** the control stays empty, and no base is saved

### Requirement: The profile asks where the user would take work whatever they accept

The profile edit UI SHALL present the reach control when remote work is accepted and when
no work mode is picked, since no work mode means any. What it shows SHALL be what the
profile alert and "Apply my profile" search by. Dropping the last work mode SHALL NOT widen
the search: a user whose reach was never asked, because they accepted physical work only,
starts with the reach at their base country. Remote work tried and taken back does not count as
asking, and a place named in the reach and taken out again does. Saved preferences with physical
work only do not tell a reach that was never asked from an empty one. An editor SHALL take it as
never asked, unless it hid the empty reach itself.

#### Scenario: A country stated at sign-up survives a change of mind

- **WHEN** a user whose onboarding answer was Portugal, with no work mode, accepts on-site
  work in the profile editor and then drops it again
- **THEN** the reach control shows Portugal throughout the time no work mode is picked, and
  the saved preferences bound the search to Portugal again

#### Scenario: Dropping on-site work keeps the search at home

- **WHEN** a user with a base in Portugal who accepts only on-site work drops it
- **THEN** the reach is saved as Portugal, not as empty

#### Scenario: Remote work tried and taken back

- **WHEN** a user with a base in Portugal who accepts only on-site work accepts remote work, takes
  it back, and then drops on-site work
- **THEN** the reach is saved as Portugal

#### Scenario: A place named and hidden in another tab

- **WHEN** an editor shows a base in Portugal, no work mode and an empty reach, and the user names
  a reach and accepts on-site work in another tab, returns, and drops on-site work here
- **THEN** the reach is saved as Portugal, not as empty

#### Scenario: The last work modes are dropped in two tabs

- **WHEN** a user with a base in Portugal who accepts on-site and hybrid work drops one of them in
  one tab, and the other in a tab opened before that
- **THEN** the reach is saved as Portugal

#### Scenario: Remote work accepted in another tab keeps its own reach

- **WHEN** a user accepts remote work from anywhere in one tab, and then drops on-site work in a tab
  opened before that, where it was the only work mode
- **THEN** remote work is still accepted from anywhere

#### Scenario: Anywhere stays anywhere

- **WHEN** a user with no work mode and an empty reach accepts a work mode and drops it again
  without leaving the editor
- **THEN** the reach is still empty

#### Scenario: The onboarding answer "Anywhere" keeps where the user lives

- **WHEN** a user whose CV names Germany finishes onboarding with "Anywhere"
- **THEN** the saved preferences hold Germany as their base, with no work mode and an empty
  reach, so the search stays unbounded

### Requirement: The profile read exposes the derived geography read-only

`GET /api/v1/me/profile` SHALL include a read-only block carrying the geography derived
from the caller's CV, alongside the stated `location_preferences`. The block MUST be
distinguishable from the stated preferences rather than merged into them — one is what
the candidate asserted and the other is what was derived for them, and a consumer needs
to know which it is holding. The block SHALL be null when nothing is derived, and MUST
never be writable through this or any other profile endpoint.

#### Scenario: A caller with derived geography receives it

- **WHEN** an authenticated user whose CV derives a country requests their profile
- **THEN** the response carries the derived countries, regions, and cities in their own
  block, separate from `location_preferences`

#### Scenario: A caller with no derived geography receives null

- **WHEN** an authenticated user with no current structured résumé requests their profile
- **THEN** the derived-geography block is `null`

#### Scenario: The derived block is not writable

- **WHEN** an authenticated user sends a profile save containing a derived-geography block
- **THEN** the stored derived geography is unchanged — it is produced only by the CV
  derivation, never by a profile write
