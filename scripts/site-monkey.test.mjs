import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { test } from 'node:test';
import { monkey, report } from './site-monkey.mjs';

const pages = {
  '/': '<title>home</title><meta name="viewport" content="width=device-width"><a href="/ok">ok</a><a href="/gone">gone</a><a href="/ok#here">here</a><a href="/ok#nowhere">nowhere</a>',
  '/ok': '<title>ok</title><meta name="viewport" content="width=device-width"><h2 id="here">here</h2>'
    + '<button onclick="notDefined()">crash</button>'
    + '<button onclick="document.body.insertAdjacentHTML(\'beforeend\', \'<p style=width:3000px>wide</p>\')">widen</button>'
    + '<button onclick="fetch(\'/write\', {method: \'POST\'}).catch(() => {})">write</button>',
};

test('finds a dead link, a missing anchor and a crashing button, and never sends a POST', async () => {
  const posts = [];
  const server = createServer((request, response) => {
    if (request.method === 'POST') posts.push(request.url);
    const body = pages[request.url];
    response.writeHead(body ? 200 : 404, { 'content-type': 'text/html' });
    response.end(body || 'not found');
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const base = `http://127.0.0.1:${server.address().port}/`;
  try {
    const result = await monkey(base, { seed: 1, external: false });
    const found = result.findings.join('\n');
    assert.match(found, /broken link \| \/ \| 404 .*\/gone/);
    assert.match(found, /missing anchor \| \/ \| .*#nowhere/);
    assert.match(found, /script error \| \/ok \| .*"crash".*notDefined/);
    assert.match(found, /sideways scroll \| \/ok \| phone, after clicking "widen"/);
    assert.doesNotMatch(found, /#here/);
    assert.deepEqual(posts, []);
    assert.match(report(result, base), /MONKEY_SEED=1 /);
  } finally {
    server.close();
  }
});
