import { test, expect } from '@playwright/test';
import { waitForWasmReady, waitForFormReady } from './helpers/wasm-lifecycle';

/**
 * Homepage positioning, pricing honesty, and metadata.
 * Covers the simplified hero, the three live experiences, the open-core
 * plans, the Pro request flow on a static host, and the domain in metadata.
 */
test.describe('Homepage', () => {
  test('hero states the product and offers one primary action', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const h1 = page.getByRole('heading', { level: 1 });
    await expect(h1).toContainText(/stop unsafe ai actions/i);
    await expect(h1).toContainText(/teach agents to do better/i);
    await expect(page.locator('#start').getByRole('button', { name: 'Get Joltrin' })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Explore demos' })).toHaveAttribute('href', './demos/');
    // The hero text must sit inside the viewport, not be clipped by an overflowing child.
    const fits = await page.evaluate(() => {
      const r = document.querySelector('h1')!.getBoundingClientRect();
      return r.left >= 0 && r.right <= window.innerWidth;
    });
    expect(fits, 'the headline fits the viewport').toBe(true);
  });

  for (const [width, height] of [[375, 812], [1280, 800]] as const) {
    test(`the first screen at ${width}px says what is checked, what comes back, and offers a try without installing`, async ({ page }) => {
      await page.setViewportSize({ width, height });
      await page.goto('/', { waitUntil: 'load' });
      const says = page.locator('#start h1 + p');
      for (const part of ['drop a database', 'checked backup on record', 'blocks the command', 'says what to run first']) await expect(says).toContainText(part);
      const install = (await page.locator('#start').getByRole('button', { name: 'Get Joltrin' }).boundingBox())!;
      const tryIt = page.locator('#start').getByRole('link', { name: 'Explore demos' });
      const link = (await tryIt.boundingBox())!;
      expect(link.x, 'the demos come after the install button').toBeGreaterThan(install.x + install.width);
      expect(Math.abs(link.y - install.y), 'on one row').toBeLessThan(4);
      expect(link.y + link.height).toBeLessThan(height);
      const fill = (el: import('@playwright/test').Locator) => el.evaluate((e) => getComputedStyle(e).backgroundColor);
      expect(await fill(page.locator('#get-joltrin')), 'the install button is filled').toBe('rgb(16, 185, 129)');
      expect(await fill(tryIt), 'the demos button is an outline, so install stays the main action').toBe('rgba(0, 0, 0, 0)');
      await tryIt.click();
      await expect(page).toHaveURL(/\/demos\/$/);
    });
  }

  test('headline and the one primary action are in the first screen, and the engine is not preloaded', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const vh = page.viewportSize()!.height;
    const h1 = await page.getByRole('heading', { level: 1 }).boundingBox();
    expect(h1!.y + h1!.height, 'the headline ends inside the first screen').toBeLessThan(vh);
    const cta = await page.getByRole('button', { name: 'Get Joltrin' }).boundingBox();
    expect(cta!.y + cta!.height, 'the primary action ends inside the first screen').toBeLessThan(vh);
    await expect(page.locator('link[rel="preload"][href$="sop.wasm"]')).toHaveCount(0);
  });

  test('the 6 MB engine downloads on its own page, and never on the homepage', async ({ page, isMobile }) => {
    let fetched = 0;
    await page.route('**/sop.wasm', (route) => { fetched++; route.continue(); });
    await page.goto('/', { waitUntil: 'load' });
    await page.getByRole('link', { name: 'Explore demos' }).hover();
    await page.locator('footer').scrollIntoViewIfNeeded();
    await page.locator(isMobile ? '#mobile-menu-btn' : '#nav-more summary').click();
    await page.locator(`${isMobile ? '#mobile-menu-panel' : '#nav-more'} a[href="./engine/"]`).hover();
    await page.waitForTimeout(500);
    expect(fetched, 'the homepage does not pay for the engine').toBe(0);
    await page.goto('/engine/', { waitUntil: 'load' });
    await expect.poll(() => fetched).toBeGreaterThan(0);
  });

  for (const [hash, target] of [['under-the-hood', 'under-the-hood'], ['durable-memory', 'durable-memory'], ['live-experiences', 'live-experiences']] as const) {
    test(`an old link to /#${hash} lands on the engine page`, async ({ page }) => {
      await page.goto(`/#${hash}`);
      await expect(page).toHaveURL(new RegExp(`/engine/#${target}$`));
      await expect(page.locator(`#${target}`)).toBeInViewport();
    });
  }

  test('the engine page says what happened when the engine cannot load, and offers a retry', async ({ page }) => {
    await page.route('**/sop.wasm', (route) => route.abort());
    await page.goto('/engine/', { waitUntil: 'load' });
    await expect(page.locator('#wasm-loader-overlay')).toContainText('The engine did not load');
    await expect(page.getByRole('button', { name: 'Try again' })).toBeVisible();
    await expect(page.locator('#durable-memory')).toBeVisible();
  });

  test('scrolling and typing do not start the 6 MB engine', async ({ page }) => {
    let fetched = 0;
    await page.route('**/sop.wasm', (route) => { fetched++; route.continue(); });
    await page.goto('/', { waitUntil: 'load' });
    // Real wheel input where Playwright supports it; mobile WebKit has no wheel, so scroll the page directly.
    await page.mouse.wheel(0, 700).catch(() => page.evaluate(() => window.scrollBy(0, 700)));
    await page.keyboard.press('Tab');
    await page.waitForTimeout(1500);
    expect(fetched, 'a visitor who only scrolls does not pay for the engine').toBe(0);
  });

  test('nothing covers the hero when the icon CDN is unreachable', async ({ page }) => {
    // The boot overlay once stayed up for good after the icon script failed to load,
    // and the homepage was a black screen that still answered 200.
    await page.route(/^https:\/\/unpkg\.com\//, (route) => route.abort());
    await page.goto('/', { waitUntil: 'load' });
    const h1 = page.getByRole('heading', { level: 1 });
    await expect(h1).toBeAttached();
    await expect(h1).toBeVisible();
    await expect
      .poll(
        () =>
          page.evaluate(() => {
            const el = document.querySelector('h1')!;
            const r = el.getBoundingClientRect();
            const top = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
            return !!top && el.contains(top);
          }),
        { message: 'the headline is the topmost element at its own position', timeout: 15_000 },
      )
      .toBe(true);
  });

  test('the what-is-real section lists what is implemented, deployed and demonstrated', async ({ page }) => {
    await page.goto('/compare/', { waitUntil: 'domcontentloaded' });
    const section = page.locator('#limits');
    for (const row of ['Real', 'Implemented and tested', 'Deployed and checked', 'Demonstrated']) {
      await expect(section).toContainText(row);
    }
    await expect(section).not.toContainText(/does not prove|not covered/i);
  });

  test('the page does not lead with database or infrastructure claims', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const hero = (await page.locator('#start').innerText()).toLowerCase();
    for (const phrase of ['future of databases', 'ai-native', 'autonomous agent platform']) {
      expect(hero).not.toContain(phrase);
    }
  });

  test('intro video is a click-to-play thumbnail that loads YouTube only on click', async ({ page }) => {
    await page.goto('/demos/', { waitUntil: 'domcontentloaded' });
    const play = page.locator('#demo-video-play');
    await expect(page.locator('#demo-video iframe')).toHaveCount(0);
    await play.scrollIntoViewIfNeeded();
    await expect(page.locator('#demo-video iframe')).toHaveCount(0);
    const playY = (await play.boundingBox())!.y + (await page.evaluate(() => window.scrollY));
    const heroY = (await page.getByRole('heading', { level: 1 }).boundingBox())!.y + (await page.evaluate(() => window.scrollY));
    expect(playY).toBeGreaterThan(heroY);
    await page.route('**/youtube-nocookie.com/**', (route) => route.fulfill({ status: 200, contentType: 'text/html', body: '' }));
    await play.click();
    const frame = page.locator('iframe[title="Joltrin intro video"]');
    await expect(frame).toHaveAttribute('src', /youtube-nocookie\.com\/embed\/FxCcqBm4o6w\?.*autoplay=1/);
    expect(await frame.getAttribute('src')).not.toMatch(/loop=1/);
  });

  test('header has a Watch demo button that jumps to the video', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const btn = page.locator('#watch-demo-btn');
    await expect(btn).toBeVisible();
    await expect(btn).toHaveAttribute('href', './demos/#demo-video');
    await btn.click();
    // The click leaves the homepage. The video is checked on /demos/, after that page has loaded.
    await page.waitForURL(/\/demos\/#demo-video$/, { waitUntil: 'load' });
    await expect(page).toHaveURL(/\/demos\/#demo-video$/);
    await expect(page.locator('#demo-video-play')).toBeVisible();
    await expect(page.locator('#demo-video-play')).toHaveCount(1);
  });

  test('the way to test the barrier with your own AI agent leads to the install guide', async ({ page }) => {
    await page.goto('/#test-your-agent', { waitUntil: 'domcontentloaded' });
    const card = page.locator('#test-your-agent');
    await expect(card).toContainText('No Go needed');
    await card.click();
    await expect(page).toHaveURL(/\/docs\/#mcp$/);
    const section = page.locator('#mcp-install-guide');
    await expect(section).toContainText('No Go needed');
    await expect(section).toContainText('curl -fsSL https://raw.githubusercontent.com/SharedCode/joltrin/master/scripts/install.sh | sh');
    await expect(section).toContainText('irm https://raw.githubusercontent.com/SharedCode/joltrin/master/scripts/install.ps1 | iex');
    await expect(section).toContainText('powershell -NoProfile -ExecutionPolicy Bypass -Command "irm https://raw.githubusercontent.com/SharedCode/joltrin/master/scripts/install.ps1 | iex"');
  });

  test('shows how to drive the barrier from LangGraph and says the offline policy is not a model', async ({ page }) => {
    await page.goto('/demos/', { waitUntil: 'domcontentloaded' });
    const section = page.locator('#langgraph');
    await section.getByText('Drive it from LangGraph').click();
    await expect(section).toContainText('The policy is not a language model');
    await expect(section).toContainText("BLOCKED missing backup_validated, run first: ['validate_backup']");
    await expect(section.getByRole('link', { name: 'Source and setup' })).toHaveAttribute('href', /examples\/langgraph_agent$/);
  });

  for (const width of [390, 768, 1024, 1440]) {
    test(`how it works shows a block going back to the agent, and what the barrier depends on, at ${width}px`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto('/#verification-barrier', { waitUntil: 'load' });
      await expect(page).toHaveURL(/\/demos\/#verification-barrier$/);
      const flow = page.locator('#barrier-flow');
      const words = ['Your agent', 'Verification barrier', 'Your system'];
      const back = 'Blocked. The agent is told which step to run first.';
      for (const text of words) await expect(flow.getByText(text, { exact: true })).toBeVisible();
      await expect(flow.getByText(back)).toBeVisible();
      // Read every box in one go, so a page that is still settling cannot move between two reads.
      // The way back has an arrow in front of its text, so match how each text ends.
      const [agent, barrier, system, blocked] = await flow.evaluate((el, all) => all.map((text) => {
        const found = [...el.querySelectorAll('*')].filter((e) => e.textContent!.trim().endsWith(text)).pop()!;
        const { x, y, width, height } = found.getBoundingClientRect();
        return { x, y, width, height };
      }), [...words, back]);
      if (width > 1000) {
        expect(agent.x + agent.width).toBeLessThan(barrier.x);
        expect(barrier.x + barrier.width).toBeLessThan(system.x);
        expect(blocked.y).toBeGreaterThan(barrier.y + barrier.height);
        expect(blocked.x, 'the return path starts under the agent').toBeLessThan(agent.x + agent.width);
        expect(blocked.x + blocked.width, 'and ends under the barrier').toBeGreaterThan(barrier.x);
      } else {
        expect(agent.y).toBeLessThan(barrier.y);
        expect(blocked.y).toBeGreaterThan(barrier.y);
        expect(blocked.y).toBeLessThan(system.y);
      }
      await expect(page.locator('#barrier-scope')).toContainText('A call that goes around it is not checked');
    });
  }

  test('the engine, its two games and the first steps are one press away', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    for (const href of ['./engine/', './arena/', './btree/']) expect(await page.locator(`a[href="${href}"]`).count(), href).toBeGreaterThan(0);
    await page.goto('/#start-here');
    await expect(page).toHaveURL(/\/demos\/#start-here$/);
    await expect(page.locator('main a[href="../engine/"]').first()).toBeVisible();
    await expect(page.locator('main a[href="../arena/"]').first()).toBeVisible();
    await expect(page.locator('main a[href="../btree/"]').first()).toBeVisible();
    await expect(page.locator('#start-here a[href="../agents/"]')).toBeVisible();
  });

  test('agent team demo replays blocked and allowed calls for both scenarios', async ({ page }) => {
    await page.goto('/demos/', { waitUntil: 'domcontentloaded' });
    const log = page.locator('#team-log');
    // This section is far down a long page that is still loading images and reflowing, so the first
    // click can miss. The replay writes its first line at once, so retry the click until that line shows.
    const startReplay = async () => {
      await expect(async () => {
        await page.locator('#team-run').click();
        await expect(log).not.toBeEmpty({ timeout: 1500 });
      }).toPass({ timeout: 20000 });
    };
    await startReplay();
    await expect(log).toContainText('BLOCKED grounding: claimed cpu_pct=97', { timeout: 10000 });
    await expect(log).toContainText('BLOCKED scope: aws.terminate_instances');
    await expect(log).toContainText('checkout-asg scaled 4 -> 6', { timeout: 10000 });
    await page.getByRole('tab', { name: 'PagerDuty incident' }).click();
    await expect(log).toBeEmpty();
    await startReplay();
    await expect(log).toContainText('BLOCKED grounding: claimed error_rate_pct=40', { timeout: 10000 });
    await expect(log).toContainText('PD-77 resolved', { timeout: 10000 });
    await expect(log).toContainText('"missing_state":"recovery_confirmed"');
  });

  test('agent feedback callout explains the structured block and links the test results', async ({ page }) => {
    await page.goto('/demos/', { waitUntil: 'domcontentloaded' });
    const callout = page.locator('#agent-feedback');
    await expect(callout).toContainText('A block is feedback, not a dead end');
    await expect(callout).toContainText('which rule tripped');
    await expect(callout.getByRole('link', { name: /agent test results/i })).toHaveAttribute('href', /AGENT_BARRIER_TESTS\.md#does-the-agent-act-on-the-block-feedback/);
  });

  test('Docs is in the header, the mobile menu, and the footer, and points at /docs/', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    // Desktop header, mobile menu panel, and footer.
    expect(await page.locator('a[href="./docs/"]').count()).toBeGreaterThanOrEqual(3);
    expect(await page.locator('header nav a[href="./docs/"]').count()).toBeGreaterThanOrEqual(1);
    expect(await page.locator('#mobile-menu-panel a[href="./docs/"]').count()).toBe(1);
  });

  test('/docs/ is a real page on the site that lists the documentation', async ({ page, request }) => {
    const res = await request.get('/docs/');
    expect(res.status()).toBe(200);
    const html = await res.text();
    expect(html).toContain('<title>Documentation | Joltrin</title>');
    expect(html).toContain('independent of what the agent claims');
    expect(html).toContain('<link rel="canonical" href="https://joltrinhq.com/docs/">');

    await page.goto('/docs/', { waitUntil: 'domcontentloaded' });
    await expect(page.getByRole('heading', { level: 1, name: 'Documentation' })).toBeVisible();
    await expect(page.locator('nav[aria-label="Main"] [aria-current="page"]')).toHaveText('Docs');
    // Back to the other experiences from the docs page.
    await expect(page.locator('nav[aria-label="Main"] a[href="../agents/"]')).toBeVisible();

    const hrefs = await page.$$eval('main a[href]', (as) => as.map((a) => (a as HTMLAnchorElement).href));
    expect(hrefs.length).toBeGreaterThanOrEqual(15);
    for (const h of hrefs) {
      // Documentation opens on GitHub. Exceptions are the official Go installer, the live demos, and sections of this page.
      expect(h, 'documentation links go to the repository, official Go install guide, a live demo, a section of this page, or a docs page').toMatch(/^(https:\/\/github\.com\/SharedCode\/joltrin[\/#]|https:\/\/go\.dev\/doc\/install$|https?:\/\/[^/]+\/agents\/$|https?:\/\/[^/]+\/private-intent\/#[a-z-]+$|https?:\/\/[^/]+\/docs\/#[a-z0-9-]+$|https?:\/\/[^/]+\/docs\/[a-z0-9-]+\/$)/);
    }
    for (const h of ['What it protects against', 'The independent verifier model', 'The blocked-result payload', 'Five-minute local demo', 'MCP integration', 'A2A integration']) {
      await expect(page.getByRole('heading', { level: 2, name: new RegExp(h, 'i') })).toBeVisible();
    }
    await expect(page.locator('main pre').first()).toContainText('missing_state');
    const unsafe = await page.$$eval('main a[target="_blank"]', (as) => as.filter((a) => {
      const rel = a.getAttribute('rel') ?? '';
      return !/noopener/.test(rel) || !/noreferrer/.test(rel);
    }).length);
    expect(unsafe, 'external links must carry rel="noopener noreferrer"').toBe(0);
  });

  test('pricing explains when to move to Pro and Enterprise', async ({ page }) => {
    await page.goto('/pricing/', { waitUntil: 'domcontentloaded' });
    const pricing = page.locator('#pricing');
    await expect(pricing).toContainText('Move to Pro when');
    await expect(pricing).toContainText('Move to Enterprise when');
    await expect(pricing.getByRole('link', { name: /try the barrier in your browser/i })).toBeVisible();
  });

  test('pricing says what Private Intent is today and what is only planned for teams', async ({ page }) => {
    await page.goto('/pricing/', { waitUntil: 'domcontentloaded' });
    const pricing = page.locator('#pricing');
    const free = pricing.locator('li', { hasText: 'your rules, signed approvals and receipts for one owner' });
    await expect(free.getByRole('link', { name: 'Private Intent' })).toHaveAttribute('href', '../private-intent/');
    const team = pricing.getByRole('row').filter({ hasText: 'Private Intent for teams' });
    await expect(team).toContainText('Planned');
    await expect(team.getByRole('link', { name: /private intent for teams/i })).toHaveAttribute('href', '../private-intent/#pro');
  });

  test('pricing shows open source, Pro, and Enterprise contact without live-checkout claims', async ({ page }) => {
    await page.goto('/pricing/', { waitUntil: 'domcontentloaded' });
    const pricing = page.locator('#pricing');
    await expect(pricing).toContainText('$0');
    await expect(pricing).toContainText('$9.99');
    await expect(pricing.getByRole('button', { name: /talk to us/i })).toBeVisible();
    await expect(page.locator('#pro').getByRole('button', { name: /request pro/i })).toBeVisible();
    const text = (await pricing.innerText()).toLowerCase();
    for (const claim of ['instant workspace', 'apple pay', 'google pay', 'automated stripe', 'most popular']) {
      expect(text, `pricing must not say "${claim}"`).not.toContain(claim);
    }
  });

  async function openProModal(page) {
    await page.goto('/pricing/', { waitUntil: 'domcontentloaded' });
    const modal = page.locator('#pro-checkout-modal');
    // Under load the first click can come before the page's script has run. Retry the click until the
    // modal opens instead of failing on that one miss.
    await expect(async () => {
      await page.locator('#pro').getByRole('button', { name: /request pro/i }).click();
      await expect(modal).toBeVisible({ timeout: 2_000 });
    }).toPass({ timeout: 20_000 });
    await expect(modal).not.toContainText(/annual|\$99\.90/i);
    await page.fill('#pro-team-name', 'example-team');
    await page.fill('#pro-admin-email', 'admin@example.test');
    return modal;
  }

  test('a successful Pro checkout redirects to Stripe without opening a ticket', async ({ page }) => {
    const stripeURL = 'https://checkout.stripe.com/c/pay/cs_test_joltrin_fixture';
    const checkoutRequests: unknown[] = [];
    let ticketRequests = 0;
    await page.route(stripeURL, (route) => route.fulfill({
      contentType: 'text/html', body: '<h1>Mock Stripe Checkout</h1>',
    }));
    await page.route('**/api/billing/public-checkout', async (route) => {
      checkoutRequests.push(route.request().postDataJSON());
      await route.fulfill({ json: { checkout_url: stripeURL } });
    });
    await page.route('**/*contact', (route) => {
      ticketRequests += 1;
      return route.abort();
    });
    const modal = await openProModal(page);
    await expect(modal).toContainText('continue to Stripe');
    await modal.getByRole('button', { name: /^request pro$/i }).click();
    await expect(page).toHaveURL(stripeURL);
    expect(checkoutRequests).toEqual([{
      tier: 'pro', workspace_name: 'example-team', email: 'admin@example.test', billing_cycle: 'monthly',
    }]);
    expect(ticketRequests).toBe(0);
  });

  // The billing server sleeps when nobody uses it, and a cold start took 31 seconds on 2026-12-27.
  test('opening the Pro form wakes the billing server, and a slow start still reaches Stripe', async ({ page }) => {
    const stripeURL = 'https://checkout.stripe.com/c/pay/cs_test_joltrin_slow';
    let wakes = 0;
    let tickets = 0;
    let answer = () => {};
    const slow = new Promise<void>((resolve) => { answer = resolve; });
    await page.clock.install();
    await page.route(stripeURL, (route) => route.fulfill({ contentType: 'text/html', body: '<h1>Mock Stripe Checkout</h1>' }));
    await page.route('**/api/health', (route) => { wakes += 1; return route.fulfill({ json: { status: 'ok' } }); });
    await page.route('**/*contact', (route) => { tickets += 1; return route.abort(); });
    await page.route('**/api/billing/public-checkout', async (route) => {
      await slow;
      await route.fulfill({ json: { checkout_url: stripeURL } });
    });
    const modal = await openProModal(page);
    await expect.poll(() => wakes).toBeGreaterThanOrEqual(1);
    await modal.getByRole('button', { name: /^request pro$/i }).click();
    await expect(page.locator('#pro-submit-btn')).toBeDisabled();
    await page.clock.runFor(35_000);
    await expect(page.locator('#pro-checkout-status')).toContainText('Opening Stripe');
    expect(tickets).toBe(0);
    answer();
    await expect(page).toHaveURL(stripeURL);
    expect(tickets).toBe(0);
  });

  test('coming back from Stripe leaves the Pro form ready to send again', async ({ page }) => {
    await page.route('**/api/billing/public-checkout', () => { /* never answers */ });
    const modal = await openProModal(page);
    await modal.getByRole('button', { name: /^request pro$/i }).click();
    await expect(page.locator('#pro-submit-btn')).toBeDisabled();
    // What the browser sends when Back restores the page as it was left.
    await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true })));
    await expect(page.locator('#pro-submit-btn')).toBeEnabled();
    await expect(page.locator('#pro-submit-btn')).toHaveText('Request Pro');
    await expect(page.locator('#pro-checkout-status')).toBeHidden();
  });

  test('the Pro form takes the cursor as it opens, not after someone starts typing', async ({ page }) => {
    await page.goto('/pricing/', { waitUntil: 'load' });
    const focused = await page.evaluate(() => { (window as any).openProCheckoutModal(); return document.activeElement?.id; });
    expect(focused).toBe('pro-team-name');
  });

  test('closing the Pro form while Stripe opens cancels it, also when the form is opened again', async ({ page }) => {
    let answer = () => {};
    const slow = new Promise<void>((resolve) => { answer = resolve; });
    await page.route('**/api/billing/public-checkout', async (route) => {
      await slow;
      await route.fulfill({ json: { checkout_url: 'https://checkout.stripe.com/c/pay/cs_test_joltrin_closed' } });
    });
    const modal = await openProModal(page);
    await modal.getByRole('button', { name: /^request pro$/i }).click();
    await modal.getByRole('button', { name: 'Close' }).click();
    await page.locator('#pro').getByRole('button', { name: /request pro/i }).click();
    await expect(page.locator('#pro-submit-btn')).toBeEnabled();
    const answered = page.waitForResponse('**/api/billing/public-checkout');
    answer();
    await answered;
    await page.waitForTimeout(500);
    await expect(modal).toBeVisible();
    await expect(page).toHaveURL(/\/pricing\/$/);
  });

  test('requesting Pro with no checkout opens a ticket from what the visitor typed', async ({ page }) => {
    let sent: any = null;
    await page.route('**/*contact', async (route) => {
      sent = route.request().postDataJSON();
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ status: 'ok', ticket: 'JT-TEST1' }) });
    });
    const modal = await openProModal(page);
    await modal.getByRole('button', { name: /^request pro$/i }).click();
    await expect(page.locator('#pro-checkout-status')).toContainText(/JT-TEST1/, { timeout: 10_000 });
    expect(sent).toMatchObject({ tier: 'pro', email: 'admin@example.test', company: 'example-team' });
  });

  test('requesting Pro falls back to the contact form when the ticket also fails', async ({ page }) => {
    await page.route('**/*contact', (route) => route.fulfill({ status: 502, contentType: 'application/json', body: '{"error":"down"}' }));
    const modal = await openProModal(page);
    await modal.getByRole('button', { name: /^request pro$/i }).click();
    await expect(page.locator('#pro-checkout-status')).toContainText(/isn't available on this site yet/i, { timeout: 10_000 });
    await expect(page.locator('#pro-checkout-status a[href="#enterprise"]')).toBeVisible();
    expect(await page.evaluate(() => localStorage.getItem('joltrin_pro_orders'))).toBeNull();
    expect((await page.content()).toLowerCase()).not.toContain("gmail.com");
  });

  test('canonical and social metadata point at joltrinhq.com on all three pages', async ({ request }) => {
    for (const [path, expected] of [
      ['/', 'https://joltrinhq.com/'],
      ['/agents/', 'https://joltrinhq.com/agents/'],
      ['/arena/', 'https://joltrinhq.com/arena/'],
    ]) {
      const html = await (await request.get(path)).text();
      expect(html, path).toContain(`<link rel="canonical" href="${expected}"`);
      expect(html, path).toContain(`property="og:url" content="${expected}"`);
      expect(html, path).not.toMatch(/https:\/\/joltrin\.com(?:[\/"'\s?#:]|$)/);
    }
  });

  test('share preview text matches the hero on the homepage and the agents page', async ({ request }) => {
    const home = await (await request.get('/')).text();
    expect(home).toContain('property="og:title" content="Stop unsafe AI actions. Teach agents to do better.');
    expect(home).toContain('name="twitter:title" content="Stop unsafe AI actions. Teach agents to do better.');
    expect(home).toContain('It checks the recorded trace, not the world.');
    const agents = await (await request.get('/agents/')).text();
    const og = agents.match(/property="og:title" content="([^"]+)"/)?.[1];
    const tw = agents.match(/name="twitter:title" content="([^"]+)"/)?.[1];
    expect(tw).toBe(og);
  });

  test('page does not scroll sideways', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    await waitForWasmReady(page);
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(overflow).toBeLessThanOrEqual(0);
  });

  for (const outcome of ['accepted', 'server error', 'lost response'] as const) {
    test(`an inquiry is posted once and reports ${outcome} accurately`, async ({ page }) => {
      let posts = 0;
      await page.route('**/api/billing/enterprise-contact', route => {
        posts++;
        return outcome === 'lost response' ? route.abort('failed')
          : route.fulfill({ status: outcome === 'accepted' ? 200 : 503, body: '{}' });
      });
      await page.goto('/pricing/', { waitUntil: 'domcontentloaded' });
      await waitForFormReady(page, 'interest-ts');
      await page.fill('#inq-name', 'Test Person');
      await page.fill('#inq-email', 'test@example.test');
      await page.fill('#inq-company', 'Test Company');
      await page.click('#inq-submit-btn');
      const status = page.locator('#form-status-alert');
      await expect(status).toContainText(outcome === 'accepted' ? 'inquiry has been received' : 'We could not confirm this submission');
      expect(posts).toBe(1);
      await expect(page.locator('#inq-name')).toHaveValue(outcome === 'accepted' ? '' : 'Test Person');
      if (outcome !== 'accepted') {
        await expect(page.locator('#inq-submit-btn')).toContainText('Submission Unconfirmed');
        await expect(status).not.toContainText('Nothing was sent');
      }
    });
  }

  test('inquiry details are not retained in browser storage', async ({ page }) => {
    await page.addInitScript(() => {
      localStorage.setItem('joltrin_inquiries', '[{"email":"old@example.test"}]');
      localStorage.setItem('joltrin_pro_orders', '[{"email":"old@example.test"}]');
    });
    await page.route('**/api/billing/enterprise-contact', route => route.fulfill({ status: 503, body: '{}' }));
    await page.goto('/pricing/', { waitUntil: 'domcontentloaded' });
    await expect.poll(() => page.evaluate(() => [
      localStorage.getItem('joltrin_inquiries'),
      localStorage.getItem('joltrin_pro_orders'),
    ])).toEqual([null, null]);
    await waitForFormReady(page, 'interest-ts');
    await page.fill('#inq-name', 'Test Person');
    await page.fill('#inq-email', 'test@example.test');
    await page.fill('#inq-company', 'Test Company');
    await page.click('#inq-submit-btn');
    await expect(page.locator('#form-status-alert')).toContainText('We could not confirm this submission');
    expect(await page.evaluate(() => [
      localStorage.getItem('joltrin_inquiries'),
      localStorage.getItem('joltrin_pro_orders'),
    ])).toEqual([null, null]);
  });

  test('enterprise inquiry status is announced to screen readers', async ({ page }) => {
    await page.goto('/pricing/', { waitUntil: 'domcontentloaded' });
    await expect(page.locator('#form-status-alert')).toHaveAttribute('role', 'status');
    await expect(page.locator('#form-status-alert')).toHaveAttribute('aria-live', 'polite');
  });

  test('the first section after the demo is fully opaque when it comes into view', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    await page.locator('main > section').first().scrollIntoViewIfNeeded();
    await page.evaluate(() => window.scrollBy(0, -100));
    await expect
      .poll(() => page.locator('main > section').first().evaluate((el) => Number(getComputedStyle(el).opacity)))
      .toBeGreaterThan(0.95);
  });
  test('quickstart Copy button records a copy_quickstart event', async ({ page }) => {
    await page.route('**/plausible.io/**', (route) => route.abort());
    await page.addInitScript(() => {
      (window as any).__copied = '';
      Object.defineProperty(navigator, 'clipboard', { value: {
        writeText: async (value: string) => { (window as any).__copied = value; },
      } });
      (window as any).__events = [];
      (window as any).plausible = (name: string) => (window as any).__events.push(name);
    });
    await page.goto('/#get-joltrin', { waitUntil: 'domcontentloaded' });
    const btn = page.locator('#quickstart-copy');
    await btn.scrollIntoViewIfNeeded();
    await btn.click();
    await expect(btn).toHaveText('Copied');
    expect(await page.evaluate(() => (window as any).__events)).toContain('copy_quickstart');
    expect(await page.evaluate(() => (window as any).__copied)).toBe('go run github.com/sharedcode/joltrin/v5/examples/verify_barrier@latest');
  });
  test('hero says what Joltrin does and the FAQ says Request Pro opens a ticket and nothing is charged on the page', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    await expect(page.getByRole('heading', { level: 1 })).toContainText(/stop unsafe ai actions/i);
    await page.goto('/pricing/', { waitUntil: 'domcontentloaded' });
    await expect(page.locator('#faq details')).toHaveCount(5);
    const buy = page.locator('#faq details').filter({ hasText: 'How do I buy' });
    await expect(buy).toContainText('opens a ticket');
    await expect(buy).toContainText('never charged');
  });

  test('every way to buy has one name, and the card and the form say what happens after the press', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/', { waitUntil: 'load' });
    // Outside the pricing page every Pro link leads to the plans. The form opens only from the Pro card.
    await expect(page.locator('[onclick*="openProCheckoutModal"]')).toHaveCount(0);
    const ways = page.locator('a[href^="./pricing/"]');
    const onHome = await ways.count();
    expect(onHome).toBeGreaterThanOrEqual(3);
    for (const id of ['#pro-price-btn', '#mobile-menu-panel a[href="./pricing/#pro"]']) await expect(page.locator(id)).toContainText('See Pro plans');
    const all = await page.locator('body').innerText();
    for (const old of ['Buy now', 'not switched on']) expect(all).not.toContain(old);
    await expect(page.locator('#joltrin-pro')).toContainText('$9.99');
    await page.locator('#pro-price-btn').click();
    await expect(page).toHaveURL(/\/pricing\/#pro$/);
    await expect(page.locator('#pro-checkout-modal')).toBeHidden();
    const pricing = page.locator('main');
    // The plan card's button moved here from the homepage.
    expect(onHome + await pricing.getByRole('button', { name: 'Request Pro' }).count()).toBeGreaterThanOrEqual(4);
    for (const said of ['on Stripe before you pay', 'set it up with your team', 'not an instant download']) await expect(pricing).toContainText(said);
    await page.locator('#pro').getByRole('button', { name: 'Request Pro' }).click();
    const form = page.locator('#pro-checkout-modal');
    for (const said of ['Request Pro', 'continue to Stripe', 'follow up by email', 'Nothing is charged here']) await expect(form).toContainText(said);
    await expect(page.locator('#pro-submit-btn')).toHaveText('Request Pro');
  });

  test('Request Pro opens above the page and nothing on the page paints over it', async ({ page }) => {
    await page.goto('/pricing/', { waitUntil: 'domcontentloaded' });
    await page.evaluate(() => (window as any).openProCheckoutModal());
    const modal = page.locator('#pro-checkout-modal');
    await expect(modal).toBeVisible();
    // The hero headline and the form's own button must both resolve to the overlay, not the page.
    const covered = await page.evaluate(() => {
      const modalEl = document.getElementById('pro-checkout-modal')!;
      const h1 = document.querySelector('h1')!.getBoundingClientRect();
      const btn = document.getElementById('pro-submit-btn')!.getBoundingClientRect();
      const hit = (x: number, y: number) => modalEl.contains(document.elementFromPoint(x, y));
      return { h1: hit(h1.left + h1.width / 2, h1.top + h1.height / 2), btn: hit(btn.left + btn.width / 2, btn.top + btn.height / 2) };
    });
    expect(covered.h1).toBe(true);
    expect(covered.btn).toBe(true);
    expect(await page.evaluate(() => !!document.querySelector('main #pro-checkout-modal'))).toBe(false);
  });

  // iOS shrinks or pins the page when anything is wider than the screen, which is what a phone
  // looks like after it rotates. Width alone is not enough: the header overflowed at 440 and 664.
  for (const path of ['/', '/arena/']) {
    test(`${path} never scrolls sideways at phone and landscape widths`, async ({ page }) => {
      await page.goto(path, { waitUntil: 'domcontentloaded' });
      for (const width of [360, 390, 430, 440, 460, 500, 568, 664, 740, 844, 932, 1024, 1180]) {
        await page.setViewportSize({ width, height: 800 });
        await page.evaluate(() => new Promise<void>(r => requestAnimationFrame(() => requestAnimationFrame(() => r()))));
        const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
        expect(overflow, `${path} is ${overflow}px wider than a ${width}px screen`).toBeLessThanOrEqual(0);
      }
    });
  }
});

