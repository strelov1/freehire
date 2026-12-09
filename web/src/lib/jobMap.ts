// Pure helpers for the job map (/map, map.freehire.me): turning the `metros` facet
// distribution into map features, and the URL state the map keeps.
//
// The map places jobs by METRO, not by address: a posting resolves offline to a city and
// its functional urban area (internal/dict/location), never to coordinates. Each metro's
// point is generated from GeoNames by tools/gen-metro-points into data/metroPoints.json.

export type MetroPoints = Record<string, [number, number]>;

interface MetroFeature {
  type: 'Feature';
  geometry: { type: 'Point'; coordinates: [number, number] };
  properties: { metro: string; name: string; count: number };
}

export interface MetroCollection {
  type: 'FeatureCollection';
  features: MetroFeature[];
}

/** The metro's display name without its country suffix: "Paris (FR)" → "Paris". */
export function metroName(metro: string): string {
  const i = metro.lastIndexOf(' (');
  return i > 0 ? metro.slice(0, i) : metro;
}

/** Joins the facet distribution with the generated points. A metro value the points do not
 *  know (a value indexed under an older metros.tsv) is left out and counted in `unplaced`. */
export function metroFeatures(
  counts: Record<string, number>,
  points: MetroPoints,
): { collection: MetroCollection; placed: number; unplaced: number } {
  const features: MetroFeature[] = [];
  let placed = 0;
  let unplaced = 0;
  for (const [metro, count] of Object.entries(counts)) {
    const point = points[metro];
    if (!point || count <= 0) {
      unplaced += Math.max(count, 0);
      continue;
    }
    placed += count;
    features.push({
      type: 'Feature',
      geometry: { type: 'Point', coordinates: point },
      properties: { metro, name: metroName(metro), count },
    });
  }
  return { collection: { type: 'FeatureCollection', features }, placed, unplaced };
}

export interface MapView {
  lng: number;
  lat: number;
  zoom: number;
}

/** Opening view when the URL names none: the whole Atlantic world, as on a first visit. */
export const DEFAULT_VIEW: MapView = { lng: -30, lat: 35, zoom: 1.8 };

function finite(v: string | null, min: number, max: number): number | null {
  if (v === null || v.trim() === '') return null;
  const n = Number(v);
  return Number.isFinite(n) && n >= min && n <= max ? n : null;
}

/** Reads `lng`/`lat`/`zoom` from the URL; any missing or out-of-range part falls back to
 *  the default view as a whole, so a half-written link never opens on a random spot. */
export function viewFromParams(params: URLSearchParams): MapView {
  const lng = finite(params.get('lng'), -180, 180);
  // MapLibre's own latitude bound (Web Mercator), so any center it lets you pan to survives.
  const lat = finite(params.get('lat'), -85.051129, 85.051129);
  const zoom = finite(params.get('zoom'), 0, 22);
  if (lng === null || lat === null || zoom === null) return DEFAULT_VIEW;
  return { lng, lat, zoom };
}

/** Writes the view into a copy of `params`, rounded so the URL stays short. */
export function paramsWithView(params: URLSearchParams, view: MapView): URLSearchParams {
  const out = new URLSearchParams(params);
  out.set('lng', view.lng.toFixed(4));
  out.set('lat', view.lat.toFixed(4));
  out.set('zoom', view.zoom.toFixed(2));
  return out;
}

/** The map's query as search params (the facet count reads these). */
export function queryParams(q: string): URLSearchParams {
  const out = new URLSearchParams();
  if (q.trim()) out.set('q', q.trim());
  return out;
}

/** The search params a metro's job list is fetched with: the map's query narrowed to one
 *  metro. View and selection params are the map's own and never reach the API. */
export function metroSearchParams(q: string, metro: string): URLSearchParams {
  const out = queryParams(q);
  out.set('metros', metro);
  return out;
}

/** The main site's origin seen from the map host: map.freehire.me → freehire.me. Job links
 *  leave the map host so a posting has one address, not one per subdomain. */
export function siteOrigin(origin: string): string {
  return origin.replace(/^(https?:\/\/)map\./, '$1');
}
