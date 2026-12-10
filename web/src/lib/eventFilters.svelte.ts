// The event list's filters on the shared filter stack: the facets as FacetDefs (so
// FacetSection renders them), a URL-synced store for the sidebar and the header, and a
// staged copy for the All-filters modal — the event counterpart of companyFilters.ts and
// stagedCompanyFilters.svelte.ts. The state itself stays EventFilters, the shape the
// route's `load` and the SEO helpers read; the stores map each facet param onto it.

import { COUNTRY_OPTIONS, options, type FacetDef, type FacetSelection, type FacetStore } from './facets';
import type { RailGroup } from './filterSections';
import {
  EVENT_FORMATS,
  EVENT_KINDS,
  eventFiltersFromParams,
  eventFiltersToParams,
  eventListHref,
  formatLabel,
  kindLabel,
  type EventFilters,
  type EventSort,
} from './techEvents';
import { UrlSyncedState } from './urlSynced.svelte';

/** The event facets. All include-only: the events endpoint ORs a repeated value and
 *  has no exclude. `open_cfp` is a flag offered as one pill, so it reads and clears
 *  like any other facet. */
export const EVENT_FACETS: FacetDef[] = [
  {
    param: 'kind',
    label: 'Type',
    control: 'pills',
    options: EVENT_KINDS.map((value) => ({ value, label: kindLabel(value) })),
    excludable: false,
  },
  {
    param: 'format',
    label: 'Format',
    control: 'pills',
    options: EVENT_FORMATS.map((value) => ({ value, label: formatLabel(value) })),
    excludable: false,
  },
  {
    param: 'country',
    label: 'Country',
    control: 'select',
    options: COUNTRY_OPTIONS,
    excludable: false,
    placeholder: 'Search countries',
  },
  {
    param: 'open_cfp',
    label: 'Speakers',
    control: 'pills',
    options: options(['true'], { true: 'Call for papers open' }),
    excludable: false,
  },
];

/** The modal's rail: one pane per facet. */
export const EVENT_RAIL_GROUPS: RailGroup[] = EVENT_FACETS.map((def) => ({
  key: def.param,
  label: def.label,
  params: [def.param],
}));

function values(f: EventFilters, param: string): string[] {
  switch (param) {
    case 'kind':
      return f.kind;
    case 'format':
      return f.format;
    case 'country':
      return f.country;
    case 'open_cfp':
      return f.openCfp ? ['true'] : [];
    default:
      return [];
  }
}

function withValues(f: EventFilters, param: string, next: string[]): EventFilters {
  switch (param) {
    case 'kind':
      return { ...f, kind: next };
    case 'format':
      return { ...f, format: next };
    case 'country':
      return { ...f, country: next };
    case 'open_cfp':
      return { ...f, openCfp: next.includes('true') };
    default:
      return f;
  }
}

const toggled = (f: EventFilters, param: string, v: string) => {
  const cur = values(f, param);
  return withValues(f, param, cur.includes(v) ? cur.filter((x) => x !== v) : [...cur, v]);
};

/** Selected facet values, the badge count. A landing's kind counts like any other:
 *  it shows as a chip, and clearing it leaves the landing for /events. */
const activeCount = (f: EventFilters): number => EVENT_FACETS.reduce((n, d) => n + values(f, d.param).length, 0);

const emptyFilters = (keep: EventFilters): EventFilters => ({
  q: '',
  kind: [],
  format: [],
  country: [],
  openCfp: false,
  sort: keep.sort,
});

/** The FacetStore transitions over some EventFilters holder — shared by the live and
 *  the staged store, which differ only in where the value lives. */
abstract class EventFacetOps implements FacetStore {
  protected abstract get current(): EventFilters;
  protected abstract set current(next: EventFilters);

  get active(): number {
    return activeCount(this.current);
  }

  facet(param: string): FacetSelection {
    return { include: values(this.current, param), exclude: [], matchAll: false };
  }

  // Include-only, so the pills' cycle and the select's pick are one toggle.
  cycle(param: string, v: string) {
    this.current = toggled(this.current, param, v);
  }

  pick(param: string, v: string) {
    this.current = toggled(this.current, param, v);
  }

  add(param: string, raw: string) {
    const v = raw.trim().toLowerCase();
    if (v && !values(this.current, param).includes(v)) this.current = toggled(this.current, param, v);
  }

  remove(param: string, v: string) {
    this.current = withValues(
      this.current,
      param,
      values(this.current, param).filter((x) => x !== v),
    );
  }

  clearFacet(param: string) {
    this.current = withValues(this.current, param, []);
  }

  // No exclude or AND/OR on events; present for the FacetStore contract.
  toggleSign() {}
  setMatchAll() {}

  clear() {
    this.current = emptyFilters(this.current);
  }
}

/** The event filters mirrored into the URL. `value` drives the controls, `applied`
 *  (debounced for typing) drives the reload. On a kind landing the path carries the
 *  kind, so it is put back on every parse; the query holds what eventListHref puts
 *  there. */
export class EventFilterStore extends EventFacetOps {
  #url: UrlSyncedState<EventFilters>;

  constructor(initial: URLSearchParams, landingKind?: string) {
    super();
    this.#url = new UrlSyncedState<EventFilters>(initial, {
      parse: (p) => {
        const f = eventFiltersFromParams(p);
        return landingKind ? { ...f, kind: [landingKind] } : f;
      },
      serialize: (f) => eventListHref(f).params,
    });
  }

  protected get current(): EventFilters {
    return this.#url.value;
  }

  protected set current(next: EventFilters) {
    this.#url.setNow(next);
  }

  get value(): EventFilters {
    return this.#url.value;
  }

  get applied(): EventFilters {
    return this.#url.applied;
  }

  /** The filters as the address bar holds them — build page links off this. */
  get params(): URLSearchParams {
    return this.#url.params;
  }

  setQuery(q: string) {
    this.#url.setSoon({ ...this.#url.value, q });
  }

  commitQuery(q: string) {
    this.#url.setNow({ ...this.#url.value, q });
  }

  setSort(sort: EventSort) {
    this.#url.setNow({ ...this.#url.value, sort });
  }

  /** Commit the modal's staged filters. */
  apply(next: EventFilters) {
    this.#url.setNow(next);
  }

  syncFromUrl() {
    this.#url.syncFromUrl();
  }

  dispose() {
    this.#url.dispose();
  }
}

/** The All-filters modal's in-memory copy: seeded on open, committed on apply. */
export class StagedEventFilters extends EventFacetOps {
  #f = $state<EventFilters>({ q: '', kind: [], format: [], country: [], openCfp: false, sort: 'start' });

  protected get current(): EventFilters {
    return this.#f;
  }

  protected set current(next: EventFilters) {
    this.#f = next;
  }

  seed(applied: EventFilters) {
    this.#f = { ...applied };
  }

  params(): URLSearchParams {
    return eventFiltersToParams(this.#f);
  }

  commit(live: EventFilterStore) {
    live.apply(this.#f);
  }
}
