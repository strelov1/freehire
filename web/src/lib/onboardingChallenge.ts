// The survey's "What's in your way right now?" answers: what on freehire helps with each. Pure and Svelte-free, so each rule is
// tested in plain Node. The vocabulary is internal/dict/vocab.

/** The icon a tip is drawn with; the component maps it to a glyph so this module stays
 *  free of Svelte. */
export type TipIcon =
  | 'tailor'
  | 'extension'
  | 'referral'
  | 'tracking'
  | 'feed'
  | 'skills'
  | 'ghost'
  | 'globe'
  | 'filters'
  | 'relocation'
  | 'visa'
  | 'companies'
  | 'buddies'
  | 'mentors'
  | 'language'
  | 'junior';

/** A feature offered for a challenge answer. `href` is a site path, query included. */
export interface ChallengeTip {
  icon: TipIcon;
  title: string;
  body: string;
  href: string;
  pro?: boolean;
}

const TIP = {
  tailor: {
    icon: 'tailor',
    title: 'A CV for each job',
    body: "An ATS-readable PDF in the posting's words.",
    href: '/features/tailor',
    pro: true,
  },
  forms: {
    icon: 'extension',
    title: 'Forms filled in for you',
    body: 'The browser extension fills forms from your profile on any site.',
    href: '/features/extension',
    pro: true,
  },
  referrals: {
    icon: 'referral',
    title: 'Anonymous employee referrals',
    body: 'Ask an employee to refer you.',
    href: '/referrals',
  },
  tracking: {
    icon: 'tracking',
    title: 'Track every application',
    body: 'One board. A day counter on quiet ones shows when to follow up.',
    href: '/features/tracking',
  },
  feed: {
    icon: 'feed',
    title: 'A feed that follows your answers',
    body: 'Once saved, your feed and alert follow your role and place.',
    href: '/jobs',
  },
  skills: {
    icon: 'skills',
    title: 'Skills match on every job',
    body: 'Each job shows how many of your skills it asks for.',
    href: '/jobs',
  },
  ghost: {
    icon: 'ghost',
    title: 'Ghost-job warnings',
    body: 'Every job shows whether it looks real.',
    href: '/features/ghost-jobs',
  },
  remoteWorldwide: {
    icon: 'globe',
    title: 'Remote, open worldwide',
    body: 'Remote jobs that hire from any country.',
    href: '/collections/remote-worldwide',
  },
  workFilters: {
    icon: 'filters',
    title: 'Filter by how you work',
    body: 'Filter for remote, hybrid, part-time or contract.',
    href: '/features/advanced-search',
  },
  relocation: {
    icon: 'relocation',
    title: 'Jobs that support relocation',
    body: 'Filter for employers that help you move.',
    href: '/features/advanced-search',
  },
  visaJobs: {
    icon: 'visa',
    title: 'Jobs that sponsor a visa',
    body: 'Show only jobs that offer visa sponsorship.',
    href: '/jobs?visa_sponsorship=true',
  },
  visaCompanies: {
    icon: 'companies',
    title: 'Companies on visa-sponsor registers',
    body: 'Open roles at employers on government visa-sponsor registers.',
    href: '/collections/visa-sponsors',
  },
  buddies: {
    icon: 'buddies',
    title: 'Interview buddies',
    body: 'Practise interviews with other candidates.',
    href: '/buddies',
  },
  mentors: {
    icon: 'mentors',
    title: 'Talk to someone who works there',
    body: 'Book a short call with a mentor from that company or role.',
    href: '/mentors',
  },
  language: {
    icon: 'language',
    title: 'Filter by language',
    body: 'Filter by job language or maximum required English.',
    href: '/features/advanced-search',
  },
  junior: {
    icon: 'junior',
    title: 'Intern and junior roles',
    body: 'Pick Intern or Junior to see only those.',
    href: '/jobs',
  },
  organised: {
    icon: 'tracking',
    title: 'Keep it organised from day one',
    body: 'Save jobs and track every application on one board.',
    href: '/features/tracking',
  },
} satisfies Record<string, ChallengeTip>;

// Keyed by the survey's closed vocabulary (JOB_CHALLENGE_VALUES); a test holds every answer to
// at least one tip.
const TIPS: Record<string, ChallengeTip[]> = {
  recruiter_contact: [TIP.tailor, TIP.forms, TIP.referrals, TIP.tracking],
  job_fit: [TIP.feed, TIP.skills, TIP.ghost],
  remote_flexible: [TIP.remoteWorldwide, TIP.workFilters],
  working_abroad: [TIP.relocation, TIP.remoteWorldwide],
  visa_sponsorship: [TIP.visaJobs, TIP.visaCompanies],
  technical_interviews: [TIP.buddies, TIP.mentors],
  english: [TIP.language],
  first_job: [TIP.junior, TIP.buddies],
  just_starting: [TIP.organised],
  other: [TIP.feed, TIP.tracking],
};

export const MAX_TIPS = 4;

/** The tips for the picked answers together, in the order picked, each tip once, at most
 *  `MAX_TIPS` — a short list gets read. */
export function challengeTips(picked: readonly string[]): ChallengeTip[] {
  return [...new Set(picked.flatMap((v) => TIPS[v] ?? []))].slice(0, MAX_TIPS);
}
