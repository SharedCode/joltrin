import { test, expect } from '@playwright/test';
import type { Page } from '@playwright/test';
import { nextFrames } from './helpers/wasm-lifecycle';

// Scroll the whole page in about twelve steps instead of one jump of a fixed size. The cues play as sections
// reveal, and a fixed 4000px jump stopped reaching them in WebKit once the page got taller. A step per 500px was
// too slow on CI runners and ran into the 60 second test timeout.
async function scrollThrough(page: Page) {
  const height = await page.evaluate(() => document.documentElement.scrollHeight);
  const step = Math.max(900, Math.ceil(height / 12));
  const stops: number[] = [];
  for (let y = 0; y < height; y += step) stops.push(y);
  stops.push(height); // always finish at the very bottom, so the last section reveals too
  for (const top of stops) {
    await page.evaluate((y) => window.scrollTo(0, y), top);
    // Two rendered frames per stop. nextFrames(page, frames = 5) in ./helpers/wasm-lifecycle takes the count as its second
    // argument, and the default of five took about 5s per stop on a CI WebKit runner and hit the test timeout.
    await nextFrames(page, 2);
  }
}

// Clicks "Next: ..." under the demo, a button the demo script in demos/index.html makes.
// It starts the next session, and its first line plays a sound at once.
const nextSession = (page: Page) => page.locator('#demo').getByRole('button', { name: /^Next: / }).click();

/**
 * The demo's sound is on by default and can be turned off. It plays
 * when the demo blocks and allows and stays silent once switched off.
 */
test.describe('Demo sound toggle', () => {
  test.beforeEach(async ({ page }) => {
    await page.addInitScript(() => {
      (window as any).__oscillators = 0;
      (window as any).__lastPress = -1e9;
      ['pointerdown', 'keydown', 'touchstart'].forEach((ev) =>
        window.addEventListener(ev, (e) => { if (e.isTrusted) (window as any).__lastPress = performance.now(); }, true));
      const Real = window.AudioContext;
      // Suspended until resume() is called right after a real press, like a browser with the default autoplay policy.
      class Counting extends Real {
        unlocked = false;
        get state() {
          return (this.unlocked ? 'running' : 'suspended') as AudioContextState;
        }
        resume() {
          if (performance.now() - (window as any).__lastPress > 5000) return Promise.resolve();
          this.unlocked = true;
          this.dispatchEvent(new Event('statechange'));
          return Promise.resolve();
        }
        createOscillator() {
          (window as any).__oscillators += 1;
          return super.createOscillator();
        }
      }
      (window as any).AudioContext = Counting;
    });
    await page.goto('/demos/', { waitUntil: 'domcontentloaded' });
  });

  test('starts on and switches off and on', async ({ page }) => {
    const toggle = page.locator('.sound-toggle');
    // Nothing has unlocked audio yet, so the banner must not claim sound is playing.
    await expect(toggle).toHaveText('Tap for sound');
    await expect(toggle).toHaveAttribute('aria-pressed', 'false');
    await toggle.click();
    await expect(toggle).toHaveText('Sound on');
    await expect(toggle).toHaveAttribute('aria-pressed', 'true');
    await toggle.click();
    await expect(toggle).toHaveText('Sound off');
    await expect(toggle).toHaveAttribute('aria-pressed', 'false');
    await toggle.click();
    await expect(toggle).toHaveText('Sound on');
  });

  test('plays after the first gesture, and is silent once switched off', async ({ page }) => {
    // Walks the whole page three times. A CI WebKit runner renders slowly, so allow more than the 60 second default.
    test.setTimeout(150_000);
    const toggle = page.locator('.sound-toggle');
    // The first click is the gesture that lets the browser start audio. It must not turn sound off.
    await toggle.click();
    await expect(toggle).toHaveText('Sound on');
    await toggle.click();
    await expect(toggle).toHaveText('Sound off');
    await page.evaluate(() => { (window as any).__oscillators = 0; });
    await scrollThrough(page);
    await nextSession(page);
    await expect(page.locator('.gd-line.now')).toHaveCount(1);
    await nextFrames(page);
    expect(await page.evaluate(() => (window as any).__oscillators)).toBe(0);

    await toggle.click();
    await page.evaluate(() => { (window as any).__oscillators = 0; });
    await nextSession(page);
    await expect.poll(() => page.evaluate(() => (window as any).__oscillators)).toBeGreaterThan(0);
  });
});

