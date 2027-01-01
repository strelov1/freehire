// The stages a posting passes through before it's searchable, roughly in the order a
// reader should follow them — "roughly" because it isn't a strict single-pass pipeline:
// deduplicate (below) actually runs at two different points, which is why the page
// doesn't number these. Written from docs/architecture.md and the root AGENTS.md; kept
// in one file so the page's copy and its illustration registry
// (pipeline/StageIllustration.svelte) cannot name a stage that has no picture, or draw
// one nothing describes.
export type StageKey = 'ingest' | 'derive' | 'enrich' | 'deduplicate' | 'reindex';

export type Stage = {
  key: StageKey;
  title: string;
  blurb: string;
  detail: string;
};

export const PIPELINE_STAGES: Stage[] = [
  {
    key: 'ingest',
    title: 'Ingest',
    blurb: 'Crawled from the source several times a day.',
    detail:
      "Most jobs come from the employer's own ATS or careers page. Each source has its own schedule, so a slow one doesn't delay the rest. A failing board backs off.",
  },
  {
    key: 'derive',
    title: 'Derive',
    blurb: 'Tagged by a fixed dictionary, never guessed.',
    detail:
      'A closed dictionary tags the terms it recognizes and skips the rest. A filter built on guesses would degrade unnoticed.',
  },
  {
    key: 'enrich',
    title: 'Enrich',
    blurb: "An LLM reads what a dictionary can't tag.",
    detail:
      "It runs from a queue, so slow model calls don't hold up ingest. Results that fail a fixed schema are dropped.",
  },
  {
    key: 'deduplicate',
    title: 'Deduplicate',
    blurb: 'Three boards, one listing.',
    detail:
      "Ingest never stores a source's posting twice. A later pass merges near-duplicates by role and company across boards, including aggregator copies. You see one listing and where it's posted.",
  },
  {
    key: 'reindex',
    title: 'Reindex',
    blurb: 'Rebuilt and swapped in. Search stays up.',
    detail: 'The index is rebuilt from scratch and swapped in atomically. A search never reads a half-written one.',
  },
];
