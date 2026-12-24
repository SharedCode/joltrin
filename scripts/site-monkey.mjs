// Site monkey: walks every page of a site at desktop and phone width, checks every
// link and #anchor, clicks buttons in a random order, and writes what broke.
//
//   node scripts/site-monkey.mjs [base-url]     (default https://joltrinhq.com/)
//
// Exit 0 means nothing broke, 1 means findings (see MONKEY_REPORT), 2 means the
// run itself failed. It only reads: every request that is not GET or HEAD is
// stopped, as are payment and analytics hosts, so a click can never file a
// ticket, start a checkout or count as a visitor. MONKEY_SEED repeats a run.
import { writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { chromium, devices } from '@playwright/test';

const BLOCKED = /(^|\.)(stripe\.com|plausible\.io)$/;
// Sites that answer bots with these are up, just unwilling.
const GONE = new Set([404, 410]);

export async function monkey(base, { seed = Date.now() % 100000, clicks = 15, maxPages = 100, external = true } = {}) {
  const origin = new URL(base).origin;
  const findings = new Set();
  const add = (kind, page, detail) => findings.add(`${kind} | ${page.replace(origin, '') || '/'} | ${detail}`);
  let state = seed;
  const random = () => (state = (state * 48271) % 2147483647) / 2147483647;

  const queue = [new URL(base).href];
  try {
    const xml = await (await fetch(new URL('sitemap.xml', base))).text();
    // The sitemap names the production host, so map its paths onto the site under test.
    for (const [, loc] of xml.matchAll(/<loc>([^<]+)<\/loc>/g)) queue.push(origin + new URL(loc).pathname);
  } catch { /* no sitemap: links alone still find the pages */ }

  const links = new Map(); // href -> page that carries it
  const seen = new Set();
  const browser = await chromium.launch();
  try {
    const profiles = [
      ['desktop', { viewport: { width: 1440, height: 900 } }],
      ['phone', devices['Pixel 5']],
    ];
    const contexts = [];
    for (const [name, options] of profiles) {
      const context = await browser.newContext(options);
      await context.route('**/*', (route) => {
        const request = route.request();
        const safe = ['GET', 'HEAD'].includes(request.method()) && !BLOCKED.test(new URL(request.url()).hostname);
        return safe ? route.continue() : route.abort();
      });
      contexts.push([name, context]);
    }

    while (queue.length && seen.size < maxPages) {
      const url = queue.shift();
      if (seen.has(url)) continue;
      seen.add(url);
      for (const [profile, context] of contexts) {
        const page = await context.newPage();
        page.on('popup', (popup) => popup.close().catch(() => {}));
        let step = 'on load';
        page.on('pageerror', (error) => add('script error', url, `${profile}, ${step}: ${error.message.split('\n')[0]}`));
        page.on('dialog', (dialog) => dialog.dismiss().catch(() => {}));
        page.on('response', (response) => {
          if (response.status() >= 400 && response.url().startsWith(origin)) {
            add('bad response', url, `${response.status()} ${response.url().replace(origin, '')}`);
          }
        });
        try {
          await page.goto(url, { waitUntil: 'load', timeout: 30000 });
          await page.waitForTimeout(500);
          const info = await page.evaluate(() => ({
            hrefs: [...document.querySelectorAll('a[href]')].map((a) => a.href),
            title: document.title.trim(),
            wide: document.documentElement.scrollWidth - document.documentElement.clientWidth,
          }));
          if (!info.title) add('no title', url, profile);
          if (info.wide > 1) add('sideways scroll', url, `${profile}: ${info.wide}px too wide`);
          for (const href of info.hrefs) {
            if (!/^https?:/.test(href)) continue;
            const link = new URL(href);
            if (['localhost', '127.0.0.1'].includes(link.hostname) && link.origin !== origin) continue;
            if (!links.has(href)) links.set(href, url);
            const plain = link.origin + link.pathname;
            if (link.origin === origin && !/\.[a-z0-9]{2,5}$/i.test(link.pathname)) queue.push(plain);
          }

          const buttons = page.locator('button:visible, summary:visible, [role="tab"]:visible');
          const order = [...Array(await buttons.count()).keys()].sort(() => random() - 0.5).slice(0, clicks);
          for (const i of order) {
            const button = buttons.nth(i);
            const label = (await button.innerText({ timeout: 500 }).catch(() => '')).trim().slice(0, 40) || `button ${i}`;
            step = `after clicking "${label}"`;
            // A click that fails because something covers the button is normal here.
            await button.click({ timeout: 1000 }).catch(() => {});
            await page.waitForTimeout(100);
            if (new URL(page.url()).pathname !== new URL(url).pathname) {
              await page.goto(url, { timeout: 30000 });
              continue;
            }
            // Not innerWidth: on a phone it grows with the content, so it hides the problem.
            const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
            if (wide > 1 && info.wide <= 1) add('sideways scroll', url, `${profile}, ${step}`);
          }
        } catch (error) {
          add('page failed', url, `${profile}: ${error.message.split('\n')[0]}`);
        }
        await page.close();
      }
    }
  } finally {
    await browser.close();
  }

  const bodies = new Map(); // fetch each target once, however many anchors point at it
  const get = (target) => {
    if (!bodies.has(target)) {
      bodies.set(target, (async () => {
        for (let attempt = 1; ; attempt++) {
          try {
            const response = await fetch(target, { signal: AbortSignal.timeout(20000) });
            return { status: response.status, body: await response.text() };
          } catch (error) {
            if (attempt === 3) return { status: 0, body: '' };
          }
        }
      })());
    }
    return bodies.get(target);
  };
  for (const [href, from] of links) {
    const link = new URL(href);
    const ours = link.origin === origin;
    if (!ours && !external) continue;
    const { status, body } = await get(link.origin + link.pathname + link.search);
    if (ours ? status === 0 || status >= 400 : GONE.has(status)) {
      add('broken link', from, `${status || 'no answer'} ${href}`);
    } else if (ours && link.hash.length > 1) {
      const id = decodeURIComponent(link.hash.slice(1));
      // Ids that only script creates are written as '#id' or id = '…' somewhere in the page.
      // Plain string checks, so nothing from a URL is ever read as a pattern.
      const written = [`id="${id}"`, `id='${id}'`, `id=${id} `, `id=${id}>`, `name="${id}"`, `"${id}"`, `'${id}'`, `#${id}"`, `#${id}'`];
      if (!written.some((form) => body.includes(form))) add('missing anchor', from, href);
    }
  }
  return { seed, pages: seen.size, links: links.size, findings: [...findings].sort() };
}

export function report({ seed, pages, links, findings }, base) {
  const head = `The nightly site monkey checked ${pages} pages and ${links} links on ${base} and found ${findings.length} problem(s).`;
  // A code block keeps page text from mentioning people or closing other issues.
  const list = findings.slice(0, 100).join('\n').replaceAll('```', "'''");
  return `${head}\n\n\`\`\`\n${list || 'none'}\n\`\`\`\n\nRepeat this run: \`MONKEY_SEED=${seed} node scripts/site-monkey.mjs ${base}\`\n`;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const base = process.argv[2] || 'https://joltrinhq.com/';
  try {
    const result = await monkey(base, { seed: Number(process.env.MONKEY_SEED) || undefined });
    const text = report(result, base);
    console.log(text);
    if (process.env.MONKEY_REPORT) writeFileSync(process.env.MONKEY_REPORT, text);
    // A run that reached almost nothing proves nothing, so it must not count as clean.
    if (result.pages < 5) process.exit(2);
    process.exit(result.findings.length ? 1 : 0);
  } catch (error) {
    console.error(error);
    process.exit(2);
  }
}
