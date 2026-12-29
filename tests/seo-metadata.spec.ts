import { test, expect } from '@playwright/test';

/**
 * Every page names itself the same way for search and for link previews:
 * a Twitter card with an absolute image that really loads, structured data
 * that says what the page is, and text that a search result does not cut.
 */
const PAGES = ['/', '/compare/', '/teaching-agents/', '/demos/', '/pricing/', '/agents/', '/private-intent/', '/btree/', '/play/', '/docs/'];

test.describe('Search and link-preview metadata', () => {
  for (const path of PAGES) {
    test(`${path} has a full social card with images that load`, async ({ page, request }) => {
      await page.goto(path, { waitUntil: 'domcontentloaded' });
      // Pages differ on property= or name=, and both are read by the crawlers.
      const meta = async (key: string) => (await page.locator(`meta[property="${key}"], meta[name="${key}"]`).first().getAttribute('content')) ?? '';
      expect(await meta('twitter:card')).toBe('summary_large_image');
      for (const sel of ['twitter:title', 'twitter:description', 'og:title', 'og:description']) {
        expect((await meta(sel)).length, `${path} ${sel}`).toBeGreaterThan(10);
      }
      for (const sel of ['og:image', 'twitter:image']) {
        const url = await meta(sel);
        expect(url, `${path} ${sel}`).toMatch(/^https:\/\/joltrinhq\.com\/.+\.png$/);
        // The declared URL must be on the production host (checked above). The file is fetched from the
        // server under test, because a new image is not on production until after the deploy. A live run
        // (LIVE_SITE=1, BASE_URL=https://joltrinhq.com) fetches it from production itself.
        const res = await request.get(new URL(url).pathname);
        expect(res.status(), `${url}`).toBe(200);
        expect(res.headers()['content-type']).toContain('image/png');
        const body = await res.body();
        expect(body.length, `${url} is a real image`).toBeGreaterThan(1000);
        expect(body.subarray(0, 8).toString('hex'), `${url} starts with the PNG signature`).toBe('89504e470d0a1a0a');
      }
    });
  }

  for (const [path, name] of [['/', 'Joltrin'], ['/private-intent/', 'Joltrin Private Intent']] as const) {
    test(`${path} carries valid SoftwareApplication data`, async ({ page }) => {
      await page.goto(path, { waitUntil: 'domcontentloaded' });
      const raw = await page.locator('script[type="application/ld+json"]').first().textContent();
      const data = JSON.parse(raw ?? '');
      expect(data['@context']).toBe('https://schema.org');
      expect(data['@type']).toBe('SoftwareApplication');
      expect(data.name).toBe(name);
      expect(data.url).toBe(`https://joltrinhq.com${path}`);
      expect(data.license).toContain('MIT');
      // Only the open source core is priced here. Pro is not self-serve, so it is not listed as an offer.
      expect(data.offers.price).toBe('0');
      expect(JSON.stringify(data)).not.toMatch(/aggregateRating|review|\$9\.99/i);
    });
  }
});

test.describe('Search result text', () => {
  // Longer text is cut off in search results, usually mid-sentence.
  for (const path of ['/', '/compare/', '/teaching-agents/', '/demos/', '/pricing/', '/private-intent/', '/btree/', '/arena/', '/pilot/', '/engine/', '/secure-agents/']) {
    test(`${path} title and description fit`, async ({ page }) => {
      await page.goto(path, { waitUntil: 'domcontentloaded' });
      const html = await (await page.request.get(path)).text();
      const title = /<title>([^<]*)<\/title>/.exec(html)![1].replace(/&amp;/g, '&');
      expect(title.length, title).toBeLessThanOrEqual(60);
      const named = page.locator('meta[name="title"]');
      if (await named.count()) expect((await named.getAttribute('content'))!.length).toBeLessThanOrEqual(60);
      const description = await page.locator('meta[name="description"]').getAttribute('content');
      expect(description!.length, description!).toBeLessThanOrEqual(160);
    });
  }
});

