// Matching a form field's label to the profile key it asks for, and the label
// normalisation both the matcher and the form executor (form.ts) compare by.

import { countryLabel } from './labels';

/**
 * Canonical profile keys and the label synonyms that map to them. German ATS forms
 * (Personio, softgarden, SuccessFactors) use the German synonyms; LinkedIn asks for the
 * contact block in the reader's language, hence Spanish, Portuguese, French and Italian.
 * The English 'email' / 'e-mail' prefixes already open "E-Mail-Adresse" and "Email-Adresse"
 * (a hyphen ends the word), so email needs no German entry. Accents do not count in the
 * comparison: "teléfono" covers "telefono" too.
 */
const FIELD_SYNONYMS: Record<string, string[]> = {
  fullName: [
    'full name',
    'your name',
    'candidate name',
    'applicant name',
    'nombre completo',
    'nombre y apellido',
    'nombre y apellidos',
    'nombres y apellidos',
    'nome completo',
    'nome e sobrenome',
    'nome e apelido',
    'nome e cognome',
    'nom complet',
    'nom et prénom',
    'nom prénom',
    'prénom et nom',
  ],
  firstName: [
    'first name',
    'given name',
    'legal first name',
    'preferred first name',
    'vorname',
    'nombre de pila',
    'primer nombre',
    'primeiro nome',
  ],
  lastName: [
    'last name',
    'family name',
    'surname',
    'legal last name',
    'nachname',
    'familienname',
    'último nome',
    'nom de famille',
  ],
  email: [
    'email',
    'e-mail',
    'e-mail address',
    'email address',
    'correo electrónico',
    'dirección de correo',
    'dirección de correo electrónico',
    'dirección de email',
    'dirección de e-mail',
    'correio eletrónico',
    'endereço de email',
    'endereço de e-mail',
    'courriel',
    'adresse email',
    'adresse e-mail',
    'adresse mail',
    'adresse électronique',
    'indirizzo email',
    'indirizzo e-mail',
    'posta elettronica',
  ],
  phone: [
    'phone',
    'mobile',
    'telephone',
    'contact number',
    'cell',
    'telefon',
    'telefonnummer',
    'mobilnummer',
    'handynummer',
    'rufnummer',
    'mobil',
    'teléfono',
    'móvil',
    'celular',
    'número de teléfono',
    'número de celular',
    'número de móvil',
    'telefone',
    'telemóvel',
    'número de telefone',
    'número de telemóvel',
    'número do celular',
    'téléphone',
    'numéro de téléphone',
    'numéro de portable',
    'cellulare',
    'numero di telefono',
    'numero di cellulare',
  ],
  city: [
    'city',
    'town',
    'current location',
    'location (city)',
    'ort',
    'wohnort',
    'stadt',
    'ciudad de residencia',
    'ciudad actual',
    'lugar de residencia',
    'ubicación (ciudad)',
    'cidade de residência',
    'cidade atual',
    'localização (cidade)',
    'localidade (cidade)',
    'ville de résidence',
    'lieu de résidence',
    'lieu (ville)',
    'localisation (ville)',
    'città di residenza',
    'località (città)',
  ],
  state: ['state', 'province', 'region', 'bundesland'],
  country: ['country', 'land'],
  postalCode: ['postal code', 'zip', 'zip code', 'pincode', 'pin code', 'plz', 'postleitzahl'],
  linkedin: ['linkedin'],
  github: ['github'],
  portfolio: ['portfolio', 'website', 'personal site', 'webseite', 'homepage'],
  // The candidate's own screening answers (internal/screeninganswers), not a
  // boolean "are you authorized to work" question — that asks something the
  // profile does not carry an answer to, so it stays unmatched rather than
  // being fed a country list where a Yes/No answer belongs.
  authorizedCountries: [
    'which countries are you authorized to work in',
    'in which countries are you authorized to work',
    'in which countries are you legally authorized to work',
    'countries you are authorized to work in',
    'list the countries you are authorized to work in',
  ],
  visaSponsorshipNeeded: [
    'will you now or in the future require sponsorship',
    'do you now or will you in the future require sponsorship',
    'will you require sponsorship',
    'do you require visa sponsorship',
    'do you need visa sponsorship',
    'will you need visa sponsorship',
  ],
  desiredSalary: [
    'desired salary',
    'desired compensation',
    'expected salary',
    'salary expectation',
    'salary expectations',
    'what are your salary expectations',
    'compensation expectations',
    'what is your desired salary',
    'what is your expected salary',
    'what is your salary expectation',
    // LinkedIn Easy Apply asks in the employer's language.
    'cuál es tu expectativa salarial',
    'expectativa salarial',
    'pretensión salarial',
    'aspiración salarial',
    'qual é a sua pretensão salarial',
    'qual a sua pretensão salarial',
    'pretensão salarial',
    'gehaltsvorstellung',
    'gehaltsvorstellungen',
    'gehaltswunsch',
    'gewünschtes gehalt',
    'ihre gehaltsvorstellung',
  ],
  noticePeriod: [
    'notice period',
    'current notice period',
    'what is your notice period',
    'how much notice',
    'kündigungsfrist',
    'ihre kündigungsfrist',
    'wie ist ihre kündigungsfrist',
  ],
  willingToRelocate: [
    'are you willing to relocate',
    'would you be willing to relocate',
    'willing to relocate',
    'are you open to relocating',
    'open to relocation',
    'umzugsbereitschaft',
    'sind sie umzugsbereit',
    'sind sie bereit umzuziehen',
  ],
  age18OrOlder: [
    'are you at least 18 years',
    'are you 18 years of age or older',
    'are you over the age of 18',
    'are you 18 or older',
    'will you be 18 years of age',
  ],
};

