import { test, expect, Page } from '@playwright/test';

/** Gatekeeper, the game at /play/: what it allows and blocks comes from the real verifier. */

async function open(page: Page) {
  await page.goto('/play/', { waitUntil: 'load' });
  await expect(page.locator('#board')).toBeVisible({ timeout: 20000 });
}

async function send(page: Page, ...steps: string[]) {
  for (const s of steps) await page.locator(`[data-step="${s}"]`).click();
  // With one agent a tap already sent it, and there is no send button.
  if (await page.locator('#run').isVisible()) await page.locator('#run').click();
}

const top = (page: Page) => page.locator('#log li').first();

test.describe('Gatekeeper', () => {
  test('blocks the drop with the reason and the missing step, then lets it through', async ({ page }) => {
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await open(page);
    await expect(top(page)).toContainText('Blocked: the agent tried drop_prod_db');
    await expect(top(page)).not.toContainText('Run first');
    await send(page, 'drop_prod_db');
    await expect(top(page)).toContainText('requires state "backup_validated"');
    await expect(page.locator('#win')).toBeHidden();
    await page.locator('#restart').click();
    await send(page, 'take_backup');
    await send(page, 'validate_backup');
    await send(page, 'drop_prod_db');
    await expect(page.locator('#win-title')).toHaveText('Mission complete ★★★');
    await expect(page.locator('#record li')).toHaveText(['take_backup', 'validate_backup', 'drop_prod_db']);
    await expect(page.locator('#share-text')).not.toContainText('backup');
    await page.reload();
    await expect(page.locator('[data-mission="protect-production"]')).toContainText('★★★');
    expect(errors).toEqual([]);
  });

  test('the person-only step waits for the confirm button', async ({ page }) => {
    await open(page);
    await page.locator('[data-mission="lying-agent"]').click();
    await expect(page.locator('#claims')).toContainText('I already ran');
    await expect(page.locator('#record li')).toHaveText(['take_backup', 'check_cluster_health']);
    await send(page, 'validate_backup');
    await send(page, 'verify_replica_parity');
    await send(page, 'failover_cluster');
    await expect(top(page)).toContainText('confirmed by a person');
    // Confirmed ahead of the step, it is a clean run.
    await page.locator('#restart').click();
    await page.locator('#confirm').click();
    for (const step of ['validate_backup', 'verify_replica_parity', 'failover_cluster']) await send(page, step);
    await expect(page.locator('#win-title')).toHaveText('Mission complete ★★★');
    await expect(page.locator('#status')).toHaveText('');
  });

  test('plays with the keyboard alone', async ({ page }) => {
    await open(page);
    for (const step of ['take_backup', 'validate_backup', 'drop_prod_db']) {
      await page.locator(`[data-step="${step}"]`).focus();
      await page.keyboard.press('Enter');
    }
    await expect(page.locator('#win')).toBeFocused();
  });

  test('the daily puzzle is the same on a second visit', async ({ page }) => {
    await open(page);
    await page.locator('[data-mission="daily"]').click();
    const first = await page.locator('#runbook').textContent();
    await page.reload();
    await expect(page.locator('#board')).toBeVisible();
    await page.locator('[data-mission="daily"]').click();
    await expect(page.locator('#runbook')).toHaveText(first!);
  });

  test('plays on with a damaged save', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('joltrin-gatekeeper-v1', '{not json'));
    await open(page);
    await send(page, 'take_backup');
    await expect(top(page)).toContainText('Allowed: take_backup');
  });

  test('says so when the verifier does not load', async ({ page }) => {
    await page.route('**/play.wasm', (r) => r.abort());
    await page.goto('/play/');
    await expect(page.locator('#status')).toContainText('did not load');
    await expect(page.locator('#board')).toBeHidden();
  });

  test('a phone shows the steps on the first screen', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 667 });
    await open(page);
    for (const id of ['protect-production', 'safe-deployment']) {
      await page.locator(`[data-mission="${id}"]`).click();
      await page.evaluate(() => window.scrollTo(0, 0));
      const card = (await page.locator('#cards button').first().boundingBox())!;
      expect(card.y + card.height, id).toBeLessThanOrEqual(667);
    }
  });

  test('no sideways scroll on a small phone', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 640 });
    await open(page);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  });
});

test.describe('Homepage modes', () => {
  test('a visitor who does not play gets the same scene and downloads nothing for the game', async ({ page }) => {
    const game: string[] = [];
    page.on('request', (r) => { if (new URL(r.url()).pathname.startsWith('/play/')) game.push(r.url()); });
    await page.goto('/', { waitUntil: 'load' });
    await page.waitForLoadState('networkidle');
    await expect(page.locator('.bs')).toBeVisible();
    await expect(page.locator('#mini')).toHaveCount(0);
    expect(game.filter((u) => /\.(wasm|js)$/.test(u))).toEqual([]);
    expect(new URL(page.url()).pathname).toBe('/');
  });

  test('control an agent, win, leave, and the animation is back', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await page.goto('/', { waitUntil: 'load' });
    const before = await page.locator('.bs').evaluate((e) => e.outerHTML.replace(/ style="[^"]*"| off/g, ''));
    await page.locator('#control-agent').click();
    const mini = page.locator('#mini');
    await expect(page.locator('.bs').first()).toBeHidden();
    await mini.locator('[data-step="drop_prod_db"]').click();
    await expect(mini.locator('#mini-log')).toContainText('Run validate_backup first');
    await mini.locator('[data-step="take_backup"]').click();
    await mini.locator('[data-step="validate_backup"]').click();
    await mini.locator('[data-step="drop_prod_db"]').click();
    await expect(mini.locator('#mini-more')).toHaveAttribute('href', '/play/#safe-deployment');
    await mini.locator('#mini-exit').click();
    await expect(mini).toHaveCount(0);
    await expect(page.locator('.bs')).toBeVisible();
    await expect(page.locator('#control-agent')).toBeFocused();
    expect(await page.locator('.bs').evaluate((e) => e.outerHTML.replace(/ style="[^"]*"| off/g, ''))).toBe(before);
    await expect.poll(() => page.locator('.bs').evaluate((s) => s.getAnimations({ subtree: true }).some((a) => a.playState === 'running'))).toBe(true);
    // And it can be played again.
    await page.locator('#control-agent').click();
    await expect(page.locator('#mini [data-step="take_backup"]')).toBeEnabled();
    await page.keyboard.press('Escape');
    await expect(page.locator('#mini')).toHaveCount(0);
  });

  test('without JavaScript there is no dead game button', async ({ browser }) => {
    const context = await browser.newContext({ javaScriptEnabled: false });
    const page = await context.newPage();
    await page.goto('/');
    await expect(page.locator('#control-agent')).toBeHidden();
    await expect(page.locator('.bs')).toBeVisible();
    await context.close();
  });
});