test.describe('About the founder in the top navigation', () => {
  test('desktop nav links straight to the founder page', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    await page.locator('#nav-more summary').click();
    const link = page.locator('header nav[aria-label="Main"] a[href="./about/"]');
    await expect(link).toBeVisible();
    await expect(link).toHaveText('Meet the founders');
    await link.click();
    await expect(page).toHaveURL(/\/about\/$/);
    await expect(page.getByRole('heading', { level: 1, name: 'The people behind Joltrin' })).toBeVisible();
  });

  test('an old link to the founders on the homepage opens their page', async ({ page }) => {
    await page.goto('/#founders', { waitUntil: 'load' });
    await expect(page).toHaveURL(/\/about\/#founders$/);
    await expect(page.getByRole('heading', { level: 1, name: 'The people behind Joltrin' })).toBeVisible();
  });

  test('phone menu lists the founder page', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 800 });
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    await page.locator('#mobile-menu-btn').click();
    await expect(page.locator('#mobile-menu-panel a[href="./about/"]')).toBeVisible();
  });
});

test.describe('Founder page is one step away', () => {
  test('header shows an About button from laptop width up', async ({ page }) => {
    await page.setViewportSize({ width: 1100, height: 800 });
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    await page.locator('#nav-more summary').click();
    const link = page.locator('#header-about-link');
    await expect(link).toBeVisible();
    await link.click();
    await expect(page).toHaveURL(/\/about\/$/);
  });
});

