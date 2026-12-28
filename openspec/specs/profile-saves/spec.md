# profile-saves Specification

## Purpose
How the web app saves what people type about themselves, while their other tabs, a CV upload
and the assistant write the same record.

## Requirements
### Requirement: A save from the web app carries only what the person changed

The same profile can be open in several tabs, and a CV upload or the assistant writes it too.
The contact block, the CV summary, the education lists, the screening answers, the roles, levels
and skills, the posting languages, the followed titles and the place preferences SHALL be saved
as the person's own change to what the server holds at that moment. A field they did not touch
SHALL keep its stored value, and so SHALL an entry of a list they neither added nor removed. An
entry changed in two tabs SHALL stay in both versions, for the person to choose from. Undo and
Retry SHALL follow the same rule.

A choice on the place card can hide a question, and the answer to it is then not stored. While
the card is open it SHALL remember the last answer it knew, and a choice that asks the question
again SHALL be saved with that answer. An empty reach that another tab has hidden is the one
exception: that tab may have named a place first, so it counts as never asked (see
`search-profile-location`). An answer given to a question that a choice made in another tab has
hidden SHALL NOT be stored, and the card SHALL show that choice.

When the stored record cannot be read, nothing SHALL be saved and the card SHALL say so.

The record is read right before it is written, in a request of its own. A change stored between
the two is not seen and can be replaced: only a conditional write on the server would close that
gap.

#### Scenario: An older tab saves after a newer one

- **WHEN** a person saves a phone number in one tab, and then their name in a tab opened before
  that
- **THEN** both are stored

#### Scenario: An older tab edits a list of the last CV

- **WHEN** a person uploads a new CV in one tab, and then edits the education list in a tab that
  still shows the one from the last CV
- **THEN** the entries the new CV added are kept

#### Scenario: A field is cleared while a new CV is read

- **WHEN** a person uploads a CV and clears their headline before it has been read
- **THEN** the headline stays empty, whatever the new CV says

#### Scenario: Two tabs answer screening questions

- **WHEN** a person states their notice period in one tab, and then picks an answer in a tab
  opened before that
- **THEN** both answers are stored

#### Scenario: Two tabs add to one list

- **WHEN** a person adds a language in one tab, and then another in a tab opened before that
- **THEN** the list holds both

#### Scenario: A choice hides a question answered in another tab

- **WHEN** a person accepts remote work from Portugal in one tab, and then on-site work alone in a
  tab opened before that, where the card stops asking how far remote work may be
- **THEN** both formats are accepted, and remote work is still bounded to Portugal

#### Scenario: A choice asks a question that another tab has hidden

- **WHEN** two tabs show a search bounded to Portugal with no work format picked, and a person
  accepts on-site work in one of them, returns to the other and accepts remote work there
- **THEN** both formats are accepted, and remote work is still bounded to Portugal

#### Scenario: The timezone is saved below the place card

- **WHEN** a person picks Europe with no work format, accepts on-site work, changes the timezone in
  the same section, and drops on-site work again
- **THEN** the card was open all along, and the search is bounded to Europe as before

### Requirement: A failed save keeps what was typed

While a change is not saved, the card SHALL go on showing it. Retry SHALL save that change, and
SHALL keep what was saved elsewhere since in every field the change does not touch. What the card
shows SHALL be what is stored after the next save, even if the failed one had been stored and only
its answer was lost.

A failed change is sent again by Retry. A card of typed fields also sends it with its next save and
when the person leaves it, and the place card with its next save. A Yes to the privacy consent is a
permission, so when it is sent again it SHALL give way if the stored answer is no longer the one it
was given over. A No SHALL replace whatever is stored.

A Yes given over a No, stored with its answer lost and then refused in another tab, looks the same
as one that never arrived, and is sent again. Only a version kept by the server would tell them
apart.

#### Scenario: The save fails

- **WHEN** a save fails after a person typed their name, another tab then saves a phone number,
  and the person presses Retry
- **THEN** the name was on screen all along, and both the name and the phone are stored

#### Scenario: The person takes back a change whose save failed

- **WHEN** a save fails after a person changed their name, and they type the old name again
- **THEN** the old name is saved, and Retry no longer offers the new one

#### Scenario: A consent that was not saved is refused in another tab

- **WHEN** the privacy consent is not answered yet, saving a Yes to it fails, and the person answers
  No in another tab and then leaves the first one
- **THEN** No is stored

### Requirement: An open tab follows what is saved elsewhere

The profile section SHALL read the profile, the contacts and the screening answers again when it
opens with copies held from before, and when the person returns to its tab. A card SHALL then
show what is stored, except for a change of its own that is not saved yet, and for a place being
typed while the stored one is still the same. A card of typed fields waits for such a change with
all its fields.

#### Scenario: Coming back to a tab

- **WHEN** a person changes a level and a phone number in another tab, and returns to one opened
  before that
- **THEN** it shows both without a reload

#### Scenario: Coming back to a half-typed place

- **WHEN** a person types part of a city, accepts remote work in another tab, and returns
- **THEN** the card shows remote work as accepted, and the typed text is still in its field

#### Scenario: Another place is saved while one is being typed

- **WHEN** a person types a city in full, saves another place in another tab, and returns
- **THEN** the field shows the place that was saved, and leaving it changes nothing
