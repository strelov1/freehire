import type { Reroute } from '@sveltejs/kit/hooks';

// map.freehire.me is the job map's own address on the same app. nginx rewrites that host's
// `/` to `/map` before it reaches the server (the server cannot tell the host apart: its
// origin is baked in at build time), and this hook makes the same choice in the browser,
// where the URL still reads `/`, so hydration and client navigation land on the map too.
// Only the root is rerouted: everything else on that host is the ordinary site.
export const reroute: Reroute = ({ url }) => {
  return url.hostname.startsWith('map.') && url.pathname === '/' ? '/map' : undefined;
};