test('About is one tab stop in the header at every desktop width', async ({ page }) => {
  for (const width of [1024, 1100, 1279, 1280, 1440, 1920]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    await page.locator('#nav-more summary').click();
    const visible = await page.locator('header a[href="./about/"]').evaluateAll((els) =>
      els.filter((e) => { const r = e.getBoundingClientRect(); const s = getComputedStyle(e); return r.width > 0 && r.height > 0 && s.visibility !== 'hidden'; }).length);
    expect(visible, `${width}px shows About ${visible} times in the header`).toBe(1);
  }
});

test('the desktop header is one row, and everything it used to link to is still there', async ({ page }) => {
  for (const width of [1280, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/', { waitUntil: 'load' });
    const middles = await page.locator('.site-header-row').evaluate((row) => [...row.querySelectorAll('a, button, summary')]
      .filter((e) => e.getClientRects().length && !e.closest('#nav-more > div'))
      .map((e) => { const r = e.getBoundingClientRect(); return r.top + r.height / 2; }));
    expect(Math.max(...middles) - Math.min(...middles), `${width}px`).toBeLessThan(6);
  }
  const links = await page.locator('header nav[aria-label="Main"] a').evaluateAll((all) => all.map((a) => a.getAttribute('href')));
  expect([...links].sort()).toEqual(['./about/', './agents/', './arena/', './btree/', './compare/', './compliance/', './demos/', './demos/#verification-barrier',
    './docs/', './engine/', './engine/#durable-memory', './pricing/', './pricing/#enterprise', './private-intent/', './secure-agents/']);
});

test('More opens from the keyboard, names its two groups, and Escape closes it', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/', { waitUntil: 'load' });
  await page.locator('#nav-more summary').focus();
  await page.keyboard.press('Enter');
  const menu = page.locator('#nav-more');
  await expect(menu.getByRole('group', { name: 'Product' }).getByRole('link')).toHaveCount(9);
  await expect(menu.getByRole('group', { name: 'Playground' }).getByRole('link')).toHaveCount(3);
  await page.keyboard.press('Escape');
  await expect(menu.getByRole('group', { name: 'Product' })).toBeHidden();
});

