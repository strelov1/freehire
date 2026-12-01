// Builds web/static/geo-cities.json, the city coordinates the jobs map places bubbles
// with, from GeoNames' cities15000 dump (cities over 15,000 people, and capitals; CC BY
// 4.0, credited on the map). Run it again to refresh:
//
//   curl -sSfO https://download.geonames.org/export/dump/cities15000.zip
//   unzip cities15000.zip && node web/scripts/build-geo-cities.mjs cities15000.txt
//
// GeoNames' main names are English (Copenhagen, Gurugram, Washington), which is how job
// sources write them. Measured on open jobs in Nov 2026, cities15000 places ~90% of
// city mentions; cities5000 adds ~6 points for 1.8x the bytes, and every city's alternate
// names add half a point for 5x, so neither is taken.

import { readFile, writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';

const OUT_PATH = fileURLToPath(new URL('../static/geo-cities.json', import.meta.url));

/** Alternate names are taken only for cities this big: GeoNames calls them "Frankfurt am
 *  Main" and "Sevilla" where sources write "Frankfurt" and "Seville", and a big city's
 *  bubble is the one a reader misses. Smaller cities' alternates cost bytes, not places. */
const ALTERNATES_MIN_POPULATION = 500_000;

// Latin-script names only: sources write Latin, and other scripts would only add bytes.
const LATIN = /^[ -ɏḀ-ỿ]+$/;

/** The key `placeCities` looks names up by; must stay identical to `cityKey` in
 *  src/lib/worldMap.ts (the test checks the two agree through `placeCities`). */
export function cityKey(name) {
  return name.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().trim().replace(/\s+/g, ' ');
}

/** `{cc: {cityKey: [lat, lng]}}` from the dump's tab-separated lines. A name shared by
 *  two cities of one country goes to the bigger one, and a main name always beats a big
 *  city's alternate name, so "Manhattan" stays Manhattan rather than New York City. */
export function buildCityTable(tsv) {
  const cities = tsv
    .split('\n')
    .filter(Boolean)
    .map((line) => {
      const f = line.split('\t');
      return {
        names: [f[1], f[2]],
        alternates: f[3] ? f[3].split(',') : [],
        lat: Math.round(Number(f[4]) * 100) / 100,
        lng: Math.round(Number(f[5]) * 100) / 100,
        cc: f[8].toLowerCase(),
        population: Number(f[14]) || 0,
      };
    })
    .sort((a, b) => b.population - a.population);

  const table = {};
  const claim = (city, names) => {
    const byKey = (table[city.cc] ??= {});
    for (const name of names) {
      const key = cityKey(name);
      if (key && !Object.hasOwn(byKey, key)) byKey[key] = [city.lat, city.lng];
    }
  };
  for (const city of cities) claim(city, city.names);
  for (const city of cities) {
    if (city.population < ALTERNATES_MIN_POPULATION) continue;
    // All-caps alternates are codes (airport, postal), not names.
    claim(
      city,
      city.alternates.filter((n) => LATIN.test(n) && n !== n.toUpperCase()),
    );
  }
  // Countries in a stable order, so a rerun on the same dump is a no-op diff.
  return Object.fromEntries(
    Object.keys(table)
      .sort()
      .map((cc) => [cc, table[cc]]),
  );
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const input = process.argv[2];
  if (!input) {
    console.error('usage: node web/scripts/build-geo-cities.mjs <cities15000.txt>');
    process.exit(1);
  }
  const table = buildCityTable(await readFile(input, 'utf8'));
  await writeFile(OUT_PATH, JSON.stringify(table));
  console.log(`wrote ${OUT_PATH}: ${Object.keys(table).length} countries`);
}
