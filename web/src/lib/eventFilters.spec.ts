import { describe, expect, it } from 'vitest';

import { StagedEventFilters } from './eventFilters.svelte';
import { eventListHref, type EventFilters } from './techEvents';

const none: EventFilters = { q: '', kind: [], format: [], country: [], openCfp: false, sort: 'start' };

describe('event filter stores', () => {
  it('maps every facet param onto EventFilters and back to the URL', () => {
    const s = new StagedEventFilters();
    s.cycle('kind', 'hackathon');
    s.pick('format', 'online');
    s.add('country', 'DE');
    s.cycle('open_cfp', 'true');
    expect(s.params().toString()).toBe('kind=hackathon&format=online&country=de&open_cfp=true');
    expect(s.active).toBe(4);
    s.remove('country', 'de');
    s.cycle('open_cfp', 'true');
    expect(s.facet('open_cfp').include).toEqual([]);
    expect(s.params().toString()).toBe('kind=hackathon&format=online');
  });

  it('counts a landing kind as a filter, and clears it with the rest', () => {
    const s = new StagedEventFilters();
    s.seed({ ...none, q: 'ai', kind: ['ctf'], format: ['online'], sort: 'deadline' });
    expect(s.active).toBe(2);
    s.clear();
    expect(s.facet('kind').include).toEqual([]);
    expect(s.params().toString()).toBe('sort=deadline');
  });
});

describe('eventListHref', () => {
  it('puts a lone landing kind in the path', () => {
    const { path, params } = eventListHref({ ...none, kind: ['ctf'], format: ['online'] });
    expect(path).toBe('/events/ctf');
    expect(params.toString()).toBe('format=online');
  });

  it('keeps several kinds, or one without a landing, on /events', () => {
    const two = eventListHref({ ...none, kind: ['ctf', 'hackathon'] });
    expect([two.path, two.params.toString()]).toEqual(['/events', 'kind=ctf&kind=hackathon']);
    const comp = eventListHref({ ...none, kind: ['competition'] });
    expect([comp.path, comp.params.toString()]).toEqual(['/events', 'kind=competition']);
  });
});
