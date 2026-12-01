import { describe, expect, it } from 'vitest';
import { placeCities } from '../src/lib/worldMap';
import { buildCityTable } from './build-geo-cities.mjs';

// One GeoNames dump line: id, name, asciiname, alternates, lat, lng, ..., cc (9th), ...,
// population (15th).
const line = (name, ascii, alternates, lat, lng, cc, population) =>
  [1, name, ascii, alternates.join(','), lat, lng, 'P', 'PPL', cc, '', '', '', '', '', population].join('\t');

const DUMP = [
  line('Washington', 'Washington', ['Washington D.C.', 'WAS'], 38.89511, -77.03637, 'US', 689545),
  line('Washington', 'Washington', [], 37.13054, -113.50829, 'US', 24299),
  line('Frankfurt am Main', 'Frankfurt am Main', ['Frankfurt', 'Франкфурт'], 50.11552, 8.68417, 'DE', 650000),
  line('Manhattan', 'Manhattan', [], 40.78343, -73.96625, 'US', 1487536),
  line('New York City', 'New York City', ['Manhattan', 'NYC'], 40.71427, -74.00597, 'US', 8804190),
  line('Kiel', 'Kiel', ['Kilonia'], 54.32133, 10.13489, 'DE', 246000),
  line('São Paulo', 'Sao Paulo', [], -23.5475, -46.63611, 'BR', 10021295),
].join('\n');

describe('buildCityTable', () => {
  const table = buildCityTable(DUMP);

  it('gives a shared name to the bigger city', () => {
    expect(table.us.washington).toEqual([38.9, -77.04]);
  });

  it("takes a big city's Latin alternates, never codes or other scripts", () => {
    expect(table.de.frankfurt).toEqual([50.12, 8.68]);
    expect(table.us['washington d.c.']).toEqual([38.9, -77.04]);
    expect(table.us.was).toBeUndefined();
    expect(table.de['франкфурт']).toBeUndefined();
  });

  it("does not let a big city's alternate take another city's main name", () => {
    expect(table.us.manhattan).toEqual([40.78, -73.97]);
  });

  it("skips a smaller city's alternates", () => {
    expect(table.de.kilonia).toBeUndefined();
  });

  it('keys names the way placeCities looks them up, an English exonym included', () => {
    const placed = placeCities('br', [['SÃO PAULO', 3]], table);
    expect(placed).toEqual([{ name: 'SÃO PAULO', count: 3, lat: -23.55, lng: -46.64 }]);
    expect(placeCities('de', [['Frankfurt', 2]], table)).toEqual([
      { name: 'Frankfurt', count: 2, lat: 50.12, lng: 8.68 },
    ]);
  });
});
