import { test, expect, type Page } from '@playwright/test';
import { spawnSync } from 'node:child_process';
import { chmodSync, mkdirSync, mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const MAC = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36';
const bundle = (os: string) => `https://github.com/SharedCode/joltrin/releases/latest/download/joltrin-mcpb-${os}.mcpb`;

type Config = { name?: string; command: string; args: string[] };

async function openPanel(page: Page) {
  await page.goto('/');
  await page.getByRole('button', { name: 'Get Joltrin' }).click();
}

// Each app has its own link format. All of them must carry the same command.
async function configs(page: Page): Promise<Config[]> {
  const href = async (name: string) => (await page.locator('#one-click').getByRole('link', { name, exact: true }).getAttribute('href'))!;
  const fromBase64 = (link: string) => JSON.parse(Buffer.from(new URL(link).searchParams.get('config')!, 'base64').toString());
  const cursor = await href('Cursor');
  const code = await href('VS Code');
  const studio = await href('LM Studio');
  expect(cursor).toMatch(/^cursor:\/\/anysphere\.cursor-deeplink\/mcp\/install\?name=joltrin&config=/);
  expect(code).toMatch(/^vscode:mcp\/install\?/);
  expect(studio).toMatch(/^lmstudio:\/\/add_mcp\?name=joltrin&config=/);
  return [fromBase64(cursor), JSON.parse(decodeURIComponent(code.slice('vscode:mcp/install?'.length))), fromBase64(studio)];
}

test.describe('on a computer', () => {
  test.use({ userAgent: MAC, hasTouch: false });

  test('the buttons add the same server to each app', async ({ page }) => {
    await openPanel(page);
    await expect(page.locator('#add-claude')).toHaveAttribute('href', bundle('darwin'));
    await expect(page.locator('#phone-note')).toBeHidden();
    const [cursor, code, studio] = await configs(page);
    expect(code.name).toBe('joltrin');
    for (const c of [cursor, code, studio]) {
      expect(c.command).toBe('/bin/sh');
      expect(c.args).toEqual(cursor.args);
    }
  });

  test('the page shows the exact command the buttons add', async ({ page }) => {
    await openPanel(page);
    await page.getByText('Show the command these buttons add').click();
    const shown = page.locator('#one-click-cmd');
    await expect(shown).toBeVisible();
    for (const { args } of await configs(page)) expect(await shown.textContent()).toBe(args[1]);
  });

  test('the command starts an installed server, and installs it first when it is missing', async ({ page, request }) => {
    await openPanel(page);
    const [{ command, args }] = await configs(page);
    const url = args[1].match(/https:\/\/joltrinhq\.com(\/\S+)/)!;
    const served = await request.get(url[1]);
    expect(served.status()).toBe(200);
    expect(await served.text()).toContain('checksum does not match, nothing was installed');

    // A stand-in curl hands over an installer that writes a small server and talks on stdout,
    // which an app would read as a broken reply.
    const home = mkdtempSync(join(tmpdir(), 'one click '));
    const bin = join(home, 'fake');
    mkdirSync(bin);
    writeFileSync(join(bin, 'curl'), `#!/bin/sh
echo "$*" >> "$HOME/curl.log"
cat <<'SH'
echo "Installed, setup skipped: $JOLTRIN_NO_SETUP"
mkdir -p "$HOME/.joltrin/bin"
printf '#!/bin/sh\\nread line; echo "reply to $line"\\n' > "$HOME/.joltrin/bin/sop-mcp-server"
chmod +x "$HOME/.joltrin/bin/sop-mcp-server"
SH
`);
    chmodSync(join(bin, 'curl'), 0o755);
    const start = () => spawnSync(command, args, { input: 'hello\n', encoding: 'utf8', env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` } });
    const first = start();
    expect(first.stdout).toBe('reply to hello\n');
    expect(first.stderr).toContain('setup skipped: 1');
    const second = start();
    expect(second.stdout).toBe('reply to hello\n');
    expect(second.stderr).toBe('');
  });
});

for (const [system, userAgent, os] of [
  ['Windows', 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36', 'win32'],
  ['Linux', 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36', 'linux'],
] as const) {
  test.describe(system, () => {
    test.use({ userAgent, hasTouch: false });
    test('Claude Desktop gets the bundle for this system', async ({ page }) => {
      await openPanel(page);
      await expect(page.locator('#add-claude')).toHaveAttribute('href', bundle(os));
      // The other buttons run a shell command, which Windows does not have.
      await expect(page.locator('#one-click a')).toHaveCount(os === 'win32' ? 1 : 4);
      await expect(page.locator('#one-click-cmd')).toHaveCount(os === 'win32' ? 0 : 1);
    });
  });
}

for (const [device, userAgent] of [
  ['iPhone', 'Mozilla/5.0 (iPhone; CPU iPhone OS 19_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.0 Mobile/15E148 Safari/604.1'],
  ['Android', 'Mozilla/5.0 (Linux; Android 16; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Mobile Safari/537.36'],
] as const) {
  test.describe(device, () => {
    test.use({ userAgent, viewport: { width: 375, height: 812 } });
    test('a phone gets the browser demo, not a download it cannot open', async ({ page }) => {
      await openPanel(page);
      await expect(page.locator('#one-click')).toHaveCount(0);
      await page.getByRole('link', { name: 'Try it on this phone' }).click();
      await expect(page).toHaveURL(/\/agents\/$/);
    });
  });
}