test.describe('Demo sound under the browser autoplay policy', () => {
  test('first click on the banner unlocks audio and plays without a toggle', async ({ page }) => {
    // Walks the whole page three times. A CI WebKit runner renders slowly, so allow more than the 60 second default.
    test.setTimeout(150_000);
    await page.addInitScript(() => {
      (window as any).__oscillators = 0;
      const Real = window.AudioContext;
      // Like Chrome and Safari: suspended until resume() is called from a gesture.
      (window as any).__lastPress = -1e9;
      ['pointerdown', 'keydown', 'touchstart'].forEach((ev) =>
        window.addEventListener(ev, (e) => { if (e.isTrusted) (window as any).__lastPress = performance.now(); }, true));
      class Policy extends Real {
        unlocked = false;
        get state() {
          return (this.unlocked ? 'running' : 'suspended') as AudioContextState;
        }
        resume() {
          // Browsers refuse to start audio unless the page was just given a real click, tap or key press.
          if (performance.now() - (window as any).__lastPress > 5000) return Promise.resolve();
          this.unlocked = true;
          this.dispatchEvent(new Event('statechange'));
          return Promise.resolve();
        }
        createOscillator() {
          (window as any).__oscillators += 1;
          return super.createOscillator();
        }
      }
      (window as any).AudioContext = Policy;
    });
    await page.goto('/demos/', { waitUntil: 'domcontentloaded' });
    const toggle = page.locator('.sound-toggle');
    await expect(toggle).toHaveText('Tap for sound');
    // Scrolling is not a click, tap or key press, so the browser keeps audio locked.
    await scrollThrough(page);
    await page.locator('.gd-stage').scrollIntoViewIfNeeded();
    await expect(page.locator('.gd-line.now')).toHaveCount(1); // the demo is playing
    await nextFrames(page);
    expect(await page.evaluate(() => (window as any).__oscillators)).toBe(0);
    await toggle.click();
    await expect(toggle).toHaveText('Sound on');
    await page.evaluate(() => { (window as any).__oscillators = 0; });
    await nextSession(page);
    await expect.poll(() => page.evaluate(() => (window as any).__oscillators)).toBeGreaterThan(0);
  });

  test('a click anywhere on the page unlocks audio and the banner follows', async ({ page }) => {
    await page.addInitScript(() => {
      (window as any).__lastPress = -1e9;
      ['pointerdown', 'keydown', 'touchstart'].forEach((ev) =>
        window.addEventListener(ev, (e) => { if (e.isTrusted) (window as any).__lastPress = performance.now(); }, true));
      const Real = window.AudioContext;
      class Policy extends Real {
        unlocked = false;
        get state() {
          return (this.unlocked ? 'running' : 'suspended') as AudioContextState;
        }
        resume() {
          // Browsers refuse to start audio unless the page was just given a real click, tap or key press.
          if (performance.now() - (window as any).__lastPress > 5000) return Promise.resolve();
          this.unlocked = true;
          this.dispatchEvent(new Event('statechange'));
          return Promise.resolve();
        }
      }
      (window as any).AudioContext = Policy;
    });
    await page.goto('/demos/', { waitUntil: 'domcontentloaded' });
    const toggle = page.locator('.sound-toggle');
    await expect(toggle).toHaveText('Tap for sound');
    await page.getByRole('heading', { level: 1 }).click();
    await expect(toggle).toHaveText('Sound on');
  });
});

test.describe('Demo sound when the browser refuses audio', () => {
  test('stays silent and reports no error when resume() rejects', async ({ page }) => {
    // Walks the whole page three times. A CI WebKit runner renders slowly, so allow more than the 60 second default.
    test.setTimeout(150_000);
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.addInitScript(() => {
      (window as any).__oscillators = 0;
      const Real = window.AudioContext;
      class Refusing extends Real {
        get state() {
          return 'suspended' as AudioContextState;
        }
        resume() {
          return Promise.reject(new DOMException('Navigated away from page', 'InvalidStateError'));
        }
        createOscillator() {
          (window as any).__oscillators += 1;
          return super.createOscillator();
        }
      }
      (window as any).AudioContext = Refusing;
    });
    await page.goto('/demos/', { waitUntil: 'domcontentloaded' });
    await page.locator('.sound-toggle').click();
    await page.locator('.sound-toggle').click();
    await scrollThrough(page);
    await nextSession(page);
    await expect(page.locator('.gd-line.now')).toHaveCount(1);
    await nextFrames(page);
    expect(errors).toEqual([]);
    expect(await page.evaluate(() => (window as any).__oscillators)).toBe(0);
  });
});

