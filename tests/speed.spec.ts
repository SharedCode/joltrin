import { test, expect } from '@playwright/test';

// Pages load their fonts and icons from this site, not from a third-party host.
// A third-party stylesheet or script on the first paint costs a DNS lookup, a TLS
// handshake and a request before the page can render, and it is one more thing
// that can be slow or blocked. These tests hold the line.
const pages = ['/', '/pricing/', '/agents/', '/btree/', '/about/', '/private-intent/', '/secure-agents/', '/pilot/', '/engine/', '/arena/'];
const BANNED_HOSTS = ['fonts.googleapis.com', 'fonts.gstatic.com', 'unpkg.com'];

for (const path of pages) {
  test(`${path} makes no request to a font or script CDN`, async ({ page }) => {
    const hosts = new Set<string>();
    page.on('request', (r) => hosts.add(new URL(r.url()).host));
    const res = await page.goto(path, { waitUntil: 'load' });
    expect(res?.status(), 'the page itself loads').toBe(200);
    for (const host of BANNED_HOSTS) expect([...hosts]).not.toContain(host);
  });
}

test('the font files and their licenses ship with the site', async ({ page, request }) => {
  await page.goto('/about/', { waitUntil: 'domcontentloaded' });
  for (const file of ['inter-latin.woff2', 'jetbrains-mono-latin.woff2', 'OFL-Inter.txt', 'OFL-JetBrainsMono.txt']) {
    const res = await request.get(`/assets/fonts/${file}`);
    expect(res.status(), file).toBe(200);
  }
});

for (const [path, least] of [['/', 5], ['/pricing/', 15], ['/agents/', 10]] as const) {
  test(`${path} draws every icon from the local bundle`, async ({ page }) => {
    await page.goto(path, { waitUntil: 'load' });
    await expect.poll(() => page.locator('svg.lucide').count()).toBeGreaterThan(least);
    await expect(page.locator('i[data-lucide]')).toHaveCount(0);
  });
}

test('calling createIcons again keeps each icon as it was', async ({ page }) => {
  await page.goto('/agents/', { waitUntil: 'load' });
  await expect.poll(() => page.locator('svg.lucide').count()).toBeGreaterThan(10);
  const before = await page.evaluate(() => [...document.querySelectorAll('svg.lucide')].map((e) => e.outerHTML).join(''));
  await page.evaluate(() => (window as unknown as { lucide: { createIcons: () => void } }).lucide.createIcons());
  const after = await page.evaluate(() => [...document.querySelectorAll('svg.lucide')].map((e) => e.outerHTML).join(''));
  expect(after).toBe(before);
});

test('speculation rules are valid JSON, added only over https', async ({ page, request }) => {
  const html = await (await request.get('/about/')).text();
  const m = html.match(/s\.textContent='(\{"prefetch".*?\})';/);
  expect(m).not.toBeNull();
  const rules = JSON.parse(m![1]);
  expect(rules.prefetch[0].eagerness).toBe('moderate');
  expect(rules.prefetch[0].where.and[0].href_matches).toBe('/*');
  await page.goto('/about/', { waitUntil: 'domcontentloaded' });
  const onHttp = new URL(page.url()).protocol === 'http:';
  expect(await page.locator('script[type="speculationrules"]').count()).toBe(onHttp ? 0 : 1);
});