/**
 * Words that ask for a contact detail only as the whole label: "Nombre" is the first name,
 * "Nombre empresa" is not.
 */
const WHOLE_LABELS: Record<string, string[]> = {
  firstName: ['nombre', 'nombres', 'nome', 'prénom', 'prénoms'],
  lastName: ['apellido', 'apellidos', 'sobrenome', 'cognome', 'nom'],
  email: ['correo', 'mail'],
  phone: ['número de contacto', 'número de contato', 'portable'],
  city: ['ciudad', 'cidade', 'ville', 'città'],
};

/** The words among them that name one half of a name beside a field for the other half, and
 *  the whole name in a form that has no such field. */
const LONE_NAMES = new Set(['nombre', 'nombres', 'nome', 'nom']);

/** The last name asked for in parts the profile does not tell apart: "Primer apellido", "Apellido
 *  materno". No value for it, but the name beside it is still only the first. */
const SURNAME = /\b(apellidos?|sobrenomes?|cognome)\b/;

/** Text with its accents dropped: labels come with and without them. */
function unaccented(text: string): string {
  return text.normalize('NFD').replace(/\p{M}/gu, '');
}

/** A table above as the matcher reads it: without accents, a longer synonym before its own start. */
const compared = (table: Record<string, string[]>) =>
  Object.entries(table).map(([key, list]) => ({
    key,
    synonyms: list.map(unaccented).toSorted((a, b) => b.length - a.length),
  }));
const SYNONYMS = compared(FIELD_SYNONYMS);
const WHOLE = compared(WHOLE_LABELS);

/**
 * The profile's authorized-countries field arrives as comma-joined ISO codes ("US, DE" —
 * screeninganswers.AutofillFields' wire format), but the question it answers is almost
 * always a checkbox group whose options are full country names ("United States"), matched
 * option-by-option against this value by `chosenOptions` below. Left as codes, the value
 * would never match any option and the group would silently stay unchecked.
 */
export function formatAuthorizedCountries(codes: string): string {
  if (!codes) return '';
  return codes
    .split(',')
    .map((c) => c.trim())
    .filter(Boolean)
    .map(countryLabel)
    .join(', ');
}

/**
 * Comparison form of a label: case-, whitespace- and required-marker-insensitive,
 * so "First Name *" and "first name" address the same control.
 */
export function normalizeLabel(label: string): string {
  return label.toLowerCase().replace(/\*/g, '').replace(/\s+/g, ' ').trim();
}

/**
 * Maps a control's label to a canonical profile key, or null when unknown.
 *
 * A synonym normally has to *open* the label, not merely appear in it. A real form asks
 * "Are you authorized to lawfully work for Roku in the country to which you are
 * applying?" — a substring match hands that Yes/No question the `country` key,
 * and the profile's country goes into a radio group. Anchoring at the front
 * still reads every label the live ATS forms produce, decorations and all
 * ("First Name (required) e85441b6"), because those trail the question rather
 * than lead it.
 *
 * The exception is a question behind a preamble ("Para contratação na modalidade Contractor
 * (PJ), informe: Qual a sua pretensão salarial?"): a long synonym may open a later clause.
 * Only the opening counts, so "explain how your salary expectations change" is not one.
 */
export function matchFieldKey(label: string): string | null {
  const text = plain(label);
  if (!text) return null;
  const opening = openingOf(text, SYNONYMS);
  if (opening) return ofAnother(opening) ? null : opening.key;
  const whole = WHOLE.find(({ synonyms }) => synonyms.includes(undecorated(text)));
  if (whole) return whole.key;
  // The question a preamble leads up to opens its own clause ("..., informe: Qual a sua ...").
  const clauses = text
    .split(/[:;?!.]|,\s/)
    .slice(1)
    .map((c) => c.trim());
  for (const { key, synonyms } of SYNONYMS) {
    if (!ANYWHERE_KEYS.has(key)) continue;
    if (synonyms.some((s) => s.length >= ANYWHERE_MIN_LEN && clauses.some((c) => opensWith(c, s)))) return key;
  }
  return null;
}

