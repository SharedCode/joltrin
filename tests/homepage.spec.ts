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
    await expect(h1).toContainText(/delete production/i);
    await expect(h1).toContainText(/who.s stopping it/i);
    await expect(page.getByRole('link', { name: /try a safe browser demo/i })).toHaveAttribute('href', /agents/);
    await expect(page.getByRole('link', { name: /watch the short demo/i })).toHaveAttribute('href', '#demo-video');
    // The hero text must sit inside the viewport, not be clipped by an overflowing child.
    const fits = await page.evaluate(() => {
      const r = document.querySelector('h1')!.getBoundingClientRect();
      return r.left >= 0 && r.right <= window.innerWidth;
    });
    expect(fits, 'the headline fits the viewport').toBe(true);
  });

  test('headline and the one primary action are in the first screen, and the engine is not preloaded', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const vh = page.viewportSize()!.height;
    const h1 = await page.getByRole('heading', { level: 1 }).boundingBox();
    expect(h1!.y + h1!.height, 'the headline ends inside the first screen').toBeLessThan(vh);
    const cta = await page.getByRole('link', { name: /try a safe browser demo/i }).boundingBox();
    expect(cta!.y + cta!.height, 'the primary action ends inside the first screen').toBeLessThan(vh);
    await expect(page.locator('link[rel="preload"][href$="sop.wasm"]')).toHaveCount(0);
  });

  test('the 6 MB engine downloads only after the visitor interacts', async ({ page }) => {
    let fetched = 0;
    await page.route('**/sop.wasm', (route) => { fetched++; route.continue(); });
    await page.goto('/', { waitUntil: 'load' });
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
    expect(fetched, 'no engine download before any interaction').toBe(0);
    await page.getByRole('link', { name: /try a safe browser demo/i }).hover();
    await expect.poll(() => fetched).toBeGreaterThan(0);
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

  test('hero shows the blocked then allowed sequence', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const ex = page.locator('#hero-example');
    await expect(ex).toContainText('backup_validated missing');
    await expect(ex).toContainText('backup_taken missing');
    await expect(ex.getByText('BLOCKED')).toHaveCount(2);
    await expect(ex.getByText('ALLOWED')).toHaveCount(3);
  });

  test('block result section shows the payload fields and the replan reading', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const section = page.locator('#block-result');
    for (const field of ['blocked_by', 'missing_state', 'established_by_steps']) {
      await expect(section).toContainText(field);
    }
    await expect(section).toContainText(/replan/i);
  });

  test('the what-is-real section lists what is implemented, deployed and demonstrated', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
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
    await page.goto('/', { waitUntil: 'domcontentloaded' });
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
    await expect(btn).toHaveAttribute('href', '#demo-video');
    await expect(page.locator('#demo-video-play')).toHaveCount(1);
  });

  test('explains how to test the barrier with your own AI agent', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const section = page.locator('#test-your-agent');
    await expect(section).toContainText('No Go needed');
    await expect(section).toContainText('curl -fsSL https://raw.githubusercontent.com/SharedCode/joltrin/master/scripts/install.sh | sh');
    await expect(section).toContainText('irm https://raw.githubusercontent.com/SharedCode/joltrin/master/scripts/install.ps1 | iex');
    await expect(section).toContainText('powershell -NoProfile -ExecutionPolicy Bypass -Command "irm https://raw.githubusercontent.com/SharedCode/joltrin/master/scripts/install.ps1 | iex"');
  });

  test('shows how to drive the barrier from LangGraph and says the offline policy is not a model', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const section = page.locator('#test-your-agent');
    await expect(section).toContainText('Or drive it from LangGraph');
    await expect(section).toContainText('The policy is not a language model');
    await expect(section).toContainText("BLOCKED missing backup_validated, run first: ['validate_backup']");
    await expect(section.getByRole('link', { name: 'Source and setup' })).toHaveAttribute('href', /examples\/langgraph_agent$/);
  });

  test('four live experiences are linked right after the hero', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const strip = page.locator('#live-experiences');
    await expect(strip.locator('a')).toHaveCount(4);
    await expect(strip.locator('a[href="#under-the-hood"]')).toBeVisible();
    await expect(strip.locator('a[href="./arena/"]')).toBeVisible();
    await expect(strip.locator('a[href="./btree/"]')).toBeVisible();
    await expect(strip.locator('a[href="./agents/"]')).toBeVisible();
  });

  test('agent team demo replays blocked and allowed calls for both scenarios', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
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

  test('agent feedback callout explains the structured block and shows the replay', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const callout = page.locator('#agent-feedback');
    await expect(callout).toContainText('A block is feedback, not a dead end');
    await expect(callout).toContainText('which rule tripped');
    await expect(callout.getByRole('link', { name: /agent test results/i })).toHaveAttribute('href', /AGENT_BARRIER_TESTS\.md#does-the-agent-act-on-the-block-feedback/);
    const img = callout.locator('img');
    await img.scrollIntoViewIfNeeded();
    await expect(img).toBeVisible();
    await expect.poll(() => img.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(0);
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
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const pricing = page.locator('#pricing');
    await expect(pricing).toContainText('Move to Pro when');
    await expect(pricing).toContainText('Move to Enterprise when');
    await expect(pricing.getByRole('link', { name: /try the barrier in your browser/i })).toBeVisible();
  });

  test('pricing says what Private Intent is today and what is only planned for teams', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const pricing = page.locator('#pricing');
    const free = pricing.locator('li', { hasText: 'your rules, signed approvals and receipts for one owner' });
    await expect(free.getByRole('link', { name: 'Private Intent' })).toHaveAttribute('href', './private-intent/');
    const team = pricing.locator('li', { hasText: 'Private Intent for teams' });
    await expect(team).toContainText('Planned');
    await expect(team.getByRole('link', { name: /private intent for teams/i })).toHaveAttribute('href', './private-intent/#pro');
  });

  test('pricing shows open source, Pro, and Enterprise contact without live-checkout claims', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const pricing = page.locator('#pricing');
    await expect(pricing).toContainText('$0');
    await expect(pricing).toContainText('$9.99');
    await expect(pricing.getByRole('button', { name: /talk to us/i })).toBeVisible();
    await expect(pricing.getByRole('button', { name: /request pro/i })).toBeVisible();
    const text = (await pricing.innerText()).toLowerCase();
    for (const claim of ['instant workspace', 'apple pay', 'google pay', 'automated stripe', 'most popular']) {
      expect(text, `pricing must not say "${claim}"`).not.toContain(claim);
    }
  });

  async function openProModal(page) {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    await waitForWasmReady(page);
    const modal = page.locator('#pro-checkout-modal');
    // Starting the engine reflows the long page, and under load the first click can land on the wrong
    // element. Retry the click until the modal opens instead of failing on that one miss.
    await expect(async () => {
      await page.locator('#pricing').getByRole('button', { name: /request pro/i }).click();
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
    expect(home).toContain('property="og:title" content="Your AI agent wants to delete production.');
    expect(home).toContain('name="twitter:title" content="Your AI agent wants to delete production.');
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
      await page.goto('/', { waitUntil: 'domcontentloaded' });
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
    await page.goto('/', { waitUntil: 'domcontentloaded' });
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
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    await expect(page.locator('#form-status-alert')).toHaveAttribute('role', 'status');
    await expect(page.locator('#form-status-alert')).toHaveAttribute('aria-live', 'polite');
  });

  test.describe('scroll story', () => {
    test('scrolling lights up the opening line and steps through the five decisions', async ({ page }) => {
      await page.goto('/', { waitUntil: 'domcontentloaded' });
      await expect(page.locator('html')).toHaveClass(/js-story/);

      const total = await page.locator('.story-words .w').count();
      // The story sits below the hero, so scroll relative to where it starts.
      const [storyTop, introHeight] = await page.locator('.story-intro').evaluate((el) => [
        el.getBoundingClientRect().top + window.scrollY,
        (el as HTMLElement).offsetHeight,
      ]);
      await page.evaluate((y) => window.scrollTo(0, y), storyTop + introHeight * 0.9);
      await expect.poll(() => page.locator('.story-words .w.lit').count()).toBe(total);

      const pin = page.locator('.story-pin');
      const [top, height, vh] = await pin.evaluate((el) => [
        el.getBoundingClientRect().top + window.scrollY,
        (el as HTMLElement).offsetHeight,
        window.innerHeight,
      ]);
      const track = height - vh;
      const stepAt = (n: number) => top + track * ((n + 0.5) / 5);

      await page.evaluate((y) => window.scrollTo(0, y), stepAt(0));
      await expect(page.locator('.story-row.on')).toHaveCount(1);
      await expect(page.locator('.story-verdict .v-block')).toHaveClass(/show/);
      await expect(page.locator('.story-verdict')).toHaveAttribute('data-decision', 'blocked');
      expect(await page.locator('.story-verdict').evaluate((el) => getComputedStyle(el, '::after').animationName))
        .toBe('story-decision-blocked');

      await page.emulateMedia({ reducedMotion: 'reduce' });
      await page.evaluate((y) => window.scrollTo(0, y), stepAt(4));
      await expect(page.locator('.story-row.on')).toHaveCount(5);
      await expect(page.locator('.story-verdict .v-allow')).toHaveClass(/show/);
      await expect(page.locator('.story-verdict .v-block')).not.toHaveClass(/show/);
      await expect(page.locator('.story-verdict')).toHaveAttribute('data-decision', 'allowed');
      expect(await page.locator('.story-verdict').evaluate((el) => getComputedStyle(el, '::after').animationName))
        .toBe('none');
    });

    test('the runbook rows play on their own once the stage is on screen', async ({ page }) => {
      await page.goto('/', { waitUntil: 'domcontentloaded' });
      const [top, vh] = await page.locator('.story-pin').evaluate((el) => [el.getBoundingClientRect().top + window.scrollY, window.innerHeight]);
      // Park just inside the stage and do not scroll again.
      await page.evaluate((y) => window.scrollTo(0, y), top - vh * 0.3);
      await expect(page.locator('.story-row.on')).toHaveCount(5, { timeout: 8_000 });
      await expect(page.locator('.story-verdict .v-allow')).toHaveClass(/show/);
    });

    test('a scroll hint shows at the top and goes away once the visitor scrolls', async ({ page }) => {
      await page.goto('/', { waitUntil: 'domcontentloaded' });
      const hint = page.locator('#story-hint');
      await expect(hint).toBeVisible();
      await expect(hint).toContainText('Scroll down to continue');
      const storyTop = await page.locator('.story-intro').evaluate((el) => el.getBoundingClientRect().top + window.scrollY);
      await page.evaluate((y) => window.scrollTo(0, y), storyTop + 200);
      await expect(hint).toHaveClass(/gone/);
      await page.evaluate((y) => window.scrollTo(0, y), storyTop);
      await expect(hint).not.toHaveClass(/gone/);
    });

    test('reduced motion renders the finished story with no scripted pinning', async ({ page }) => {
      await page.emulateMedia({ reducedMotion: 'reduce' });
      await page.goto('/', { waitUntil: 'domcontentloaded' });
      await expect(page.locator('html')).not.toHaveClass(/js-story/);
      await expect(page.locator('.story-row')).toHaveCount(5);
      for (const row of await page.locator('.story-row').all()) {
        await expect(row).toHaveCSS('opacity', '1');
      }
      const position = await page.locator('.story-stage').evaluate((el) => getComputedStyle(el).position);
      expect(position).not.toBe('sticky');
      await expect(page.locator('#story-hint')).toBeHidden();
    });
  });

  test('the first section after the scroll story is fully opaque when it comes into view', async ({ page }) => {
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
  test('hero names the problem and the FAQ says Request Pro opens a ticket and nothing is charged on the page', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    await expect(page.getByRole('heading', { level: 1 })).toContainText(/delete production/i);
    await expect(page.locator('#faq details')).toHaveCount(5);
    const buy = page.locator('#faq details').last();
    await expect(buy).toContainText('opens a ticket');
    await expect(buy).toContainText('never charged');
  });

  test('Request Pro opens above the hero and nothing on the page paints over it', async ({ page }) => {
    await page.goto('/', { waitUntil: 'domcontentloaded' });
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
    const link = page.locator('header nav[aria-label="Main"] a[href="./about/"]');
    await expect(link).toBeVisible();
    await link.click();
    await expect(page).toHaveURL(/\/about\/$/);
    await expect(page.getByRole('heading', { level: 1, name: 'The people behind Joltrin' })).toBeVisible();
  });

  test('phone menu lists the founder page', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 800 });
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    await page.locator('#mobile-menu-btn').click();
    await expect(page.locator('#mobile-menu-panel a[href="./about/"]')).toBeVisible();
  });
});

