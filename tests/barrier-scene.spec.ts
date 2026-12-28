import { test, expect, Page } from '@playwright/test';

/**
 * The barrier scene in the homepage hero: small agent figures walk toward a gate, and the one marked
 * risky is held until the earlier receipts are recorded. It is the picture of the product, so the sign on the
 * gate must match what the gate does. The rest is decoration, so these tests check what a
 * visitor must never lose to it: no errors, no sideways scroll, no stolen clicks, no motion for people
 * who ask for less, text that stays readable, and a page that still works with scripts off.
 */

const SCENE = '.bs';

// Only these properties may animate in the scene, so it never triggers layout.
const COMPOSITOR_ONLY = new Set(['transform', 'opacity', 'offset', 'easing', 'composite', 'computedOffset']);

async function sceneAnimations(page: Page) {
  return page.locator(SCENE).evaluate((scene) => {
    return scene.getAnimations({ subtree: true }).map((a) => ({
      state: a.playState,
      props: Object.keys((a.effect as KeyframeEffect).getKeyframes().reduce((acc, k) => ({ ...acc, ...k }), {})),
    }));
  });
}

test.describe('Hero barrier scene', () => {
  test('renders with no console errors or page errors from the site', async ({ page }) => {
    const problems: string[] = [];
    page.on('pageerror', (err) => problems.push(`pageerror: ${err.message}`));
    page.on('console', (msg) => {
      // A third-party host that is unreachable in the test run logs a failed load; only the site's own files count.
      if (msg.type() === 'error' && (msg.location().url || '').includes('127.0.0.1')) problems.push(`console: ${msg.text()}`);
    });
    await page.goto('/', { waitUntil: 'load' });
    await expect(page.locator(SCENE)).toHaveCount(1);
    await page.waitForLoadState('networkidle');
    expect(problems).toEqual([]);
  });

  test('is hidden from assistive tech, holds nothing to click or focus, and loads nothing', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const scene = page.locator(SCENE);
    await expect(scene).toHaveAttribute('aria-hidden', 'true');
    const facts = await page.locator(SCENE).evaluate((s) => {
      const svgs = [...s.querySelectorAll('svg')];
      return {
        svgsHidden: svgs.length === 2 && svgs.every((e) => e.getAttribute('aria-hidden') === 'true' && e.getAttribute('focusable') === 'false'),
        pointer: getComputedStyle(s).pointerEvents,
        focusable: s.querySelectorAll('a, button, input, select, textarea, [tabindex]').length,
        external: /https?:|<image|<script|<iframe|<use|<img/i.test(s.outerHTML),
        animated: [...s.querySelectorAll('[data-px]')].length,
      };
    });
    expect(facts.svgsHidden).toBe(true);
    expect(facts.pointer).toBe('none');
    expect(facts.focusable).toBe(0);
    expect(facts.external, 'the scene is inline vector shapes only').toBe(false);
    expect(facts.animated).toBeGreaterThan(0);
  });

  test('a click or tap on the scene reaches the page behind it', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    await page.locator(SCENE).scrollIntoViewIfNeeded();
    const hit = await page.locator(SCENE).evaluate((scene, sel) => {
      const r = scene.getBoundingClientRect();
      const el = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
      return { insideScene: !!el && !!el.closest(sel), tag: el?.tagName };
    }, SCENE);
    expect(hit.insideScene, `the point is over ${hit.tag}, not the scene`).toBe(false);
  });

  for (const vp of [{ width: 375, height: 812 }, { width: 1440, height: 900 }]) {
    test(`no sideways scroll and a fixed height at ${vp.width}px`, async ({ page }) => {
      await page.setViewportSize(vp);
      await page.goto('/', { waitUntil: 'load' });
      const before = await page.locator(SCENE).boundingBox();
      // Jump half way through the 36 s loop instead of waiting for it.
      await page.locator(SCENE).evaluate((scene) => scene.getAnimations({ subtree: true }).forEach((a) => { a.currentTime = 18000; }));
      const after = await page.locator(SCENE).boundingBox();
      expect(after!.height, 'the scene does not change size as it plays').toBe(before!.height);
      expect(after!.x).toBeGreaterThanOrEqual(-0.5);
      expect(after!.x + after!.width).toBeLessThanOrEqual(vp.width + 0.5);
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      expect(overflow).toBeLessThanOrEqual(0);
    });
  }

  test('the loop runs from CSS alone and animates only transform and opacity', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await page.goto('/', { waitUntil: 'load' });
    const anims = await sceneAnimations(page);
    expect(anims.length, 'figures, gate and glyphs are animated').toBeGreaterThan(20);
    expect(anims.filter((a) => a.state === 'running').length).toBeGreaterThan(20);
    const stray = anims.flatMap((a) => a.props).filter((p) => !COMPOSITOR_ONLY.has(p));
    expect(stray, 'nothing but transform and opacity animates').toEqual([]);
  });

  test('reduced motion shows one still frame and runs no animation', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.goto('/', { waitUntil: 'load' });
    expect(await sceneAnimations(page)).toEqual([]);
    const still = await page.locator(SCENE).evaluate((s) => {
      const r = s.getBoundingClientRect();
      return {
        height: r.height,
        figures: s.querySelectorAll('.mv').length,
        gate: !!s.querySelector('.gt'),
        parallax: [...s.querySelectorAll('[data-px]')].filter((e) => (e as SVGElement).style.transform).length,
        classes: s.className,
      };
    });
    expect(still.height).toBeGreaterThan(100);
    expect(still.figures).toBeGreaterThanOrEqual(8);
    expect(still.gate).toBe(true);
    expect(still.parallax, 'no scroll drift either').toBe(0);
    await page.evaluate(() => window.scrollTo(0, 600));
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
    expect(await sceneAnimations(page)).toEqual([]);
  });

  test('still renders, and still plays, with JavaScript off', async ({ browser }) => {
    const context = await browser.newContext({ javaScriptEnabled: false, reducedMotion: 'no-preference', viewport: { width: 1440, height: 900 } });
    const page = await context.newPage();
    await page.goto('/', { waitUntil: 'load' });
    await expect(page.getByRole('heading', { level: 1 })).toContainText(/stop unsafe ai actions/i);
    const box = await page.locator(SCENE).boundingBox();
    expect(box!.height).toBeGreaterThan(100);
    expect(await sceneAnimations(page)).not.toHaveLength(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
    await context.close();
  });

  test('the sign, the gate, the receipts and the agent tell the same story at every step', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await page.goto('/', { waitUntil: 'load' });
    // Freeze the 36 s loop at one point and read what a visitor sees there.
    const at = (point: number) => page.locator(SCENE).evaluate((scene, t) => {
      for (const a of scene.getAnimations({ subtree: true })) {
        const { duration, delay } = a.effect!.getTiming();
        a.pause();
        if (duration === 36000) a.currentTime = delay! + 36000 + t * 36000;
      }
      const seen = (sel: string) => parseFloat(getComputedStyle(scene.querySelector(sel)!).opacity) > 0.5;
      return {
        sign: [...scene.querySelectorAll('.bs-say span')].filter((e) => parseFloat(getComputedStyle(e).opacity) > 0.5).map((e) => e.textContent!.split(':')[0]),
        gateSolid: parseFloat(getComputedStyle(scene.querySelector('.gf')!).opacity) >= 0.5,
        receipts: ['.p1', '.p2'].filter(seen).length,
        agentGreen: seen('.oka'),
        warning: seen('.mk'),
      };
    }, point);
    expect(await at(0.10)).toEqual({ sign: ['Rule'], gateSolid: false, receipts: 0, agentGreen: false, warning: false });
    expect(await at(0.30)).toEqual({ sign: ['Blocked'], gateSolid: true, receipts: 1, agentGreen: false, warning: true });
    expect(await at(0.38)).toEqual({ sign: ['Blocked'], gateSolid: true, receipts: 1, agentGreen: false, warning: true });
    expect(await at(0.43)).toEqual({ sign: ['Allowed'], gateSolid: false, receipts: 2, agentGreen: true, warning: false });
    expect(await at(0.52)).toEqual({ sign: ['Allowed'], gateSolid: false, receipts: 2, agentGreen: true, warning: false });
  });

  test('the green gate stays visible between stories, is solid while it blocks, and is gone while it is open', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await page.goto('/', { waitUntil: 'load' });
    const gate = await page.locator(SCENE).evaluate((scene) => {
      const bar = scene.querySelector('.gf')!;
      const [fade] = bar.getAnimations();
      fade.pause();
      return [0.1, 0.3, 0.44, 0.8].map((t) => {
        fade.currentTime = fade.effect!.getTiming().delay! + 36000 + t * 36000;
        return parseFloat(getComputedStyle(bar).opacity);
      });
    });
    const [rest, blocking, open, after] = gate;
    expect(rest).toBeGreaterThanOrEqual(0.25);
    expect(blocking).toBeGreaterThan(rest * 2);
    expect(open).toBe(0);
    expect(after).toBeCloseTo(rest, 2);
  });

  test('two signs are never on screen at once, and the change takes under a third of a second', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await page.goto('/', { waitUntil: 'load' });
    const { together, longestGap } = await page.locator(SCENE).evaluate((scene) => {
      const loop = scene.getAnimations({ subtree: true }).filter((a) => a.effect!.getTiming().duration === 36000);
      loop.forEach((a) => a.pause());
      const signs = [...scene.querySelectorAll('.bs-say span')];
      const together: number[] = [];
      let gap = 0, longestGap = 0;
      for (let t = 0; t < 36000; t += 30) {
        for (const a of loop) a.currentTime = a.effect!.getTiming().delay! + 36000 + t;
        const shown = signs.map((e) => parseFloat(getComputedStyle(e).opacity));
        if (shown.filter((o) => o > 0.02).length > 1) together.push(t);
        gap = Math.max(...shown) < 0.5 ? gap + 30 : 0;
        longestGap = Math.max(longestGap, gap);
      }
      return { together, longestGap };
    });
    expect(together, 'milliseconds into the loop with two signs showing').toEqual([]);
    expect(longestGap).toBeLessThan(330);
  });

  test('the still frame says Blocked, and screen readers get the story in one sentence', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.goto('/', { waitUntil: 'load' });
    const opacity = (n: number) => page.locator(`.bs-say .s${n}`).evaluate((e) => getComputedStyle(e).opacity);
    expect([await opacity(0), await opacity(1), await opacity(2)]).toEqual(['0', '1', '0']);
    await expect(page.locator('#start .sr-only', { hasText: 'Animation:' })).toContainText(/blocked .* until the backup is taken and checked/);
  });

  for (const vp of [{ width: 375, height: 812 }, { width: 1440, height: 900 }]) {
    test(`the whole scene is on the first screen at ${vp.width}px, and the sign fits`, async ({ page }) => {
      await page.setViewportSize(vp);
      await page.goto('/', { waitUntil: 'load' });
      const box = (await page.locator(SCENE).boundingBox())!;
      expect(box.y + box.height).toBeLessThanOrEqual(vp.height);
      for (const sign of await page.locator('.bs-say span').all()) {
        const b = (await sign.boundingBox())!;
        expect(b.x).toBeGreaterThanOrEqual(8);
        expect(b.x + b.width).toBeLessThanOrEqual(vp.width - 8);
      }
    });
  }

  for (const scheme of ['dark', 'light'] as const) {
    test(`every sign keeps WCAG AA contrast on its own background in ${scheme} mode`, async ({ page }) => {
      await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' });
      await page.goto('/', { waitUntil: 'load' });
      const ratios = await page.locator('.bs-say').evaluate((say) => {
        const parts = (c: string) => c.match(/[\d.]+/g)!.map(Number); // r, g, b and, when see-through, alpha
        const lum = (c: string) => parts(c).slice(0, 3).map((v) => v / 255).map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)).reduce((t, v, i) => t + v * [0.2126, 0.7152, 0.0722][i], 0);
        return [...say.querySelectorAll('span, b')].map((e) => {
          const colors = [getComputedStyle(e).color, getComputedStyle(e.closest('span')!).backgroundColor];
          const pair = colors.map(lum);
          return { text: e.textContent, solid: colors.every((c) => (parts(c)[3] ?? 1) === 1), ratio: (Math.max(...pair) + 0.05) / (Math.min(...pair) + 0.05) };
        });
      });
      expect(ratios).toHaveLength(6);
      expect(ratios.filter((r) => !r.solid), 'a see-through colour would make the ratio wrong').toEqual([]);
      expect(ratios.filter((r) => r.ratio < 4.5)).toEqual([]);
    });
  }

  test('pauses while off screen and resumes when it comes back', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await page.goto('/', { waitUntil: 'load' });
    await page.locator(SCENE).scrollIntoViewIfNeeded();
    await expect(page.locator(SCENE)).not.toHaveClass(/\boff\b/);
    // Scroll drift is applied while the scene is on screen.
    await page.evaluate(() => window.scrollBy(0, 120));
    await expect.poll(() => page.evaluate(() => [...document.querySelectorAll('.bs [data-px]')].some((e) => (e as SVGElement).style.transform !== ''))).toBe(true);
    await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
    await expect(page.locator(SCENE)).toHaveClass(/\boff\b/);
    expect((await sceneAnimations(page)).every((a) => a.state === 'paused')).toBe(true);
    await page.locator(SCENE).scrollIntoViewIfNeeded();
    await expect(page.locator(SCENE)).not.toHaveClass(/\boff\b/);
    expect((await sceneAnimations(page)).some((a) => a.state === 'running')).toBe(true);
  });

  test('rests after a minute with no input and wakes up when the visitor is back', async ({ page }) => {
    await page.clock.install();
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await page.goto('/', { waitUntil: 'load' });
    await expect(page.locator(SCENE)).not.toHaveClass(/\boff\b/);
    await page.clock.fastForward(50_000);
    await expect(page.locator(SCENE)).not.toHaveClass(/\boff\b/);
    await page.clock.fastForward(11_000);
    await expect(page.locator(SCENE)).toHaveClass(/\boff\b/);
    await page.keyboard.press('Shift');
    await expect(page.locator(SCENE)).not.toHaveClass(/\boff\b/);
  });

  test('the intro video is still a click-to-load thumbnail with no iframe', async ({ page }) => {
    await page.goto('/demos/', { waitUntil: 'load' });
    await page.waitForLoadState('networkidle');
    await expect(page.locator('#demo-video iframe')).toHaveCount(0);
    await expect(page.locator('#demo-video-play')).toHaveCount(1);
  });

  // The worst case behind any hero text is the page background with a glyph stroke at its highest
  // opacity (18%) on top of it. The test measures the real background under each line, blends the accent at
  // that opacity, and checks the ratio WCAG AA asks for.
  for (const scheme of ['dark', 'light'] as const) {
    test(`hero text keeps WCAG AA contrast over the scene in ${scheme} mode`, async ({ page }) => {
      await page.setViewportSize({ width: 1440, height: 900 });
      await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' });
      await page.goto('/', { waitUntil: 'load' });
      await page.addStyleTag({ content: '#start{opacity:1!important;transform:none!important} *{caret-color:transparent!important}' });

      const maxGlyph = await page.evaluate(() => Math.max(...[...document.querySelectorAll('.bs .gl')].map((g) => parseFloat((g as SVGElement).style.getPropertyValue('--o')))));
      expect(maxGlyph, 'no glyph is drawn above 18% opacity').toBeLessThanOrEqual(0.18);
      const accent = await page.locator(SCENE).evaluate((scene) => getComputedStyle(scene).getPropertyValue('--bs-acc').trim());

      const targets = await page.locator('#start h1, #start h1 span, #start .text-center > p, #start .text-center p.text-slate-400, #start dt, #start dd, #start a[href="./compare/"]').filter({ visible: true }).all();
      expect(targets.length).toBeGreaterThanOrEqual(5);
      const worst: { text: string; ratio: number; need: number }[] = [];
      // Read every line's colour and size first: a colour transition left over from hiding the text would skew a later read.
      const infos = await Promise.all(targets.map((el) => el.evaluate((n) => {
        const cs = getComputedStyle(n);
        return { color: cs.color, size: parseFloat(cs.fontSize), weight: parseInt(cs.fontWeight, 10), text: (n.textContent || '').trim().slice(0, 30) };
      })));
      // Photograph the background only: hide all text once, with transitions off, and check that it is hidden before any shot.
      await page.addStyleTag({ content: '*{transition:none!important;color:transparent!important;-webkit-text-fill-color:transparent!important;text-decoration-color:transparent!important}' });
      for (const el of targets) await expect(el).toHaveCSS('color', 'rgba(0, 0, 0, 0)');
      for (const [i, el] of targets.entries()) {
        const info = infos[i];
        await el.scrollIntoViewIfNeeded();
        const shot = await el.screenshot();
        const lums = await page.evaluate(async ([b64, acc, color]) => {
          const lin = (v: number) => { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); };
          const lum = (c: number[]) => 0.2126 * lin(c[0]) + 0.7152 * lin(c[1]) + 0.0722 * lin(c[2]);
          const toRgb = (s: string) => { const c = document.createElement('canvas').getContext('2d')!; c.fillStyle = s; c.fillRect(0, 0, 1, 1); const d = c.getImageData(0, 0, 1, 1).data; return [d[0], d[1], d[2]]; };
          const img = new Image();
          await new Promise((ok, no) => { img.onload = ok; img.onerror = no; img.src = 'data:image/png;base64,' + b64; });
          const cv = document.createElement('canvas'); cv.width = img.width; cv.height = img.height;
          const cx = cv.getContext('2d')!; cx.drawImage(img, 0, 0);
          const px = cx.getImageData(0, 0, cv.width, cv.height).data;
          const a = toRgb(acc); const t = toRgb(color);
          let worst = Infinity;
          for (let i = 0; i < px.length; i += 16) {
            const bg = [px[i], px[i + 1], px[i + 2]];
            const blended = bg.map((v, k) => v * 0.82 + a[k] * 0.18);
            for (const b of [bg, blended]) {
              const l1 = lum(t); const l2 = lum(b);
              worst = Math.min(worst, (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05));
            }
          }
          return worst;
        }, [shot.toString('base64'), accent, info.color] as const);
        const large = info.size >= 24 || (info.size >= 18.66 && info.weight >= 700);
        worst.push({ text: info.text, ratio: lums, need: large ? 3 : 4.5 });
      }
      const fails = worst.filter((w) => w.ratio < w.need);
      expect(fails, JSON.stringify(worst)).toEqual([]);
    });
  }
});
