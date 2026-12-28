import { expect, test } from '@playwright/test';

// The server draws the reference and the browser takes that copy over. When it cannot, it draws
// its own and both stay on the page.
for (const path of ['/docs/api', '/docs/api/internal', '/docs/api/data']) {
  test(`${path} shows the reference once`, async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto(path);
    // Scalar writes its colour mode on <body> when the browser's copy is in place.
    await expect(page.locator('body')).toHaveClass(/(light|dark)-mode/, { timeout: 60_000 });
    await expect(page.locator('#scalar-app > *')).toHaveCount(1);
  });
}
