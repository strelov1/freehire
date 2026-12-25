import { describe, expect, it } from 'vitest';
import {
  DEFAULT_VIEW,
  metroFeatures,
  metroName,
  metroSearchParams,
  paramsWithView,
  siteOrigin,
  viewFromParams,
} from './jobMap.js';

describe('metroName', () => {
  it('drops the country suffix and keeps a state qualifier', () => {
    expect(metroName('Paris (FR)')).toBe('Paris');
    expect(metroName('Springfield IL (US)')).toBe('Springfield IL');
    expect(metroName('Halle (Saale) (DE)')).toBe('Halle (Saale)');
    expect(metroName('Ruhr')).toBe('Ruhr');
  });
});

describe('metroFeatures', () => {
  it('places known metros and counts the rest as unplaced', () => {
    const { collection, placed, unplaced } = metroFeatures(
      { 'Paris (FR)': 10, 'Gone (XX)': 4, 'Empty (FR)': 0 },
      { 'Paris (FR)': [2.349, 48.853], 'Empty (FR)': [1, 1] },
    );
    expect(placed).toBe(10);
    expect(unplaced).toBe(4);
    expect(collection.features).toEqual([
      {
        type: 'Feature',
        geometry: { type: 'Point', coordinates: [2.349, 48.853] },
        properties: { metro: 'Paris (FR)', name: 'Paris', count: 10 },
      },
    ]);
  });
});

describe('view params', () => {
  it('round-trips a view', () => {
    const p = paramsWithView(new URLSearchParams('q=go'), { lng: -83.23631, lat: 39.23691, zoom: 3.191 });
    expect(p.toString()).toBe('q=go&lng=-83.2363&lat=39.2369&zoom=3.19');
    expect(viewFromParams(p)).toEqual({ lng: -83.2363, lat: 39.2369, zoom: 3.19 });
  });

  it('keeps the extremes the map can reach: zoom 0 and the Mercator latitude limit', () => {
    const view = { lng: 10, lat: 85.01, zoom: 0 };
    expect(viewFromParams(paramsWithView(new URLSearchParams(), view))).toEqual(view);
  });

  it('falls back to the default view when any part is missing or out of range', () => {
    expect(viewFromParams(new URLSearchParams('lng=10&lat=20'))).toEqual(DEFAULT_VIEW);
    expect(viewFromParams(new URLSearchParams('lng=200&lat=20&zoom=3'))).toEqual(DEFAULT_VIEW);
    expect(viewFromParams(new URLSearchParams('lng=x&lat=20&zoom=3'))).toEqual(DEFAULT_VIEW);
  });
});

describe('metroSearchParams', () => {
  it('narrows the query to one metro and drops a blank query', () => {
    expect(metroSearchParams(' go ', 'Paris (FR)').toString()).toBe('q=go&metros=Paris+%28FR%29');
    expect(metroSearchParams('', 'Paris (FR)').toString()).toBe('metros=Paris+%28FR%29');
  });
});

describe('siteOrigin', () => {
  it('strips the map subdomain only', () => {
    expect(siteOrigin('https://map.freehire.me')).toBe('https://freehire.me');
    expect(siteOrigin('https://freehire.me')).toBe('https://freehire.me');
    expect(siteOrigin('http://map.localhost:5173')).toBe('http://localhost:5173');
  });
});
