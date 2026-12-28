// @vitest-environment node
import { render } from 'svelte/server';
import { expect, test } from 'vitest';
import ScalarReference from './ScalarReference.svelte';

// This is the markup the server sends. With one more node inside the element, even a comment,
// Vue draws the reference a second time (see ScalarReference.svelte).
test('the mount element holds the rendered reference and nothing else', () => {
  const { body } = render(ScalarReference, {
    props: { scalarHtml: '<main>reference</main>', config: () => ({}) },
  });
  expect(body).toContain('<div id="scalar-app"><main>reference</main></div>');
});
