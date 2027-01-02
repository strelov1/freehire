import type { CollectionKind, SeeAlsoMark } from './collections';
import type { FilterCollectionGroup } from './filterCollections';

// A section of the /collections hub: one card there, and its own page at
// /collections/group/:slug listing every collection in it. A filter collection
// names its section (`group`); a company collection's section follows from its
// `kind`, so a new tag lands in the right section without anyone listing it here.
//
// The page lives under `group/` rather than beside the collections themselves
// because /collections/:slug is already the collection namespace, and a section
// slug sharing it would one day shadow a collection of the same name.
export type CollectionSectionDef = {
  key: FilterCollectionGroup | CollectionKind;
  slug: string;
  title: string;
  description: string;
};

// One collection inside a section, normalized across both kinds of collection so
// the pages render them uniformly. `count` is the open-job count, or null when it
// could not be fetched — counts are decorative, so a failed fetch degrades to no count.
export type CollectionRow = {
  slug: string;
  title: string;
  description: string;
  count: number | null;
  mark: SeeAlsoMark;
  // Leading companies hiring in it, biggest first — drawn as an overlapping logo
  // stack in place of `mark`. Empty when the snapshot has none for it: `mark` is
  // the fallback.
  companies: string[];
  // Leading countries, for a regional remote collection — a flag stack, same rule.
  flags: string[];
};

// In display order.
export const COLLECTION_SECTIONS: CollectionSectionDef[] = [
  {
    key: 'remote',
    slug: 'remote',
    title: 'Remote',
    description: 'Fully remote roles by region or country.',
  },
  {
    key: 'city',
    slug: 'cities',
    title: 'Cities',
    description: 'The cities with the most open tech roles.',
  },
  {
    key: 'language',
    slug: 'languages',
    title: 'Languages',
    description: 'Open roles by programming language.',
  },
  {
    key: 'framework',
    slug: 'frameworks',
    title: 'Frameworks',
    description: 'Open roles by framework or runtime.',
  },
  {
    key: 'infra',
    slug: 'cloud-infrastructure',
    title: 'Cloud & Infrastructure',
    description: 'Open roles by cloud, database and tooling.',
  },
  {
    key: 'field',
    slug: 'fields',
    title: 'Fields',
    description: 'Open roles by field: backend, DevOps, data, product, security and more.',
  },
  {
    key: 'ai',
    slug: 'ai-careers',
    title: 'AI careers',
    description: 'Open AI roles by kind of AI work.',
  },
  {
    key: 'seniority',
    slug: 'seniority',
    title: 'Seniority',
    description: 'Open roles from internship to principal.',
  },
  {
    key: 'role',
    slug: 'roles',
    title: 'Roles',
    description: 'Open roles by job title, combining field and level.',
  },
  {
    key: 'industry',
    slug: 'industries',
    title: 'Industries',
    description: 'Open tech roles by employer industry.',
  },
  {
    key: 'job-type',
    slug: 'job-types',
    title: 'Job types',
    description: 'Contract, part-time and relocation roles.',
  },
  {
    key: 'company-type',
    slug: 'company-types',
    title: 'Company types',
    description: 'Open tech roles by company type: startups, product companies, agencies and more.',
  },
  {
    key: 'source',
    slug: 'job-sources',
    title: 'Job sources',
    description: 'Open roles by source, direct from employers first.',
  },
  {
    key: 'editorial',
    slug: 'company-lists',
    title: 'Company lists',
    description: 'Open roles at Big Tech, unicorns, AI labs and other hand-picked groups.',
  },
  {
    key: 'backer',
    slug: 'investors',
    title: 'Investors',
    description: 'Open roles at companies by accelerator or VC backer.',
  },
  {
    key: 'credential',
    slug: 'visa-sponsors',
    title: 'Visa sponsors',
    description: 'Open roles at employers on public visa-sponsor registers.',
  },
];

export function sectionBySlug(slug: string): CollectionSectionDef | undefined {
  return COLLECTION_SECTIONS.find((s) => s.slug === slug);
}
