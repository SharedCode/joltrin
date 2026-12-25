import { test, expect } from '@playwright/test';

async function fill(page, v: Record<string, string>) {
  for (const [id, value] of Object.entries(v)) await page.locator('#' + id).fill(value);
}

test.describe('Pilot worksheet', () => {
  test('stays empty until every number is entered, then shows the arithmetic', async ({ page }) => {
    await page.goto('/pilot/', { waitUntil: 'domcontentloaded' });
    await expect(page.locator('#result')).toBeHidden();
    await fill(page, { decisions: '200', blocked: '10', days: '15', share: '20', cost: '5000' });
    await expect(page.locator('#result')).toBeHidden();
    await fill(page, { adopt: '1000' });
    await expect(page.locator('#result')).toBeVisible();
    await expect(page.locator('#o-rate')).toHaveText('5% of 200 decisions');
    await expect(page.locator('#o-month')).toHaveText('20');
    await expect(page.locator('#o-inc')).toHaveText('4');
    await expect(page.locator('#o-usd')).toHaveText('$20,000');
    await expect(page.locator('#o-net')).toContainText('$19,000 more than it costs');
  });

  test('says when it costs more than it saves', async ({ page }) => {
    await page.goto('/pilot/', { waitUntil: 'domcontentloaded' });
    await fill(page, { decisions: '100', blocked: '1', days: '30', share: '10', cost: '100', adopt: '5000' });
    await expect(page.locator('#o-net')).toContainText('less than it costs');
  });

  test('rejects impossible input with a message and no result', async ({ page }) => {
    await page.goto('/pilot/', { waitUntil: 'domcontentloaded' });
    await fill(page, { decisions: '10', blocked: '11', days: '7', share: '50', cost: '10', adopt: '10' });
    await expect(page.locator('#error')).toContainText('cannot be more than decisions');
    await expect(page.locator('#blocked')).toHaveAttribute('aria-invalid', 'true');
    await expect(page.locator('#result')).toBeHidden();
    await fill(page, { blocked: '5', share: '120' });
    await expect(page.locator('#error')).toContainText('between 0 and 100');
    await fill(page, { share: '-1' });
    await expect(page.locator('#error')).toContainText('zero or more');
  });

  test('has no built-in numbers in the fields and is listed in the sitemap', async ({ page, request }) => {
    await page.goto('/pilot/', { waitUntil: 'domcontentloaded' });
    for (const id of ['decisions', 'blocked', 'days', 'share', 'cost', 'adopt']) {
      await expect(page.locator('#' + id)).toHaveValue('');
    }
    const res = await request.get('/sitemap.xml');
    expect(await res.text()).toContain('https://joltrinhq.com/pilot/');
  });

  // The page used to name two settings that the installed hook does not read, so
  // a pilot refused commands and counted nothing.
  test('the commands start a pilot, read it and end it', async ({ page }) => {
    await page.goto('/pilot/', { waitUntil: 'domcontentloaded' });
    const start = await page.locator('#c-start').innerText();
    expect(start).toContain('| JOLTRIN_NO_SETUP=1 sh'); // plain install turns refusing on
    expect(start).toMatch(/~\/\.joltrin\/bin\/sop-mcp-server setup --observe$/);
    await expect(page.locator('#c-report')).toHaveText('~/.joltrin/bin/sop-mcp-server report');
    await expect(page.locator('#c-on')).toHaveText('~/.joltrin/bin/sop-mcp-server setup');
    await expect(page.locator('main')).not.toContainText('SOP_MODE');
  });

  test('the pasted report fills in the counts', async ({ page }) => {
    await page.goto('/pilot/', { waitUntil: 'domcontentloaded' });
    await page.locator('#paste').fill('Decisions: 40 across 6 traces\n  allowed:  28\n  would have been blocked (observe mode): 12\n\nRules that fired:\n    12  precondition');
    await expect(page.locator('#pasted')).toContainText('12 of 40 would have been refused');
    await expect(page.locator('#decisions')).toHaveValue('40');
    await expect(page.locator('#blocked')).toHaveValue('12');
    await page.locator('#paste').fill('Decisions: 3 across 1 traces\n  allowed:  3');
    await expect(page.locator('#blocked')).toHaveValue('0');
    await page.locator('#paste').fill('{"decisions": 9, "observed": 2}');
    await expect(page.locator('#blocked')).toHaveValue('2');
    await page.locator('#paste').fill('sop-mcp-server report: nothing counted yet.');
    await expect(page.locator('#pasted')).toContainText('No counts found');
    await expect(page.locator('#blocked')).toHaveValue('2');
  });

  test('follows light and dark, and fits a phone', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 800 });
    const bg: string[] = [];
    for (const colorScheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme });
      await page.goto('/pilot/', { waitUntil: 'domcontentloaded' });
      await page.locator('summary').click();
      bg.push(await page.evaluate(() => getComputedStyle(document.body).backgroundColor));
      expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
    }
    expect(bg).toEqual(['rgb(244, 245, 248)', 'rgb(7, 9, 14)']);
  });

  for (const [name, clipboard] of [['refused', 'rejects'], ['missing', 'none']] as const) {
    test(`Copy selects the command when the clipboard is ${name}`, async ({ page }) => {
      const errors: string[] = [];
      page.on('pageerror', (e) => errors.push(e.message));
      await page.addInitScript((mode) => {
        const value = mode === 'none' ? undefined : { writeText: () => Promise.reject(new Error('denied')) };
        Object.defineProperty(navigator, 'clipboard', { value, configurable: true });
      }, clipboard);
      await page.goto('/pilot/', { waitUntil: 'domcontentloaded' });
      const button = page.locator('[data-copy="c-report"]');
      await button.click();
      await expect(button).toHaveText('Selected');
      expect(await page.evaluate(() => String(getSelection()))).toContain('sop-mcp-server report');
      expect(errors).toEqual([]);
    });
  }
});
