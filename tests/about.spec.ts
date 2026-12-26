import { test, expect } from '@playwright/test';

test.describe('About the founders', () => {
  test('names both founders under one page heading', async ({ page }) => {
    await page.goto('/about/', { waitUntil: 'domcontentloaded' });
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('The people behind Joltrin');
    await expect(page.getByRole('heading', { level: 2, name: 'Gerardo Recinto' })).toBeVisible();
    await expect(page.getByRole('heading', { level: 2, name: 'Gerard Louis Recinto' })).toBeVisible();
    await expect(page).toHaveTitle(/About the Founders/);
  });

  test('says who started Joltrin and who gave it the name', async ({ page }) => {
    await page.goto('/about/', { waitUntil: 'domcontentloaded' });
    await expect(page.locator('li', { has: page.getByText('July 2026', { exact: true }) }))
      .toContainText('Gerard starts Joltrin on top of that code, modernizes it, and changes the name to Joltrin that September.');
    await expect(page.locator('main')).not.toContainText(/Gerardo and Gerard start|Co-founded/);
    await expect(page.locator('.ab-person').first()).toContainText('Started Joltrin, modernized the codebase');
  });

  test('links to the public sources it cites and the jump links resolve', async ({ page }) => {
    await page.goto('/about/', { waitUntil: 'domcontentloaded' });
    await expect(page.locator('a[href="https://github.com/grecinto"]').first()).toBeVisible();
    for (const id of ['gerardo-recinto', 'gerard-louis-recinto']) {
      await expect(page.locator(`a[href="#${id}"]`)).toBeVisible();
      await expect(page.locator(`#${id}`)).toHaveCount(1);
    }
  });

  test('structured data lists two people and the copy has no em dashes', async ({ page }) => {
    await page.goto('/about/', { waitUntil: 'domcontentloaded' });
    const ld = JSON.parse(await page.locator('script[type="application/ld+json"]').innerText());
    expect(ld.about.map((p: { name: string }) => p.name)).toEqual(['Gerard Louis Recinto', 'Gerardo Recinto']);
    expect(await page.locator('main').innerText()).not.toContain('—');
  });

  test('does not publish a personal email address', async ({ page }) => {
    await page.goto('/about/', { waitUntil: 'domcontentloaded' });
    expect(await page.content()).not.toMatch(/@(gmail|yahoo|ucsd)\.[a-z]+/i);
  });

  test('has no horizontal scroll at 375px', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 800 });
    await page.goto('/about/', { waitUntil: 'domcontentloaded' });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  });

  test('lists what Gerard built beyond delivery', async ({ page }) => {
    await page.goto('/about/', { waitUntil: 'domcontentloaded' });
    await expect(page.getByRole('heading', { level: 3, name: 'What I built in Joltrin' })).toBeVisible();
    const text = await page.locator('main').innerText();
    for (const word of ['MCP server', 'A2A agent and bridge', 'Kubernetes admission gate']) expect(text).toContain(word);
  });

  test('names the languages and skills shown in the repository', async ({ page }) => {
    await page.goto('/about/', { waitUntil: 'domcontentloaded' });
    await expect(page.getByRole('heading', { level: 3, name: 'Languages and skills I use here' })).toBeVisible();
    const text = await page.locator('main').innerText();
    for (const word of ['Go', 'Rust', 'Python', 'multiprocessing', 'Kubernetes']) expect(text).toContain(word);
  });

  test('shows experience, selected work, and a save as PDF button', async ({ page }) => {
    await page.goto('/about/', { waitUntil: 'domcontentloaded' });
    await expect(page.locator('#experience')).toContainText('Senior Engineer, DevOps and Platform Engineering, Qualcomm');
    const cards = page.locator('#work .folio-card a');
    await expect(cards).toHaveCount(8);
    await expect(cards.filter({ hasText: 'Trace a pharmacy claim' })).toHaveAttribute('href', 'https://gerardrecinto.github.io/pbm-platform-lab/#try');
    await expect(cards.filter({ hasText: 'Medicare pricers' })).toHaveAttribute('href', /DSACMS\/MedicareClaimsPricerSource\/pulls/);
    for (const href of await cards.evaluateAll((els) => els.map((e) => (e as HTMLAnchorElement).href))) {
      expect(href).toMatch(/^https:\/\/(github\.com|gerardrecinto\.github\.io)\//);
    }
    await expect(page.locator('#work')).toContainText('Air-gap platform kit');
    await expect(page.locator('#save-pdf')).toBeVisible();
  });

  for (const [scheme, background, heading] of [['light', 'rgb(244, 245, 248)', 'rgb(24, 28, 36)'], ['dark', 'rgb(7, 9, 14)', 'rgb(255, 255, 255)']] as const) {
    test(`follows the ${scheme} setting like the homepage`, async ({ page }) => {
      await page.emulateMedia({ colorScheme: scheme });
      for (const path of ['/', '/compare/', '/demos/', '/pricing/', '/about/', '/pilot/', '/engine/']) {
        await page.goto(path, { waitUntil: 'domcontentloaded' });
        await expect(page.locator('body'), path).toHaveCSS('background-color', background);
        if (path !== '/') await expect(page.locator('h1'), path).toHaveCSS('color', heading);
      }
    });
  }

  test('the page that shares its stylesheet and has no light theme stays dark', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'light' });
    for (const path of ['/secure-agents/']) {
      await page.goto(path, { waitUntil: 'domcontentloaded' });
      await expect(page.locator('h1'), path).toHaveCSS('color', 'rgb(255, 255, 255)');
      await expect(page.locator('body'), path).toHaveCSS('background-color', 'rgb(7, 9, 14)');
    }
  });

  test('a click anywhere on a founder card goes to that founder', async ({ page }) => {
    await page.goto('/about/', { waitUntil: 'load' });
    const cards = page.locator('.ab-person');
    await expect(cards).toHaveCount(2);
    for (const [i, id] of ['gerard-louis-recinto', 'gerardo-recinto'].entries()) {
      await cards.nth(i).click({ position: { x: 8, y: 8 } });
      await expect(page).toHaveURL(new RegExp(`#${id}$`));
      await expect(page.locator(`#${id}`)).toBeInViewport();
      await page.goto('/about/', { waitUntil: 'load' });
    }
  });

  test('the saved PDF opens on a name and leaves out the page furniture', async ({ page }) => {
    await page.goto('/about/', { waitUntil: 'load' });
    await page.emulateMedia({ media: 'print' });
    await expect(page.getByRole('heading', { level: 2, name: 'Gerard Louis Recinto' })).toBeVisible();
    await expect(page.locator('#experience')).toBeVisible();
    for (const gone of ['#page-title', '#story', '#next', 'body > header', '#save-pdf']) await expect(page.locator(gone), gone).toBeHidden();
  });

  for (const [path, list] of [['/about/', '.ab-people'], ['/', '#founders ul']]) {
    for (const width of [320, 390, 768, 1440]) {
      test(`${path} shows Gerard on the left and Gerardo on the right, same size and level, at ${width}px`, async ({ page }) => {
        await page.setViewportSize({ width, height: 900 });
        await page.goto(path, { waitUntil: 'domcontentloaded' });
        const photos = page.locator(`${list} img`);
        await expect(photos).toHaveCount(2);
        await photos.first().scrollIntoViewIfNeeded();
        const [left, right] = await photos.evaluateAll((els) => els.map((e) => { const r = e.getBoundingClientRect(); return { src: e.getAttribute('src'), x: r.left, y: Math.round(r.top), w: Math.round(r.width), h: Math.round(r.height) }; }));
        expect(left.src).toContain('gerard-louis-recinto.jpg');
        expect(right.src).toContain('gerardo-recinto.jpg');
        expect(left.x + left.w).toBeLessThan(right.x);
        expect([right.y, right.w, right.h]).toEqual([left.y, left.w, left.w]);
        expect(left.w).toBeGreaterThanOrEqual(100);
        expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
      });
    }
  }

  test('shows a photo of each founder', async ({ page }) => {
    await page.goto('/about/', { waitUntil: 'load' });
    for (const name of ['Gerardo Recinto', 'Gerard Louis Recinto']) {
      const photo = page.getByRole('img', { name, exact: true });
      await expect(photo).toHaveCount(1);
      expect(await photo.evaluate((e) => (e as HTMLImageElement).naturalWidth)).toBeGreaterThanOrEqual(300);
    }
  });
});
