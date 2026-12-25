import { HIRE_ORIGIN } from './auth';
import { planRefusedFrom } from './planRefused';

/** Hosts whose /jobs/<slug> pages we recognise as freehire job postings.
 *
 * freehire.dev stays on purpose: it is the pre-migration domain, and a user can
 * still land on one of its job pages from an old link or bookmark. This list
 * recognises what a tab might show, so it must outlive the canonical domain. */
const JOB_HOSTS = new Set(['freehire.me', 'www.freehire.me', 'freehire.dev', 'localhost']);

/** Whether a page's origin is freehire's own (the sites and the app's configured origin): its
 *  settings and profile forms are not an application to read, fill or ask "did you submit" about. */
export function isFreehireOrigin(origin: string): boolean {
  try {
    const url = new URL(origin);
    return (
      ['freehire.me', 'www.freehire.me', 'freehire.dev'].includes(url.hostname) ||
      url.origin === new URL(HIRE_ORIGIN).origin
    );
  } catch {
    return false;
  }
}

/**
 * Returns the freehire job slug for a page URL, or null if the URL is not a
 * freehire job posting. Pure over its input.
 */
export function freehireSlugFromUrl(rawUrl: string): string | null {
  let u: URL;
  try {
    u = new URL(rawUrl);
  } catch {
    return null;
  }
  if (!JOB_HOSTS.has(u.hostname)) return null;
  const m = u.pathname.match(/^\/jobs\/([^/]+)\/?$/);
  return m ? (m[1] ?? null) : null;
}

/** freehire's company-logo proxy URL for a company name (404s → placeholder).
 *
 * logo.freehire.me, matching the web app's COMPANY_LOGO_BASE. Both hosts serve,
 * so this was not broken — only divergent, and divergence is what leaves one of
 * two call sites behind on the next change. */
export function companyLogoUrl(company: string): string | null {
  const c = company.trim();
  return c ? `https://logo.freehire.me/${encodeURIComponent(c)}` : null;
}

/** The slice of a freehire job the card renders. Facet fields mirror
 *  internal/jobview.Job's wire shape (see internal/jobview/AGENTS.md) — the
 *  handler already serves them on GET /jobs/{slug}, so no backend change was
 *  needed to read them here, only to widen this projection. */
export interface FreehireJob {
  public_slug: string;
  title: string;
  company: string;
  location: string;
  posted_at?: string | null;
  work_mode?: string;
  regions?: string[];
  countries?: string[];
  enrichment?: {
    category?: string;
    seniority?: string;
  };
}

/** One evaluated hard-constraint requirement (location/work-mode, work
 *  authorization, experience, education, language, certification) — mirrors
 *  internal/hardconstraint.Blocker's wire shape. `reason` is already a
 *  complete, human-readable sentence; `met` is true when the CV/profile
 *  satisfies it (kept so the UI can show a checkmark, not just warnings). */
export interface Blocker {
  category: string;
  severity: 'hard' | 'medium' | 'soft';
  score_cap: number;
  reason: string;
  action: string;
  met: boolean;
}

/** Deterministic skill-coverage match against the signed-in user's profile,
 *  plus — for a catalog job (`getMatch`) — the deterministic hard-constraint
 *  blockers for the same job, both computed without any LLM call. `blockers`
 *  is absent on an ad-hoc match (`getMatchText`, for a page with no catalog
 *  slug): that endpoint answers straight from `jobmatch.Compute`, which never
 *  carries blockers. */
export interface JobMatch {
  coverage_percent: number;
  total: number;
  matched: string[];
  adjacent: { skill: string }[];
  missing: string[];
  blockers?: Blocker[];
}

/** Split blockers for display: unmet first (hardest — lowest score_cap —
 *  first), then met. Pure, mirrors web's partitionBlockers (web/src/lib/jobMatch.ts)
 *  — duplicated rather than imported since the extension has no shared
 *  import path into the web app's source. */
export function partitionBlockers(blockers: Blocker[] | undefined): { unmet: Blocker[]; met: Blocker[] } {
  const all = blockers ?? [];
  const unmet = all.filter((b) => !b.met).toSorted((a, b) => a.score_cap - b.score_cap);
  const met = all.filter((b) => b.met);
  return { unmet, met };
}

/**
 * What a failed call tells the user. hire answers `{"error": "<why>"}`, and that
 * sentence is the whole diagnosis: `/me/autofill/run` alone returns 409 for two
 * unrelated states — no browser attached, no form on the page — so a bare status
 * collapses them into one line nobody can act on. A run that failed on OUR side
 * (the gateway, our own deadline, an answer we could not read) is a 500 carrying
 * the generic sentence instead, deliberately: those used to arrive here as a 409
 * printing our internals at someone who could do nothing about them.
 * The status still travels for a bug report; the path only stands in when the
 * body says nothing, as a proxy's HTML error page does. Pure over its input.
 */
