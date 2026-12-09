# Standard questions: answered from a fact, or parked

Part of [`../AGENT-REFERENCE.md`](../AGENT-REFERENCE.md). `resolveStandard` (`standard.go`)
runs first for every required field and returns exactly one of three things: answered from a
fact, a park reason (the question must not fall through to the answer bank or the drafter),
or nothing (the label is none of its categories, and the ordinary sources apply). One source
file per category; every rule below has a table test on the real label shapes.

Preview and submit go through the same `Resolve` with the same `Facts` (`PreviewAnswers`,
`preview_client.go`), so what the candidate approves is what the submit pass resolves.

## Demographic disclosures

Gender, race/ethnicity, veteran, disability, sexual orientation, transgender, national
origin, religion: the form's ONE offered decline option is taken — the whole folded label
("Decline To Self Identify", "I don't wish to answer", "Prefer not to say", "Would rather not
say"). **This is the one standard answer taken with no candidate fact at all**: the candidate
approved the policy, not each form, and the decline asserts nothing about them. A UK group
list entry that merely ENDS in a decline ("White - Prefer not to say") still names a racial
group, and is NOT taken: chosen with no ethnicity fact it would assert that group. No
decline offered, or two worded differently, parks. A demographic VALUE is never picked.

A bare "Decline" is NOT on the list: every one in the captured forms is an ATTESTATION's
refusal ("Affirm | Decline"), and an attestation whose EEO boilerplate names every category
is not a demographic question at all (`notAQuestionTerms`: "does not discriminate", "equal
opportunity", "on the basis of") — taking its "Decline" would refuse the whole application.

## Work authorization and sponsorship

Only from the candidate's own stated facts:

- "Do you NEED sponsorship / a visa / a work permit?" ← `visa_sponsorship_needed`, onto a
  plain Yes/No pair or onto a pair of sponsorship STATEMENTS (the negated one is "No": "I
  require employer sponsorship" / "…and do not require sponsorship"). A requirement verb must
  be present: "Do you HAVE a valid work permit?" is an authorization question, and the
  sponsorship answer copied onto it comes out inverted. A statement that ALSO asserts the
  right to work ("I am legally authorized to work in Canada and do not require sponsorship")
  is chosen only when `authorized_countries` covers the posting's country on its own: the
  sponsorship fact does not establish that authorization.
- "Are you authorized to work in [country]?" ← `authorized_countries` against the posting's
  own `jobs.countries` (`Facts.JobCountries`, carried on `autoapply.Claimed`): Yes when a
  posting country is on the list, No when none is. An empty posting country parks — a country
  named only in the question's words is NOT parsed (the location dictionary resolves location
  lines, not sentences).

Either fact missing parks. On a free-text work-authorization question only the sponsorship
label rule applies (the candidate's own yes/no); anything else parks, or `authorized_countries`
("US, BR") would land in the text box as is. The model is never shown these (`draftable`),
and the bank cannot remap them (`bankedChoice`): `workAuthTerms` carries the British
"authoris" and "work permit" that `sensitiveTerms` missed and the model was drafting.

## English level

From the CV's own English entry (`english_level`, `candidateprofile.englishLevel`) onto the
ONE offered option of the SAME rank — never the nearest (`englishLevelRanks`: A1..C2 ↔
beginner..native). A CEFR code on the option outranks the word beside it ("Limited [A2]"),
since one form's "Basic" is B1 and another's A1; a multiword level is read whole, so "Upper
Intermediate" is B2 and not the B1 "intermediate" alone would make it. "Do you speak English?"
is a yes/no, not a level, and is left alone; a compound ask ("…in both English and Japanese")
parks, as does a free-text level question (selects only).

## "How did you hear about us?"

A select takes the form's GENERIC job-board option ("Job board", "Job portal"), else "Other",
else the employer's own website/careers-page option, each only as the sole match; free text
answers "Job board". A NAMED board (Indeed, LinkedIn) is not picked: the candidate came
through freehire, and "Indeed" would say they saw it there. No fitting option parks — the
model does not invent a story.

## On-site / hybrid and relocation

From the job-search profile's explicit preferences: `work_modes` from `location_preferences`,
a closed list `remote | hybrid | onsite`; and `willing_to_relocate` from the screening
answers, with an OPEN `relocation` preference stating "yes" only when the screening answer is
unstated (a closed flag is not a refusal).

The accepted modes being a closed list, a mode NOT on it is declined ("No") whatever the
schedule or the place — except an office ask a hybrid-accepting candidate could satisfy
either way ("2 days from the office" may be the very hybrid they accept): that parks.

A "Yes" is withheld when the question asks more than the mode: a schedule ("3 days a week"),
a named place or the employer (`hasProperNoun`, "on-site in Fort Worth, Texas" — a capitalised
word that is not sentence-initial), or relocation / commuting / travel beside it ("willing to
relocate or commute": even the refusal parks, since "No" would refuse the relocation). A
relocation question about ASSISTANCE, status or need ("Do you require relocation assistance?")
is not answered from willingness: Yes would claim the candidate is asking the employer to
fund a move. No preference stated parks. `hasProperNoun` is a heuristic that may park a plain
question which happens to capitalise a word — the safe direction.

## A question spanning two categories parks

"Are you willing to work on-site AND legally authorized to work in this country?" — the mode
rule would answer Yes from `work_modes` alone, and the conflicting authorization fact would
never be consulted. When a label matches two standard categories no single resolver
establishes the whole answer, so it parks before any of them runs.

## "How did you hear" free text

The fixed "Job board" is written into a `text`/`textarea` field only. An optionless *select*
is not free text (a parser can keep a select whose only option was an empty-valued
placeholder), and it parks rather than have a value typed where no offered option has it.