test.describe('Sound button on a phone', () => {
  test.beforeEach(async ({ page }) => {
    // A browser that lets audio start as soon as resume() is called, so the first press unlocks it in every engine.
    await page.addInitScript(() => {
      const Real = window.AudioContext;
      class Unlockable extends Real {
        unlocked = false;
        get state() {
          return (this.unlocked ? 'running' : 'suspended') as AudioContextState;
        }
        resume() {
          this.unlocked = true;
          this.dispatchEvent(new Event('statechange'));
          return Promise.resolve();
        }
      }
      (window as any).AudioContext = Unlockable;
    });
    await page.setViewportSize({ width: 375, height: 800 });
    await page.goto('/demos/', { waitUntil: 'domcontentloaded' });
  });

  test('is a 44 pixel round button that keeps its words for screen readers', async ({ page }) => {
    const toggle = page.locator('.sound-toggle');
    await expect(toggle).toHaveText('Tap for sound');
    const box = await toggle.boundingBox();
    expect(box!.width).toBeGreaterThanOrEqual(43.5);
    expect(box!.height).toBeGreaterThanOrEqual(43.5);
    expect(box!.width).toBeLessThanOrEqual(48);
    // Its accessible name is the words, even though only the icon is drawn.
    await expect(page.getByRole('button', { name: 'Tap for sound' })).toBeVisible();
    await expect(toggle.locator('svg.si')).toBeVisible();
    const wordsBox = await toggle.locator('.st').boundingBox();
    expect(wordsBox!.width).toBeLessThanOrEqual(2);
  });

  for (const width of [320, 375, 430]) {
    test(`covers no text on a ${width}px phone, and sits with the other demo buttons`, async ({ page }) => {
      await page.setViewportSize({ width, height: 812 });
      await page.goto('/demos/', { waitUntil: 'load' });
      await expect(page.locator('.sound-toggle')).toBeVisible();
      await page.locator('.sound-toggle').scrollIntoViewIfNeeded();
      const covered = await page.evaluate(() => {
        const b = document.querySelector('.sound-toggle')!.getBoundingClientRect();
        const hits: string[] = [];
        const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
        for (let n = walk.nextNode(); n; n = walk.nextNode()) {
          const el = n.parentElement!;
          if (!n.textContent!.trim() || el.closest('.sound-toggle, script, style, .sr-only') || !el.checkVisibility()) continue;
          const range = document.createRange(); range.selectNodeContents(n);
          for (const r of range.getClientRects()) if (r.width > 1 && r.right > b.left && r.left < b.right && r.bottom > b.top && r.top < b.bottom) hits.push(n.textContent!.trim().slice(0, 40));
        }
        return hits;
      });
      expect(covered).toEqual([]);
      expect(await page.locator('.gd-bar .sound-toggle').count()).toBe(1);
    });
  }

  test('stays inside the demo bar on a phone', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto('/demos/', { waitUntil: 'domcontentloaded' });
    const box = (await page.locator('.sound-toggle').boundingBox())!;
    const bar = (await page.locator('.gd-bar').boundingBox())!;
    expect(box.x >= bar.x && box.x + box.width <= bar.x + bar.width).toBe(true);
  });

  test('shows the muted icon when sound is off', async ({ page }) => {
    const toggle = page.locator('.sound-toggle');
    await toggle.click();
    await expect(toggle).toHaveAttribute('data-s', 'on');
    await toggle.click();
    await expect(toggle).toHaveAttribute('data-s', 'off');
    await expect(toggle).toHaveText('Sound off');
    await expect(toggle.locator('.si-off')).toBeVisible();
  });
});

test.describe('Sound button on a wide screen', () => {
  test.use({ viewport: { width: 1440, height: 900 } });
  test('is a round icon beside the next button, not over it', async ({ page }) => {
    await page.goto('/demos/', { waitUntil: 'load' });
    const toggle = page.locator('.sound-toggle');
    await expect(toggle.locator('.si')).toBeVisible();
    await expect(toggle).toHaveAttribute('title', 'Play sounds');
    const box = (await toggle.boundingBox())!;
    const next = (await page.locator('.gd-bar [data-next]').boundingBox())!;
    expect(box.x + box.width).toBeLessThanOrEqual(next.x);
  });
});