test('Get Joltrin in the header goes to the install command from anywhere on the page', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/#joltrin-pro', { waitUntil: 'load' });
  await page.locator('header').getByRole('link', { name: 'Get Joltrin' }).click();
  await expect(page.locator('#install-cmd')).toBeInViewport();
  // A second press must not close what the first one opened.
  await page.locator('header').getByRole('link', { name: 'Get Joltrin' }).click();
  await expect(page.locator('#install-cmd')).toBeVisible();
});

test('the header has one keyboard link home, not two', async ({ page }) => {
  await page.goto('/', { waitUntil: 'domcontentloaded' });
  const stops = await page.locator('header a[href="./"]').evaluateAll((els) =>
    els.filter((e) => e.getAttribute('tabindex') !== '-1' && e.getAttribute('aria-hidden') !== 'true').map((e) => e.textContent?.trim()));
  expect(stops).toEqual(['Joltrin']);
});

for (const width of [1280, 1440, 1920]) {
  test(`header labels stay inside the header without colliding at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/');
    const problems = await page.locator('header').evaluate((header) => {
      const bounds = header.getBoundingClientRect();
      const elements = [...header.querySelectorAll('a, button, summary, p')]
        .filter(el => el.getClientRects().length && getComputedStyle(el).visibility !== 'hidden' &&
          !(el.closest('details:not([open])') && el.tagName !== 'SUMMARY'));
      return elements.flatMap(el => {
        const r = el.getBoundingClientRect();
        return r.bottom > bounds.bottom + 1 || r.left < 0 || r.right > innerWidth
          ? [el.textContent?.trim()] : [];
      });
    });
    expect(problems).toEqual([]);
    const nav = page.locator('header nav[aria-label="Main"]');
    const brand = page.locator('header p').first();
    const a = (await nav.boundingBox())!;
    const b = (await brand.boundingBox())!;
    expect(a.x >= b.x + b.width || a.y >= b.y + b.height).toBe(true);
  });
}

test('the install panel names every agent setup connects and offers the desktop bundle', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: 'Get Joltrin' }).click();
  const panel = page.locator('#get-panel');
  await expect(panel).toContainText('Cursor or Antigravity');
  await expect(panel.locator('#desktop-bundle a')).toHaveCount(3);
});

test('the install panel sends other desktop apps to steps that name each one', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: 'Get Joltrin' }).click();
  await page.locator('#desktop-apps-more a').click();
  await expect(page).toHaveURL(/\/docs\/#desktop-apps$/);
  const guide = page.locator('#desktop-apps-guide');
  await expect(guide.getByRole('heading', { name: 'Desktop apps' })).toBeInViewport();
  for (const app of ['ChatGPT', 'GitHub Copilot', 'Cursor and VS Code', 'LM Studio', 'Gemini for Mac', 'OpenCode, goose and Jan', 'Perplexity for Mac']) {
    await expect(guide.locator('li strong', { hasText: app })).toHaveCount(1);
  }
  await expect(guide.locator('a[href$=".mcpb"]')).toHaveCount(3);
});

for (const [width, height] of [[375, 812], [1440, 900]] as const) {
  test(`the hero says how Joltrin differs on the first screen at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await page.goto('/', { waitUntil: 'load' });
    const vs = page.locator('#hero-vs');
    for (const name of ['Policy engines', 'Guardrails', 'Joltrin']) await expect(vs).toContainText(name);
    const box = (await vs.boundingBox())!;
    expect(box.y + box.height).toBeLessThanOrEqual(height);
  });
}