test.describe('Founder page is visible on the first screen', () => {
  for (const [width, height] of [[375, 812], [1440, 900]] as const) {
    test(`Meet the founder button is on the first screen at ${width}px`, async ({ page }) => {
      await page.setViewportSize({ width, height });
      await page.goto('/', { waitUntil: 'domcontentloaded' });
      const button = page.locator('#hero-about-link');
      await expect(button).toBeVisible();
      const box = (await button.boundingBox())!;
      expect(box.y + box.height).toBeLessThanOrEqual(height);
      await button.click();
      await expect(page).toHaveURL(/\/about\/$/);
    });
  }

  test('header shows an About button from laptop width up', async ({ page }) => {
    await page.setViewportSize({ width: 1100, height: 800 });
    await page.goto('/', { waitUntil: 'domcontentloaded' });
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
    const visible = await page.locator('header a[href="./about/"]').evaluateAll((els) =>
      els.filter((e) => { const r = e.getBoundingClientRect(); const s = getComputedStyle(e); return r.width > 0 && r.height > 0 && s.visibility !== 'hidden'; }).length);
    expect(visible, `${width}px shows About ${visible} times in the header`).toBe(1);
  }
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

test('on a phone the last two hero buttons share a row', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/', { waitUntil: 'load' });
  const secure = (await page.locator('#hero-secure-link').boundingBox())!;
  const star = (await page.locator('#hero-star-link').boundingBox())!;
  expect(Math.abs(secure.y - star.y)).toBeLessThan(5);
  expect(star.x + star.width).toBeLessThanOrEqual(375);
});

test('the install panel names every agent setup connects and offers the desktop bundle', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: 'Get Joltrin' }).click();
  const panel = page.locator('#get-panel');
  await expect(panel).toContainText('Cursor or Antigravity');
  await expect(panel.locator('#desktop-bundle a')).toHaveCount(3);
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
  await page.goto('/');
  const demo = (await page.getByRole('link', { name: 'Try a safe browser demo' }).boundingBox())!;
  const note = (await page.locator('#hero-demo-safety').boundingBox())!;
  expect(note.y).toBeGreaterThan(demo.y + demo.height);
});

test('an early tap on Buy now opens the form once the page has loaded', async ({ page }) => {
  // Tap as soon as the button is parsed, before the script that opens the form.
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
  await expect(page.locator('#pro-checkout-modal')).toBeVisible();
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
