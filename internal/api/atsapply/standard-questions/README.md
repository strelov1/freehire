# Standard questions: answered from a fact, or parked

Part of [`../AGENT-REFERENCE.md`](../AGENT-REFERENCE.md). `resolveStandard` (`standard.go`)
runs first for every required field and returns exactly one of three things: answered from a
fact, a park reason (the question must not fall through to the answer bank or the drafter),
or nothing (the label is none of its categories, and the ordinary sources apply). One source
file per category; every rule below has a table test on the real label shapes.

Preview and submit go through the same `Resolve` with the same `Facts` (`PreviewAnswers`,
`preview_client.go`), so what the candidate approves is what the submit pass resolves.

## What the candidate answers is kept for one posting

Every category below, every right-to-work wording, and a choice about salary or city ("does your
expectation fit our range", "are you based in London": `asksToFit`) is answered per posting
(`AnsweredPerPosting`): for a required one the general bank is not enough, so a plain save would
reach no form. The answer is saved under the posting (`answerbank.SaveForPosting`,
`answertopic.ForPosting`), is taken only as one of the offered choices verbatim (any text where the
field offers none), goes before the facts (`postingAnswer`), and is recalled for no other job.

A question that offers choices is put to the candidate with them (`optionsToPick`), standard or
not, and `answer_bank_save` refuses anything else for the application that asks it. A stored answer
that is none of the choices (a LinkedIn URL for "Do you have a profile?") does not answer it: the
next source is asked (`firstTaken`). A salary or city that is none of the choices stops there: an
answer the bank got from another posting must not say yes to this one's range or office.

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

Only from the candidate's own stated facts. `readWorkAuthQuestion` (`workauth_question.go`)
says what the label asks and `workAuthAnswer` (`standard_workauth.go`) answers it:

- "Are you authorized to work in [country]?", "Do you HAVE a valid work permit?" ←
  `authorized_countries`: Yes when one of the countries asked about is on the list ("in the US
  and Canada" takes both), No when none is.
- "Do you NEED sponsorship / a visa / a work permit?" ← `visa_sponsorship_needed`, as stated.
  A "No" is not carried to a country the list does not have when the question singles that
  country out, or asks about the visa itself ("Do you require a visa to work in the UK?"): a
  candidate who may work in the US and needs no visa did not say that about Britain. A "Yes" is
  not carried to one type of visa ("would you need an H1B or O1 visa?").
- "Are you authorized to work here WITHOUT sponsorship?" is the second question the other way
  round: who answers "No" there answers "Yes" here. "For any employer", "permanently",
  "unrestricted" and "full" ask the same. No when none of the countries is on the list, Yes when
  one is and no sponsorship is needed; on the list but in need of sponsorship parks.

**The countries asked about** (`countriesAsked`) are the posting's own (`Facts.JobCountries`,
carried on `autoapply.Claimed`). A question that names some of them is about those: a posting
in the US and Britain that asks about the US is answered for the US alone. A question that
names only other countries is about the ones it names. `location.CountriesNamedIn` reads a
country's own name, never a city or a state, and one in the employer's name ("for US Mobile
Inc") does not count. A region ("North America", "Europe") parks: only the European Union has a
list of its countries.

A pair of sponsorship STATEMENTS is read by what each one says about the need (`statedNeed`), not
by the Yes or No it begins with: "No — I will require sponsorship" answers "Are you authorized
without sponsorship?". The one picked must hold as a whole: one that also asserts the right to
work ("I am legally authorized to work in Canada and do not require sponsorship") needs a country
asked about on the list, whichever way it speaks of the need, and one that asserts a citizenship
or a permanent residence is never picked.

**A wrong answer here is a false statement to an employer, so a label that does not read plainly
parks.** Every word of the asking sentence must be on a short list (`workauth_words.go`), a
country, or the name of a place or an employer. Any other word is a second matter ("... and over
the age of 18", "... DoD environments", "... been denied a visa"). A label that asks two questions
parks as well, as does one where "Yes" would claim a citizenship or that no visa is held now, one
that asks for a "not", and one that says after its question mark how to answer on a visa ("Answer
Yes if you hold an EAD"): whether the candidate holds one is not stated.

A missing fact parks. On a free-text question only the stored sponsorship yes/no is typed, and
only where it is the answer as it stands (`sponsorshipAnswers`); anything else parks, or
`authorized_countries` ("US, BR") would land in the text box as is. An OPTIONAL question gets
that same yes/no by the same rule, or stays blank. The model is never shown these
(`draftable`), and the bank cannot remap them (`bankedChoice`), for every wording on the topic's
list (`answertopic.IsWorkAuthorization`). A wording missing there ("legally allowed to work",
"working rights" were, until 2026-12-26) is one the model answers: add it.

**What the facts do not settle, the candidate answers for that one application** (above). A
posting in one country asking a candidate who may work only in another and needs no sponsorship is
such a case: neither statement about sponsorship holds.

Citizenship and immigration standing ("Are you a US citizen?", "US person", a green card, OPT,
"your immigration status") are not on that list: no stated fact answers them, so the candidate
does, and the bank may recall that answer. The model is kept away by `sensitiveTerms`.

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
