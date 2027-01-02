// A filter collection is the second kind of collection: a curated card that maps
// to an arbitrary /jobs facet filter rather than company membership. Unlike
// COLLECTIONS it is frontend-only — no Go registry, no `collections` search-facet
// value, no company/job membership. Adding one is a single entry below.
import { INFRA_SKILL_COLLECTIONS, LANGUAGE_COLLECTIONS } from './skillFilterCollections';
import { CITY_FILTER_COLLECTIONS } from './filterCollectionsCity';

export type FilterCollection = {
  slug: string;
  // Which section of the /collections hub the card sits in. Explicit rather than
  // derived from `params`: a `skills` pin alone cannot say whether it names a
  // language, a framework or a piece of infrastructure.
  group: FilterCollectionGroup;
  title: string;
  description: string;
  // Job-search facet params this collection maps to — the same param names the
  // /jobs feed accepts (see search.StringFacets). A value may be a single string
  // or a list; a list expands into repeated query keys (OR semantics), matching
  // the /jobs filter contract.
  params: Record<string, string | string[]>;
  // ISO 3166-1 alpha-2 code whose flag marks the card, for a collection whose params
  // name a place without pinning its country (a city). Display only — never a filter.
  flag?: string;
};

export type FilterCollectionGroup =
  | 'remote'
  | 'language'
  | 'framework'
  | 'infra'
  | 'field'
  | 'seniority'
  | 'role'
  | 'industry'
  | 'city'
  | 'job-type'
  | 'company-type'
  | 'ai'
  | 'source';