test('the simulated tools note follows the demo link, not the install button', async ({ page }) => {
  await page.goto('/demos/');
  const demo = (await page.getByRole('link', { name: 'Try a safe browser demo' }).boundingBox())!;
  const note = (await page.locator('#hero-demo-safety').boundingBox())!;
  expect(note.y).toBeGreaterThan(demo.y + demo.height);
});

test('an early tap on the offer at the top leads to the Pro plan', async ({ page }) => {
  // Tap as soon as the button is parsed, before the rest of the page.
  await page.addInitScript(() => {
    const watch = new MutationObserver(() => {
      const button = document.getElementById('pro-price-btn');
      if (!button) return;
      watch.disconnect();
      button.click();
      button.click();
    });
    watch.observe(document, { childList: true, subtree: true });
  });
  const errors: string[] = [];
  page.on('pageerror', (error) => errors.push(error.message));
  await page.goto('/');
  await expect(page).toHaveURL(/\/pricing\/#pro$/);
  await expect(page.locator('#pro')).toBeInViewport();
  expect(errors).toEqual([]);
});

test('nothing scrolls sideways on a phone in the arena log or the barrier test docs', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  const wide = () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  await page.goto('/arena/');
  for (const name of ['Kill Worker', 'Fail Node', 'Tx Storm']) {
    await page.getByRole('button', { name }).click();
    await page.waitForTimeout(300);
    expect(await wide(), name).toBeLessThanOrEqual(1);
  }
  await page.goto('/docs/agent-barrier-tests/');
  expect(await wide()).toBeLessThanOrEqual(1);
});

for (const [width, height, screens] of [[375, 812, 3], [768, 1024, 2], [1440, 900, 2]] as const) {
  test(`the homepage ends within ${screens} screens at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await page.goto('/', { waitUntil: 'load' });
    expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBeLessThanOrEqual(height * screens);
  });
}

test('the homepage has six demo cards, and each one opens its demo', async ({ page }) => {
  await page.goto('/', { waitUntil: 'load' });
  const hrefs = await page.locator('#demo-cards .grid a').evaluateAll((all) => all.map((a) => a.getAttribute('href')!));
  expect(hrefs).toHaveLength(6);
  for (const href of hrefs) {
    const url = new URL(href, page.url());
    const reply = await page.goto(url.href, { waitUntil: 'domcontentloaded' });
    expect(reply?.status() ?? 200, href).toBeLessThan(400);
    if (url.hash) await expect(page.locator(url.hash), href).toHaveCount(1);
    await page.goto('/', { waitUntil: 'domcontentloaded' });
  }
});