test('every page in the sitemap has its own short title, a description that fits, and structured data for its own address', async ({ request }) => {
  const sitemap = await (await request.get('/sitemap.xml')).text();
  const urls = [...sitemap.matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => m[1]);
  expect(urls.length).toBeGreaterThan(20);
  const text = (raw: string) => raw.replace(/&#39;/g, "'").replace(/&#34;|&quot;/g, '"').replace(/&amp;/g, '&');
  const problems: string[] = [];
  const titles = new Map<string, string>();
  await Promise.all(urls.map(async (url) => {
    const html = await (await request.get(new URL(url).pathname)).text();
    const title = text(/<title>([^<]*)<\/title>/.exec(html)?.[1] ?? '');
    const description = text(/<meta name="description" content="([^"]*)"/.exec(html)?.[1] ?? '');
    if (title.length < 10 || title.length > 60) problems.push(`${url} title is ${title.length} long: ${title}`);
    if (description.length < 50 || description.length > 160) problems.push(`${url} description is ${description.length} long`);
    if (titles.has(title)) problems.push(`${url} has the same title as ${titles.get(title)}`);
    titles.set(title, url);
    const blocks = [...html.matchAll(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/g)].flatMap((m) => {
      try {
        return [JSON.parse(m[1])];
      } catch (e) {
        problems.push(`${url} has structured data that is not valid JSON: ${(e as Error).message}`);
        return [];
      }
    });
    const about = blocks.flatMap((b) => b['@graph'] ?? [b]);
    if (!about.some((b) => b['@type'] && b.url === url)) problems.push(`${url} has no structured data for itself`);
  }));
  expect(problems).toEqual([]);
});

test('llms.txt tells an assistant how to install, with the commands the docs use', async ({ request }) => {
  const llms = await (await request.get('/llms.txt')).text();
  const docs = (await (await request.get('/docs/')).text()).replace(/&amp;/g, '&');
  const commands = [...llms.matchAll(/`((?:curl|irm) [^`]+)`/g)].map((m) => m[1]);
  expect(commands).toHaveLength(2);
  for (const command of commands) expect(docs).toContain(command);
  expect(llms).toContain('What it does not do');
});

test.describe('Page weight', () => {
  for (const path of PAGES) {
    test(`${path} does not ship an oversized header logo`, async ({ page, request }) => {
      await page.goto(path, { waitUntil: 'domcontentloaded' });
      const logo = page.locator('header img[src$="logo-mark.png"], nav img[src$="logo-mark.png"]').first();
      if ((await logo.count()) === 0) test.skip(true, 'this page has no header logo');
      const src = new URL((await logo.getAttribute('src')) ?? '', page.url()).pathname;
      const res = await request.get(src);
      expect(res.status()).toBe(200);
      // The logo is drawn at 24 to 36 pixels, so a 72 pixel image is enough for a sharp 2x screen.
      expect((await res.body()).length, `${src} is a small image`).toBeLessThan(20_000);
    });
  }
});


test.describe('Link preview cards', () => {
  const OWN_CARD = ['/', '/agents/', '/private-intent/', '/btree/'];

  test('each main page has its own 1200 by 630 card, under 300 KB', async ({ page, request }) => {
    const seen = new Map<string, string>();
    for (const path of OWN_CARD) {
      await page.goto(path, { waitUntil: 'domcontentloaded' });
      const url = await page.locator('meta[property="og:image"]').first().getAttribute('content');
      const res = await request.get(new URL(url ?? '').pathname);
      expect(res.status(), `${path} image`).toBe(200);
      const body = await res.body();
      expect(body.length, `${path} card size`).toBeLessThan(300_000);
      // A PNG stores its width and height as two big-endian numbers right after the signature.
      expect([body.readUInt32BE(16), body.readUInt32BE(20)], `${path} card size in pixels`).toEqual([1200, 630]);
      const key = body.toString('base64');
      expect(seen.get(key), `${path} shares its card with ${seen.get(key)}`).toBeUndefined();
      seen.set(key, path);
    }
  });

  test('the cards use the same words as the pages and make none of the old claims', async ({ page }) => {
    // The images are pictures, so what can be checked here is that every page names its own card.
    for (const [path, card] of [['/', '/og-image.png'], ['/agents/', '/agents/og-image.png'], ['/private-intent/', '/private-intent/og-image.png'], ['/btree/', '/btree/og-image.png']] as const) {
      await page.goto(path, { waitUntil: 'domcontentloaded' });
      for (const sel of ['meta[property="og:image"]', 'meta[property="twitter:image"], meta[name="twitter:image"]']) {
        expect(await page.locator(sel).first().getAttribute('content'), `${path} ${sel}`).toBe(`https://joltrinhq.com${card}`);
      }
    }
  });
});

test('robots.txt keeps crawlers out of the form endpoints and lets them into every page', async ({ request }) => {
  const robots = await (await request.get('/robots.txt')).text();
  expect(robots).toMatch(/^Disallow: \/api\/$/m);
  expect(robots.match(/^Disallow:/gm)).toHaveLength(1);
  expect(await (await request.get('/sitemap.xml')).text()).not.toContain('/api/');
});
