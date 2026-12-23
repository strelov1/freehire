import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';
import { external_links } from '@mdsvex/plugin-external-links';
import { mdsvex } from 'mdsvex';

// How a component compiles, shared by the app build (vite.config.ts → sveltekit()) and
// the component tests (vitest.config.ts → svelte()). Both read it from svelte.config.js
// until SvelteKit 3 retired that file; without one shared copy the tests compile `.svx`
// as plain Svelte and fail on the frontmatter.
export const svelteOptions = {
  extensions: ['.svelte', '.svx'],
  preprocess: [vitePreprocess()],
};

// `.svx` blog posts (web/src/posts/*.svx) go through mdsvex, which compiles markdown +
// frontmatter to Svelte components at build time. It must precede the Svelte plugin.
// Its output is bundled same-origin, so the strict script-src CSP is unaffected.
//
// Posts are written in mdsvex 1's own markdown, not CommonMark: *strong*, _emphasis_,
// `---` for an em dash. `smart_punctuation` and `nofollow` keep what mdsvex 0.x did by
// default; code stays plain, since no highlight theme is loaded.
export const markdownPlugin = () =>
  mdsvex({
    extensions: ['.svx'],
    smart_punctuation: true,
    highlight: false,
    plugins: [external_links({ rel: ['nofollow'] })],
  });