/** A label with the form it stands in, as the scan numbers them. */
interface Labelled {
  label: string;
  frame?: number;
  form?: number;
}

const formOf = ({ frame, form }: Labelled) => `${frame}:${form}`;

/** The key of each field, a form's labels read together: see LONE_NAMES. */
export function matchFieldKeys(fields: Labelled[]): (string | null)[] {
  const keys = fields.map((f) => matchFieldKey(f.label));
  const formsWith = (asks: (key: string | null, label: string) => boolean) =>
    new Set(fields.filter((f, i) => asks(keys[i] ?? null, f.label)).map(formOf));
  const first = formsWith((key) => key === 'firstName');
  const last = formsWith(
    (key, label) => key === 'lastName' || (key === null && SURNAME.test(plain(label)) && !asksOfAnother(label)),
  );
  return fields.map((f, i) => {
    const paired = first.has(formOf(f)) && last.has(formOf(f));
    return !paired && LONE_NAMES.has(undecorated(plain(f.label))) ? 'fullName' : (keys[i] ?? null);
  });
}

/** Whether a label asks for a contact detail of someone else ("E-mail do gestor"): not the
 *  candidate's to fill, and not an answer to keep for the next form either. "Nombre de la
 *  universidad" is one to keep, for a thing has a name too, though no email or phone. */
export function asksOfAnother(label: string): boolean {
  const text = plain(label);
  const opening = openingOf(text, SYNONYMS);
  if (opening) return ofAnother(opening);
  const whole = openingOf(text, WHOLE);
  // "Primer apellido del contacto de emergencia" opens with no word of the tables.
  if (!whole) return SURNAME.test(text) && EMERGENCY.test(text);
  return whole.key === 'email' || whole.key === 'phone' ? ofAnother(whole) : EMERGENCY.test(whole.rest);
}

/** The form of a label the synonyms are compared to: "Nombre(s) y Apellido(s) *" is "nombre y
 *  apellido". */
function plain(label: string): string {
  return unaccented(normalizeLabel(label)).replace(/\([a-z]{1,2}\)/g, '');
}

/** Label text without what forms hang on it: "(obligatorio)", a colon, Greenhouse's hash. The
 *  words of any other bracket stay, for they can change the question: "Nombre (de la empresa)". */
function undecorated(text: string): string {
  return text
    .replace(
      /\b((campo|champ) )?(requ|richiest|obligat|obrigat|obbligat|opcion|opzion|option|facultat|facoltat)\w*/g,
      ' ',
    )
    .replace(/\b[0-9a-f]{8}\b|[():,]/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();
}

/** The synonym a label opens with, and the words after it. */
interface Opening {
  key: string;
  rest: string;
}

function openingOf(text: string, table: typeof SYNONYMS): Opening | undefined {
  for (const { key, synonyms } of table) {
    const synonym = synonyms.find((s) => opensWith(text, s));
    if (synonym !== undefined) return { key, rest: text.slice(synonym.length) };
  }
  return undefined;
}

/** The keys a label may ask for about someone else. */
const CONTACT_KEYS = new Set(['fullName', 'firstName', 'lastName', 'email', 'phone', 'city']);

const EMERGENCY = /emergen[cz]|urgenc|notfall/;

/** Whether the words after a contact detail make it someone else's: "Teléfono de emergencia",
 *  "Téléphone portable d'urgence", "E-mail do gestor". "Teléfono de contacto" and "Vorname des
 *  Bewerbers" are the candidate's own, and "do not use your work email" is English. */
function ofAnother({ key, rest }: Opening): boolean {
  if (!CONTACT_KEYS.has(key)) return false;
  if (EMERGENCY.test(rest)) return true;
  const ofSomeone = /^(\S+ )?(?!do not )(del?|d[aiou]|des|della|dell|d)[ '’]/;
  const ofCandidate =
    / (contact[eo]?|contato|contatto|candidat[eo]?|postulante|solicitante|bewerbers?|bewerberin|kandidat(en|in))$/;
  // A bracket is read on its own: "Teléfono de contacto (móvil)", "Teléfono (de la empresa)".
  return rest
    .split(/[()]/)
    .map(undecorated)
    .some((words) => ofSomeone.test(words) && !ofCandidate.test(words));
}

/** The keys a preamble pushes mid-label (contract terms before the salary question). Not `city`:
 *  "How long have you lived at your current location?" asks a duration, not the city. */
const ANYWHERE_KEYS = new Set(['desiredSalary', 'noticePeriod']);

/** The shortest synonym trusted at the start of a later clause rather than only of the label. */
const ANYWHERE_MIN_LEN = 15;

/** True when the label opens with this synonym and ends it at a word boundary. */
function opensWith(label: string, synonym: string): boolean {
  if (!label.startsWith(synonym)) return false;
  // "Citywide preference" is not a `city` question, nor "Landkreis" a `country` one.
  return !/[\p{L}\p{N}]/u.test(label.charAt(synonym.length));
}
