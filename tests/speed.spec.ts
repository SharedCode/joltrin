import { test, expect } from '@playwright/test';

// Pages load their fonts and icons from this site, not from a third-party host.
// A third-party stylesheet or script on the first paint costs a DNS lookup, a TLS
// handshake and a request before the page can render, and it is one more thing
// that can be slow or blocked. These tests hold the line.
const pages = ['/', '/compare/', '/teaching-agents/', '/demos/', '/pricing/', '/agents/', '/btree/', '/about/', '/private-intent/', '/secure-agents/', '/pilot/', '/engine/', '/arena/'];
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

for (const path of ['/demos/', '/agents/']) {
  test(`${path} draws every icon from the local bundle`, async ({ page }) => {
    await page.goto(path, { waitUntil: 'load' });
    await expect.poll(() => page.locator('svg.lucide').count()).toBeGreaterThan(10);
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

test('the homepage paints from one request: no stylesheet to wait for, and the font is asked for first', async ({ page, request }) => {
  const html = await (await request.get('/')).text();
  expect(html).not.toMatch(/<link[^>]+rel="stylesheet"/);
  expect(html).toMatch(/<link rel="preload" href="\/assets\/fonts\/inter-latin\.woff2" as="font"/);
  const css: string[] = [];
  page.on('request', (r) => { if (r.resourceType() === 'stylesheet') css.push(r.url()); });
  await page.goto('/', { waitUntil: 'load' });
  expect(css).toEqual([]);
  await expect(page.locator('#get-joltrin')).toBeVisible();
  await expect(page.locator('#get-panel')).toBeHidden();
});

test('every page has the page fade, since a page without it makes the one before log an error', async ({ request }) => {
  const get = async (path: string) => {
    const res = await request.get(path);
    expect(res.ok(), `${path} answers ${res.status()}`).toBe(true);
    return res.text();
  };
  const sitemap = await get('/sitemap.xml');
  const paths = [...sitemap.matchAll(/<loc>https:\/\/joltrinhq\.com(\/[^<]*)<\/loc>/g)].map((m) => m[1]);
  expect(paths.length).toBeGreaterThan(20);
  for (const path of paths) expect(path, 'a plain page address').toMatch(/^\/([a-z0-9-]+\/)*$/);
  const missing: string[] = [];
  for (const path of [...paths, '/404.html']) {
    const html = await get(path);
    // Only our own stylesheets: an address with a host in it is skipped.
    const sheets = [...html.matchAll(/<link[^>]+rel="stylesheet"[^>]+href="((?!\/\/)[^":]+\.css)"/g)].map((m) => m[1]);
    let css = html;
    for (const sheet of sheets) css += await get(new URL(sheet, `http://x${path}`).pathname);
    if (!css.includes('@view-transition')) missing.push(path);
  }
  expect(missing).toEqual([]);
});
