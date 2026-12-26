/** A place name in the form names are compared in: accents dropped, lowercased, whitespace
 *  collapsed, so "Sao Paulo", "São Paulo" and "SÃO PAULO" are one key.
 *  `static/geo-cities.json` is generated with the same rule. */
export function cityKey(name: string): string {
  return name.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().trim().replace(/\s+/g, ' ');
}
