import { test, expect, type Page } from '@playwright/test';

// Pairs of cards on the cluster map that cover each other.
const covered = (page: Page) => page.locator('[data-node]').evaluateAll(cards => {
  // offsetWidth and offsetLeft ignore the hover and selection zoom.
  const boxes = cards.map(c => {
    const e = c as HTMLElement;
    return { id: e.dataset.node, l: e.offsetLeft - e.offsetWidth / 2, t: e.offsetTop - e.offsetHeight / 2, w: e.offsetWidth, h: e.offsetHeight };
  });
  return boxes.flatMap((a, i) => boxes.slice(i + 1)
    .filter(b => a.l < b.l + b.w && b.l < a.l + a.w && a.t < b.t + b.h && b.t < a.t + a.h)
    .map(b => `${a.id} and ${b.id}`));
});

const workers = (page: Page) => page.locator('[data-node^="worker-"]');

for (const width of [1440, 1024, 375]) {
  test(`no card on the Arena map covers another at ${width} wide, with 6 or 10 workers`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/arena/');
    await expect(workers(page)).toHaveCount(6);
    expect(await covered(page)).toEqual([]);
    for (let n = 7; n <= 10; n++) {
      await page.getByRole('button', { name: 'Add Worker' }).click();
      await expect(workers(page)).toHaveCount(n);
    }
    expect(await covered(page)).toEqual([]);
    await page.getByRole('button', { name: 'Add Worker' }).click();
    await expect(page.getByText('Maximum worker swarm capacity reached.').first()).toBeVisible();
    await expect(workers(page)).toHaveCount(10);
  });
}

test('a worker added after a crash and a removal gets a free number', async ({ page }) => {
  // The highest random number makes the last worker the one that crashes.
  await page.addInitScript(() => { Math.random = () => 0.999; });
  await page.goto('/arena/');
  await expect(workers(page)).toHaveCount(6);
  for (const name of ['Kill Worker', 'Remove Worker', 'Add Worker']) await page.getByRole('button', { name }).click();
  await expect(workers(page)).toHaveCount(6);
  const ids = await workers(page).evaluateAll(cards => cards.map(c => (c as HTMLElement).dataset.node));
  expect(new Set(ids).size, ids.join(' ')).toBe(6);
});