export function apiErrorMessage(path: string, status: number, body: string): string {
  const reason = serverReason(body);
  return reason ? `${reason} (HTTP ${status})` : `${path} → HTTP ${status}`;
}

function parseOrNull(body: string): unknown {
  try {
    return JSON.parse(body);
  } catch {
    return null;
  }
}

function serverReason(body: string): string {
  try {
    const { error } = JSON.parse(body) as { error?: unknown };
    return typeof error === 'string' ? error.trim() : '';
  } catch {
    return '';
  }
}

/** Reads the body once: as the payload when the call succeeded, as the reason when it did not.
 *  A 402 is the plan refusing a model call, and becomes a PlanRefused so the panel can
 *  offer the upgrade the server named rather than print a status code. */
async function unwrap<T>(path: string, res: Response): Promise<T> {
  const body = await res.text();
  if (res.status === 402) throw planRefusedFrom(parseOrNull(body), "Your plan doesn't include this.");
  if (!res.ok) throw new Error(apiErrorMessage(path, res.status, body));
  return (JSON.parse(body) as { data: T }).data;
}

/** The door's address for an API path: `/api/v1/me/api/<rest>` serves `/api/v1/<rest>` to a
 *  signed-in caller (internal/api/handler/signed_in_door.go). `/api/v1/me/*` is behind the
 *  same exemption already and stays as it is. Pure. */