export const FILTER_COLLECTIONS: FilterCollection[] = [
  {
    slug: 'remote-worldwide',
    group: 'remote',
    title: 'Remote Worldwide',
    description: 'Fully remote jobs open to candidates anywhere in the world.',
    params: { work_mode: 'remote', regions: 'global' },
  },
  // Regional remote landings. Params use the canonical facet vocabulary: regions
  // from REGION_LABELS (there is no `us` region — the US is country-level), and
  // countries as ISO 3166-1 alpha-2. Each was confirmed to have a healthy,
  // non-empty live count before shipping.
  {
    slug: 'remote-latam',
    group: 'remote',
    title: 'Remote Latam',
    description: 'Fully remote jobs for candidates across Latin America.',
    params: { work_mode: 'remote', regions: 'latam' },
  },
  {
    slug: 'remote-brasil',
    group: 'remote',
    title: 'Remote Brasil',
    description: 'Fully remote jobs for candidates in Brazil.',
    params: { work_mode: 'remote', countries: 'br' },
  },
  {
    slug: 'remote-us',
    group: 'remote',
    title: 'Remote US',
    description: 'Fully remote jobs for candidates in the United States.',
    params: { work_mode: 'remote', countries: 'us' },
  },
  {
    slug: 'remote-europe',
    group: 'remote',
    title: 'Remote Europe',
    description: 'Fully remote jobs for candidates across Europe.',
    params: { work_mode: 'remote', regions: 'eu' },
  },
  {
    slug: 'remote-apac',
    group: 'remote',
    title: 'Remote APAC',
    description: 'Fully remote jobs for candidates across Asia-Pacific.',
    params: { work_mode: 'remote', regions: 'apac' },
  },
  // Single-country remote landings — the "remote jobs in <country>" pattern,
  // alongside the regional ones above. Countries are ISO 3166-1 alpha-2. Each
  // was confirmed to have a healthy live count (thousands) before shipping.
  {
    slug: 'remote-canada',
    group: 'remote',
    title: 'Remote Canada',
    description: 'Fully remote jobs for candidates in Canada.',
    params: { work_mode: 'remote', countries: 'ca' },
  },
  {
    slug: 'remote-uk',
    group: 'remote',
    title: 'Remote UK',
    description: 'Fully remote jobs for candidates in the United Kingdom.',
    params: { work_mode: 'remote', countries: 'gb' },
  },
  {
    slug: 'remote-india',
    group: 'remote',
    title: 'Remote India',
    description: 'Fully remote jobs for candidates in India.',
    params: { work_mode: 'remote', countries: 'in' },
  },
  {
    slug: 'remote-poland',
    group: 'remote',
    title: 'Remote Poland',
    description: 'Fully remote jobs for candidates in Poland.',
    params: { work_mode: 'remote', countries: 'pl' },
  },
  ...LANGUAGE_COLLECTIONS,
  // Tech-category landings — the "<category> jobs" search pattern, one per canonical
  // `category` facet value (see vocab.CategoryValues). The param is `category`; the
  // slug is a readable form of the value — usually its kebab case (data_engineering →
  // data-engineering), but chosen for readability where they differ (ml_ai →
  // machine-learning). Engineering categories plus the two that sit beside an
  // engineering team — data analytics and product management, the second and
  // eleventh most-typed searches on 2026-10-24 — while sales/support/marketing
  // stay off-audience. Each was confirmed to have a healthy live count (≥ 300)
  // before shipping.
  {
    slug: 'backend',
    group: 'field',
    title: 'Backend',
    description: 'Backend jobs on APIs, services and databases.',
    params: { category: 'backend' },
  },
  {
    slug: 'frontend',
    group: 'field',
    title: 'Frontend',
    description: 'Frontend jobs building web interfaces and client-side apps.',
    params: { category: 'frontend' },
  },
  {
    slug: 'fullstack',
    group: 'field',
    title: 'Full-Stack',
    description: 'Full-stack jobs across frontend and backend.',
    params: { category: 'fullstack' },
  },
  {
    slug: 'devops',
    group: 'field',
    title: 'DevOps',
    description: 'DevOps jobs automating build, deployment and cloud infrastructure.',
    params: { category: 'devops' },
  },
  {
    slug: 'sre',
    group: 'field',
    title: 'SRE',
    description: 'Site reliability jobs keeping production scalable and resilient.',
    params: { category: 'sre' },
  },
  {
    slug: 'data-engineering',
    group: 'field',
    title: 'Data Engineering',
    description: 'Data engineering jobs building pipelines, warehouses and data platforms.',
    params: { category: 'data_engineering' },
  },
  {
    slug: 'data-science',
    group: 'field',
    title: 'Data Science',
    description: 'Data science jobs turning data into models and decisions.',
    params: { category: 'data_science' },
  },
  {
    slug: 'data-analytics',
    group: 'field',
    title: 'Data Analytics',
    description: 'Analyst, analytics engineering and BI jobs.',
    params: { category: 'data_analytics' },
  },
  {
    slug: 'machine-learning',
    group: 'field',
    title: 'Machine Learning',
    description: 'Machine learning jobs training and shipping models to production.',
    params: { category: 'ml_ai' },
  },
  {
    slug: 'ai-engineering',
    group: 'field',
    title: 'AI Engineering',
    description: 'AI engineering jobs building LLM and generative AI products.',
    params: { category: 'ai_engineering' },
  },
  {
    slug: 'mobile',
    group: 'field',
    title: 'Mobile',
    description: 'Mobile engineering jobs for iOS, Android and cross-platform apps.',
    params: { category: 'mobile' },
  },
  {
    slug: 'security',
    group: 'field',
    title: 'Security',
    description: 'Application, cloud and infrastructure security jobs.',
    params: { category: 'security' },
  },
  {
    slug: 'qa',
    group: 'field',
    title: 'QA',
    description: 'Manual and automated QA and test engineering jobs.',
    params: { category: 'qa' },
  },
  {
    slug: 'architecture',
    group: 'field',
    title: 'Architecture',
    description: 'Software and solution architecture jobs.',
    params: { category: 'architecture' },
  },
  {
    slug: 'embedded',
    group: 'field',
    title: 'Embedded',
    description: 'Embedded and firmware jobs on devices and low-level systems.',
    params: { category: 'embedded' },
  },
  {
    slug: 'network-engineering',
    group: 'field',
    title: 'Network Engineering',
    description: 'Network engineering jobs designing and running network infrastructure.',
    params: { category: 'network_engineering' },
  },
  {
    slug: 'product-management',
    group: 'field',
    title: 'Product Management',
    description: 'Product manager and product owner jobs.',
    params: { category: 'product' },
  },
  // Seniority landings — the "<level> jobs" pattern, one per canonical `seniority`
  // facet value. Copy leans on the level ("Senior-Level"), not a category it cannot
  // claim. Generic intent, but each has a large live count.
  {
    slug: 'junior',
    group: 'seniority',
    title: 'Junior-Level',
    description: 'Entry-level and junior engineering jobs.',
    params: { seniority: 'junior' },
  },
  {
    slug: 'mid-level',
    group: 'seniority',
    title: 'Mid-Level',
    description: 'Mid-level engineering jobs for developers with a few years of experience.',
    params: { seniority: 'middle' },
  },
  {
    slug: 'senior',
    group: 'seniority',
    title: 'Senior-Level',
    description: 'Senior engineering jobs for developers who lead delivery.',
    params: { seniority: 'senior' },
  },
  {
    slug: 'lead',
    group: 'seniority',
    title: 'Lead',
    description: "Lead engineering jobs owning a team's technical direction and delivery.",
    params: { seniority: 'lead' },
  },
  {
    slug: 'staff',
    group: 'seniority',
    title: 'Staff',
    description: 'Staff engineering jobs driving technical strategy across teams.',
    params: { seniority: 'staff' },
  },
  {
    slug: 'principal',
    group: 'seniority',
    title: 'Principal',
    description: 'Principal engineering jobs setting technical direction org-wide.',
    params: { seniority: 'principal' },
  },
  {
    slug: 'internship',
    group: 'seniority',
    title: 'Internship',
    description: 'Tech internships and trainee jobs for students and new graduates.',
    params: { seniority: 'intern' },
  },
  ...INFRA_SKILL_COLLECTIONS,
  // Job landings, keyed on the two axes a retired `role` slug decomposed into. Every
  // one of these was `role: senior_backend` and friends; the pair says the same thing
  // in the vocabulary the rest of the filter uses, so the URLs and their feeds survive
  // the facet that used to back them.
  //
  // `founding-engineer` is the one that had no mechanical pair — the slug named a
  // stage, not a grade — so it reads as software engineering at a startup, which is
  // what the phrase means. Judged, not derived, and worth saying out loud.
  {
    slug: 'software-engineer',
    group: 'role',
    title: 'Software Engineer',
    description: 'General software engineering jobs across stacks and domains.',
    params: { category: 'software_engineering' },
  },
  {
    slug: 'senior-backend',
    group: 'role',
    title: 'Senior Backend',
    description: 'Senior backend jobs owning server-side systems and APIs.',
    params: { category: 'backend', seniority: 'senior' },
  },
  {
    slug: 'senior-frontend',
    group: 'role',
    title: 'Senior Frontend',
    description: 'Senior frontend jobs owning web UI architecture and delivery.',
    params: { category: 'frontend', seniority: 'senior' },
  },
  {
    slug: 'founding-engineer',
    group: 'role',
    title: 'Founding Engineer',
    description: 'Founding engineer jobs building first products at early-stage startups.',
    params: { category: 'software_engineering', company_type: 'startup' },
  },
  {
    slug: 'senior-devops',
    group: 'role',
    title: 'Senior DevOps',
    description: 'Senior DevOps jobs owning build, deployment and infrastructure.',
    params: { category: 'devops', seniority: 'senior' },
  },
  {
    slug: 'senior-fullstack',
    group: 'role',
    title: 'Senior Full-Stack',
    description: 'Senior full-stack jobs across frontend and backend.',
    params: { category: 'fullstack', seniority: 'senior' },
  },
  {
    slug: 'senior-data-engineering',
    group: 'role',
    title: 'Senior Data Engineer',
    description: 'Senior data engineering jobs on pipelines and data platforms.',
    params: { category: 'data_engineering', seniority: 'senior' },
  },
  {
    slug: 'staff-engineer',
    group: 'role',
    title: 'Staff Engineer',
    description: 'Staff engineer jobs driving technical strategy for a team or product area.',
    params: { category: 'software_engineering', seniority: 'staff' },
  },
  {
    slug: 'engineering-manager',
    group: 'role',
    title: 'Engineering Manager',
    description: 'Engineering manager jobs leading and growing engineering teams.',
    params: { category: 'software_engineering', role_type: 'people_manager' },
  },
  // Industry landings — one per `domains` facet value (the employer's market, as
  // enrichment reads it). `ai` is left out: the `ai` company collection already owns
  // that slug and that subject.
  {
    slug: 'fintech',
    group: 'industry',
    title: 'Fintech',
    description: 'Tech jobs at fintech companies in payments, banking, lending and insurance.',
    params: { domains: 'fintech' },
  },
  {
    slug: 'healthcare',
    group: 'industry',
    title: 'Healthcare',
    description: 'Tech jobs at healthcare and health tech companies.',
    params: { domains: 'healthcare' },
  },
  {
    slug: 'govtech',
    group: 'industry',
    title: 'GovTech',
    description: 'Tech jobs at government and public-sector technology companies.',
    params: { domains: 'govtech' },
  },
  {
    slug: 'devtools',
    group: 'industry',
    title: 'Developer Tools',
    description: 'Tech jobs at developer tools and platform companies.',
    params: { domains: 'devtools' },
  },
  {
    slug: 'cybersecurity',
    group: 'industry',
    title: 'Cybersecurity',
    description: 'Tech jobs at cybersecurity companies.',
    params: { domains: 'cybersecurity' },
  },
  {
    slug: 'ecommerce',
    group: 'industry',
    title: 'E-commerce',
    description: 'Tech jobs at e-commerce and retail technology companies.',
    params: { domains: 'ecommerce' },
  },
  {
    slug: 'saas',
    group: 'industry',
    title: 'SaaS',
    description: 'Tech jobs at B2B SaaS companies.',
    params: { domains: 'saas' },
  },
  {
    slug: 'logistics',
    group: 'industry',
    title: 'Logistics',
    description: 'Tech jobs at logistics and supply chain companies.',
    params: { domains: 'logistics' },
  },
  {
    slug: 'climate-tech',
    group: 'industry',
    title: 'Climate Tech',
    description: 'Tech jobs at climate and energy technology companies.',
    params: { domains: 'climatetech' },
  },
  {
    slug: 'mobility',
    group: 'industry',
    title: 'Mobility',
    description: 'Tech jobs at mobility, automotive and transportation companies.',
    params: { domains: 'mobility' },
  },
  {
    slug: 'media',
    group: 'industry',
    title: 'Media',
    description: 'Tech jobs at media, content and entertainment companies.',
    params: { domains: 'media' },
  },
  {
    slug: 'hr-tech',
    group: 'industry',
    title: 'HR Tech',
    description: 'Tech jobs at HR and recruiting technology companies.',
    params: { domains: 'hrtech' },
  },
  {
    slug: 'edtech',
    group: 'industry',
    title: 'EdTech',
    description: 'Tech jobs at education technology companies.',
    params: { domains: 'edtech' },
  },
  {
    slug: 'gaming',
    group: 'industry',
    title: 'Gaming',
    description: 'Tech jobs at game development companies.',
    params: { domains: 'gamedev' },
  },
  {
    slug: 'proptech',
    group: 'industry',
    title: 'PropTech',
    description: 'Tech jobs at real-estate technology companies.',
    params: { domains: 'proptech' },
  },
  {
    slug: 'adtech',
    group: 'industry',
    title: 'AdTech',
    description: 'Tech jobs at advertising and marketing technology companies.',
    params: { domains: 'adtech' },
  },
  {
    slug: 'travel',
    group: 'industry',
    title: 'Travel',
    description: 'Tech jobs at travel and hospitality technology companies.',
    params: { domains: 'travel' },
  },
  {
    slug: 'crypto',
    group: 'industry',
    title: 'Crypto & Web3',
    description: 'Tech jobs at crypto, blockchain and web3 companies.',
    params: { domains: 'crypto' },
  },
  ...CITY_FILTER_COLLECTIONS,
  // Job-type landings — how the role is held rather than what it does. Internships live
  // under seniority, which already owns the `internship` slug.
  {
    slug: 'contract',
    group: 'job-type',
    title: 'Contract',
    description: 'Contract and freelance tech jobs.',
    params: { employment_type: 'contract' },
  },
  {
    slug: 'part-time',
    group: 'job-type',
    title: 'Part-time',
    description: 'Part-time tech jobs.',
    params: { employment_type: 'part_time' },
  },
  {
    slug: 'relocation',
    group: 'job-type',
    title: 'Relocation supported',
    description: 'Tech jobs where the employer helps you relocate.',
    params: { relocation: 'supported' },
  },
  {
    slug: 'fellowship',
    group: 'job-type',
    title: 'Fellowships',
    description: 'Tech fellowships and residency programmes.',
    params: { employment_type: 'fellowship' },
  },
  // Company-type landings — the employer's business model, as enrichment reads
  // it from the posting.
  {
    slug: 'startups',
    group: 'company-type',
    title: 'Startups',
    description: 'Tech jobs at startups.',
    params: { company_type: 'startup' },
  },
  {
    slug: 'product-companies',
    group: 'company-type',
    title: 'Product companies',
    description: 'Tech jobs at companies building their own product.',
    params: { company_type: 'product' },
  },
  {
    slug: 'outsourcing',
    group: 'company-type',
    title: 'Outsourcing',
    description: 'Tech jobs at outsourcing and IT-services companies.',
    params: { company_type: 'outsource' },
  },
  {
    slug: 'outstaffing',
    group: 'company-type',
    title: 'Outstaffing',
    description: 'Tech jobs at outstaffing companies that place engineers with clients.',
    params: { company_type: 'outstaff' },
  },
  {
    slug: 'agencies',
    group: 'company-type',
    title: 'Agencies',
    description: 'Tech jobs at digital and creative agencies.',
    params: { company_type: 'agency' },
  },
  {
    slug: 'government',
    group: 'company-type',
    title: 'Government',
    description: 'Tech jobs in government and the public sector.',
    params: { company_type: 'government' },
  },
  // AI-career landings — one per `ai_archetype` value: what kind of AI work the role
  // actually is, which the `ml_ai`/`ai_engineering` categories cannot tell apart.
  {
    slug: 'ml-research',
    group: 'ai',
    title: 'ML Research & Training',
    description: 'Jobs training and researching machine learning models.',
    params: { ai_archetype: 'ml_trainer_researcher' },
  },
  {
    slug: 'rag-engineer',
    group: 'ai',
    title: 'RAG Engineer',
    description: 'Jobs building retrieval-augmented LLM applications.',
    params: { ai_archetype: 'rag_app_builder' },
  },
  {
    slug: 'ai-agent-engineer',
    group: 'ai',
    title: 'AI Agent Engineer',
    description: 'Jobs building LLM agents and agentic workflows.',
    params: { ai_archetype: 'agent_builder' },
  },
  {
    slug: 'fullstack-ai-engineer',
    group: 'ai',
    title: 'Full-Stack AI Engineer',
    description: 'Jobs shipping AI features from model to product.',
    params: { ai_archetype: 'fullstack_ai_engineer' },
  },
  {
    slug: 'ml-platform-engineer',
    group: 'ai',
    title: 'ML Platform Engineer',
    description: 'Jobs building cloud platforms that train and serve ML models.',
    params: { ai_archetype: 'cloud_ml_platform_engineer' },
  },
  {
    slug: 'ai-infra-engineer',
    group: 'ai',
    title: 'AI Infrastructure',
    description: 'DevOps and infrastructure jobs on AI systems.',
    params: { ai_archetype: 'devops_infra_engineer' },
  },
  // Source landings: where a posting was read, not who wrote it. `ats` and `company`
  // are the first-party kinds sources.ProviderKind assigns (an employer's own ATS
  // board, its own careers site). They are comma-joined because `scope` is
  // single-valued (see ResolvedCollection), and the API splits a comma-joined value
  // into the same OR a repeated key gives (search.splitFacetValues). A staffing
  // agency's own ATS board counts as first-party here: the kind names the source.
  {
    slug: 'direct-from-employers',
    group: 'source',
    title: 'Direct-from-Employer',
    description:
      "Postings from companies' own applicant tracking systems or careers sites, with no job board in between.",
    params: { source_type: 'ats,company' },
  },
];