export function signedInPath(path: string): string {
  return path.startsWith('/api/v1/me/') ? path : path.replace(/^\/api\/v1\//, '/api/v1/me/api/');
}

// `credentials: 'omit'` is explicit, not the default's redundant restatement: this
// extension holds host_permissions for every origin, and Chrome attaches a target
// site's cookies to a privileged extension-page fetch even without `include` — so a
// signed-in website tab's session cookie rides along with the Bearer token unless
// this forces it off. Endpoints that gate on "the extension's own Bearer connection"
// (e.g. POST /me/autofill/run) read a cookie's mere presence as a *different* caller
// and 403, regardless of the Bearer token also being valid.
//
// That leaves nothing to carry a Cloudflare clearance either. The edge challenges the
// hosting and VPN networks, a fetch cannot solve a challenge, and on a VPN every catalogue
// call answered 403 while the panel said "Signed in". So these calls go through the
// server's signed-in door, whose path the edge exempts.
function authedFetch(path: string, token: string, init?: RequestInit): Promise<Response> {
  return fetch(`${HIRE_ORIGIN}${signedInPath(path)}`, {
    ...init,
    credentials: 'omit',
    headers: { Authorization: `Bearer ${token}`, ...init?.headers },
  });
}

async function getData<T>(path: string, token: string): Promise<T> {
  return unwrap<T>(path, await authedFetch(path, token));
}

async function postData<T>(path: string, body: unknown, token: string): Promise<T> {
  const res = await authedFetch(path, token, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  return unwrap<T>(path, res);
}

async function putData<T>(path: string, body: unknown, token: string): Promise<T> {
  const res = await authedFetch(path, token, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  return unwrap<T>(path, res);
}

async function deleteData<T>(path: string, token: string): Promise<T> {
  return unwrap<T>(path, await authedFetch(path, token, { method: 'DELETE' }));
}

export function getJob(slug: string, token: string): Promise<FreehireJob> {
  return getData<FreehireJob>(`/api/v1/jobs/${encodeURIComponent(slug)}`, token);
}

export function getMatch(slug: string, token: string): Promise<JobMatch> {
  return getData<JobMatch>(`/api/v1/jobs/${encodeURIComponent(slug)}/match`, token);
}

/** The signed-in user's interaction with a job — only the field the Save button reads. */
export interface JobInteraction {
  saved_at: string | null;
}

export function saveJob(slug: string, token: string): Promise<JobInteraction> {
  return postData<JobInteraction>(`/api/v1/jobs/${encodeURIComponent(slug)}/save`, {}, token);
}

export function unsaveJob(slug: string, token: string): Promise<JobInteraction> {
  return deleteData<JobInteraction>(`/api/v1/jobs/${encodeURIComponent(slug)}/save`, token);
}

/**
 * Every public job slug the caller has saved. Read-only and side-effect-free —
 * the same endpoint the web app cross-references client-side to render an
 * already-filled save toggle, rather than recording a view per job (see
 * lib/savedJobs.ts).
 */
export function listSavedSlugs(token: string): Promise<string[]> {
  return getData<string[]>('/api/v1/me/tracking/saved', token);
}

/** A cached AI fit analysis — only the fields the compact card reads. Never computes
 *  inline: this is a read of whatever the full-page analysis last cached, same
 *  contract as web's MatchSummary.svelte. */
interface MatchAnalysisSummary {
  overall_score: number;
  verdict: string;
  gaps: string[];
}

/** Where the caller stands on today's fit-analysis allowance. Usage against a limit, never
 *  a balance — the points currency it replaced is gone.
 *
 *  `enforced` says whether the ceiling turns anybody away yet. It is false through the
 *  shadow run, when the server counts a spent allowance and runs the analysis anyway, so
 *  nothing may block on `used >= limit` alone. */
export interface MatchAnalysisAllowance {
  used: number;
  limit?: number;
  unlimited: boolean;
  enforced: boolean;
  resets_at: string;
}

export interface MatchAnalysisResponse {
  has_cv: boolean;
  analysis: MatchAnalysisSummary | null;
  allowance: MatchAnalysisAllowance | null;
  /** Today's tailoring sessions, metered apart from the analyses; same shape. */
  tailor_allowance?: MatchAnalysisAllowance | null;
}

/** Whether the server would actually refuse a fresh analysis right now. An unlimited
 *  allowance never refuses here — the fair-use guard behind it answers at the point of use
 *  rather than being a ceiling anybody is shown approaching. */
export function allowanceRefuses(a: MatchAnalysisAllowance | null | undefined): boolean {
  return !!a && !a.unlimited && a.used >= (a.limit ?? 0) && a.enforced;
}

/** How many of today's analyses are left, or null when unlimited or unknown. */
export function allowanceRemaining(a: MatchAnalysisAllowance | null | undefined): number | null {
  if (!a || a.unlimited) return null;
  return Math.max(0, (a.limit ?? 0) - a.used);
}

export function getMatchAnalysis(slug: string, token: string): Promise<MatchAnalysisResponse> {
  return getData<MatchAnalysisResponse>(`/api/v1/jobs/${encodeURIComponent(slug)}/match-analysis`, token);
}

/** Canonical autofill fields freehire assembles from the user's CV + account,
 *  plus the candidate's own screening answers (internal/screeninganswers) —
 *  empty when the caller has stated nothing, never guessed. */
export interface AutofillProfile {
  full_name: string;
  first_name: string;
  last_name: string;
  email: string;
  phone: string;
  location: string;
  linkedin: string;
  github: string;
  portfolio: string;
  authorized_countries: string;
  visa_sponsorship_needed: string;
  desired_salary: string;
  notice_period: string;
  willing_to_relocate: string;
  age_18_or_older: string;
}

export function getAutofillProfile(token: string): Promise<AutofillProfile> {
  return getData<AutofillProfile>('/api/v1/me/autofill-profile', token);
}

/** What the agent did to the form it was pointed at. */
export interface AutofillReport {
  filled: string[];
  /** Custom-widget comboboxes — not fillable yet, reported rather than corrupted. */
  deferred: string[];
  /** Fields the agent found no basis for in the profile. */
  unmapped: string[];
}

/**
 * Asks freehire's agent to fill the form on the page the panel is looking at. The
 * agent drives this extension back over the browser-tool wire, so the panel's
 * ToolChannel has to be attached before this is called.
 */
export function runAgentAutofill(token: string): Promise<AutofillReport> {
  return postData<AutofillReport>('/api/v1/me/autofill/run', {}, token);
}

/**
 * Saves the candidate's answer to one screening question into their answer bank, so
 * the agent fills it on the next form asking the same thing. The bank keys it by what
 * the question asks, not its wording — see internal/candidate/answerbank.
 */
export async function saveBankAnswer(question: string, answer: string, token: string): Promise<void> {
  await putData<unknown>('/api/v1/me/answer-bank', { question, answer }, token);
}

/**
 * Records that the candidate applied to this catalog job today — the same mark the job
 * page's "I applied" sets, moving it into their Applied list. It records; it submits
 * nothing to the employer.
 */
export async function markApplied(slug: string, token: string): Promise<void> {
  await postData<unknown>(`/api/v1/jobs/${encodeURIComponent(slug)}/apply`, {}, token);
}

/** What the server did with a page we offered it.
 *  - `found`    the catalog already carried the posting
 *  - `tracked`  imported, and freehire already crawls this company's board
 *  - `imported` imported, and the board behind it is now queued for onboarding
 *  - `queued`   nothing could read the page, so the link went to manual triage */
export type ResolveStatus = 'found' | 'tracked' | 'imported' | 'queued';

export interface ResolvedPage {
  public_slug: string | null;
  status: ResolveStatus;
  /** Set only for `tracked`: the company freehire already covers. */
  company_slug?: string;
}

/**
 * Offers the page to freehire: the server answers with the catalog posting for it,
 * importing the vacancy when it can read the page and queueing the link for a
 * maintainer when it cannot. Authenticated — it makes the server fetch the URL.
 */
export function resolveJob(url: string, token: string): Promise<ResolvedPage> {
  return postData<ResolvedPage>('/api/v1/jobs/resolve', { url, surface: 'extension' }, token);
}

/** The sentence the panel shows for each outcome. Pure. */
export function resolveNotice(status: ResolveStatus): string {
  switch (status) {
    case 'imported':
      return '✓ Added to freehire — here is your match.';
    case 'tracked':
      return '✓ Added — freehire already follows this company, so its other roles will show up too.';
    case 'found':
      return 'freehire already had this posting — here is your match.';
    case 'queued':
      return "We could not read this page, so we'll have a look at the link.";
    default:
      return 'Sent this page to freehire.';
  }
}

/** What `/jobs/find` says about a page: the catalog slug it is, or null when the posting
 *  is not one we carry — and, on a miss, whether the URL is an ATS board the server knows
 *  how to crawl. */
export interface FoundJob {
  slug: string | null;
  atsBoard: boolean;
}

/**
 * Resolves the page's URL to a freehire catalog slug (see `FoundJob`). The server matches
 * on the posting's own identity in the URL; it used to take a company and a guessed title,
 * which was both unreliable and slow enough to time out. Reads the envelope itself rather
 * than through `getData`, because the ATS verdict travels in `meta`.
 */
export async function findJob(url: string, token: string): Promise<FoundJob> {
  const path = `/api/v1/jobs/find?url=${encodeURIComponent(url)}`;
  const res = await authedFetch(path, token);
  const body = await res.text();
  if (!res.ok) throw new Error(apiErrorMessage(path, res.status, body));
  const parsed = JSON.parse(body) as {
    data: { public_slug: string } | null;
    meta?: { ats_board?: boolean };
  };
  return { slug: parsed.data?.public_slug ?? null, atsBoard: parsed.meta?.ats_board === true };
}

/** A tailored CV as `GET /me/cvs` lists it — mirrors internal/api/handler's
 *  cvTailoredResponse. That endpoint only ever lists tailored copies, never the base CV. */
export interface TailoredCV {
  id: string;
  title: string;
  template_id: string;
  created_at: string;
  updated_at: string;
  job_slug: string;
  job_title: string;
  job_company: string;
  agent_session_id: string;
}

/**
 * The caller's tailored CV for a job slug, or null when they have none for that job — they
 * may still have tailored CVs for other jobs. Pure over its input; first match by list order,
 * since the server refuses a second tailoring session for a job that already has one.
 */
export function pickTailoredCVForJob(cvs: TailoredCV[], jobSlug: string): TailoredCV | null {
  return cvs.find((c) => c.job_slug === jobSlug) ?? null;
}

/** The caller's tailored CV for a job slug, read fresh from `GET /me/cvs`, or null. */
export async function getTailoredCVForJob(jobSlug: string, token: string): Promise<TailoredCV | null> {
  const cvs = await getData<TailoredCV[]>('/api/v1/me/cvs', token);
  return pickTailoredCVForJob(cvs, jobSlug);
}

/** What a tailoring run has written onto a CV so far: when it last changed, and its report. */
export interface CVRunState {
  updated_at: string;
  autopilot_report?: unknown;
}

/** One CV's run state from `GET /me/cvs/:id` (the full record; only these fields are read). */
export async function getCVRunState(id: string, token: string): Promise<CVRunState> {
  return getData<CVRunState>(`/api/v1/me/cvs/${encodeURIComponent(id)}`, token);
}

/**
 * The rendered PDF bytes for a CV, straight off `GET /me/cvs/:id/pdf`. Not `unwrap`-shaped —
 * the response body IS the file, not a `{"data": ...}` envelope — so a failure is read as
 * text (the server's ordinary JSON error) while success is read as bytes.
 */
export async function getCVPdfBytes(id: string, token: string): Promise<ArrayBuffer> {
  const path = `/api/v1/me/cvs/${encodeURIComponent(id)}/pdf`;
  const res = await authedFetch(path, token);
  if (!res.ok) {
    throw new Error(apiErrorMessage(path, res.status, await res.text()));
  }
  return res.arrayBuffer();
}
