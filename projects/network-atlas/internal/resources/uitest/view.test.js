import assert from 'node:assert/strict';
import { afterEach, beforeEach, test } from 'node:test';

import { setServerTime } from '../ui/format.js';
import view from '../ui/views/device.js';
import { installDom } from './dom.js';
import { fixture, serverTime } from './helpers.js';

const realFetch = globalThis.fetch;
beforeEach(() => {
  installDom();
  setServerTime(serverTime);
});
afterEach(() => { globalThis.fetch = realFetch; });

const settle = async () => {
  for (let turn = 0; turn < 5; turn += 1) await new Promise((resolve) => { setImmediate(resolve); });
};

const suggestion = (id, value) => ({
  id, field: 'name', value, source: 'ai', level: 'suggested', observedAt: serverTime,
  suggestion: { cli: 'claude', model: 'haiku', confidence: 'low', rationale: 'Why' },
});

/**
 * A mounted device view. server.detail is what a GET answers; each request
 * waits while server.hold is set, until server.release is called.
 */
async function open(id, change = () => {}) {
  const detail = fixture().device;
  detail.device.id = id;
  change(detail.device);
  const server = { detail, sent: [], status: 200, hold: false, waiting: [] };
  server.release = async () => {
    server.hold = false;
    for (const resolve of server.waiting.splice(0)) resolve();
    await settle();
  };
  globalThis.fetch = async (url, { method, body }) => {
    const edit = body ? JSON.parse(body) : undefined;
    if (method !== 'GET') server.sent.push([method, edit]);
    if (server.hold) await new Promise((resolve) => { server.waiting.push(resolve); });
    if (method === 'PATCH') Object.assign(server.detail.device, edit, edit.note === undefined ? {} : { note: edit.note.trim() });
    const status = method === 'DELETE' && server.status === 200 ? 204 : server.status;
    return new Response(status === 204 ? null : JSON.stringify(server.detail), { status });
  };
  const handlers = {};
  const controller = new AbortController();
  const context = {
    params: { id }, signal: controller.signal, setNetwork: () => {}, setTitle: () => {}, every: () => {},
    on: (type, handler) => { handlers[type] = handler; },
    attempt: async (action) => { try { return await action(); } catch { return undefined; } },
  };
  const root = document.createElement('div');
  document.body.append(root);
  const leave = view.mount(root, context);
  await settle();

  const all = (selector) => root.querySelectorAll(selector);
  const button = (name) => [...document.body.querySelectorAll('button')].find((node) => (node.getAttribute('aria-label') ?? node.textContent) === name);
  return {
    server, root, all, button,
    note: () => all('textarea')[0],
    status: () => all('p').find((node) => node.getAttribute('role') === 'status')?.textContent,
    type(text) {
      this.note().value = text;
      this.note().dispatch('input');
    },
    async click(name) {
      button(name).focus();
      button(name).click();
      await settle();
    },
    async emit(type, event = { deviceId: id }) {
      handlers[type](event);
      await settle();
    },
    leave: () => {
      controller.abort();
      leave();
      root.remove();
    },
  };
}

test('a typed note survives an update, and a change underneath it is told', async () => {
  const page = await open('n1');
  page.type('mine');
  await page.emit('device-changed');
  assert.deepEqual([page.note().value, page.status()], ['mine', '']);
  page.server.detail.device.note = 'theirs';
  await page.emit('device-changed');
  assert.equal(page.note().value, 'mine');
  assert.match(page.status(), /^The stored note changed/);
  await page.click('Discard');
  assert.deepEqual([page.note().value, page.status()], ['theirs', '']);
});

test('a draft is restored after leaving, with the hint if the note changed meanwhile', async () => {
  const cases = [['d1', undefined, ''], ['d2', 'theirs', 'The stored note changed']];
  for (const [id, meanwhile, hint] of cases) {
    const first = await open(id);
    first.type('draft');
    first.leave();
    const again = await open(id, (device) => { device.note = meanwhile ?? device.note; });
    assert.equal(again.note().value, 'draft');
    assert.equal(again.status().slice(0, hint.length), hint);
    again.leave();
  }
});

test('a saved note is shown as trimmed and announced, unless typed on', async () => {
  const page = await open('s1');
  page.type('  text  ');
  await page.click('Save note');
  assert.deepEqual([page.note().value, page.status()], ['text', 'Note saved']);
  page.server.hold = true;
  page.type('more');
  await page.click('Save note');
  page.type('more still');
  await page.server.release();
  assert.deepEqual([page.note().value, page.status()], ['more still', 'Note saved']);
});

test('focus stays on the same decision, or goes to the section', async () => {
  const page = await open('f1', (device) => { device.facts = [suggestion('b', 'Beta')]; });
  const name = 'Accept Name Beta';
  page.button(name).focus();
  page.server.detail.device.facts = [suggestion('a', 'Alpha'), suggestion('b', 'Beta')];
  await page.emit('device-changed');
  assert.equal(document.activeElement, page.button(name));
  page.server.detail.device.facts = [suggestion('a', 'Alpha')];
  await page.emit('device-changed');
  assert.equal(document.activeElement.getAttribute('aria-labelledby'), 'device-identity');
});

test('a removal from elsewhere keeps the unsaved note to copy', async () => {
  const page = await open('g1');
  page.type('keep me');
  await page.emit('device-removed');
  assert.match(page.root.textContent, /removed or merged/);
  assert.deepEqual([page.note().value, page.note().getAttribute('readonly')], ['keep me', '']);
  page.leave();
  const again = await open('g1');
  assert.equal(again.note().value, 'keep me');
});

test('a gone device with nothing typed shows no note', async () => {
  const page = await open('g2');
  await page.emit('device-removed');
  assert.equal(page.all('textarea').length, 0);
});

test('forgetting it oneself throws the note away, even if the event comes first', async () => {
  const page = await open('g3');
  page.type('secret');
  page.server.hold = true;
  await page.click('Forget');
  document.body.querySelectorAll('dialog')[0].querySelectorAll('button')[0].click();
  await settle();
  await page.emit('device-removed');
  await page.server.release();
  assert.equal(location.hash, '#/devices');
  page.leave();
  assert.equal((await open('g3')).note().value, fixture().device.device.note ?? '');
});

test('a late answer does not bring back a gone device', async () => {
  for (const [id, status] of [['l1', 200], ['l2', 500]]) {
    const page = await open(id);
    page.server.hold = true;
    page.server.status = status;
    await page.emit('device-changed');
    await page.emit('device-removed');
    await page.server.release();
    assert.match(page.root.textContent, /removed or merged/);
    assert.doesNotMatch(page.root.textContent, /Device unavailable|Presence/);
    page.leave();
  }
});

test('one tag is removed at a time, and focus does not move to the next', async () => {
  const page = await open('t1', (device) => { device.tags = ['a', 'b']; });
  page.server.hold = true;
  await page.click('Remove tag a');
  await page.click('Remove tag b');
  await page.server.release();
  assert.deepEqual(page.server.sent, [['PATCH', { tags: ['b'] }]]);
  assert.equal(document.activeElement.getAttribute('aria-label'), 'Device');
  await page.click('Remove tag b');
  assert.deepEqual(page.server.sent.at(-1), ['PATCH', { tags: [] }]);
});

test('the heatmap says what it covers', async () => {
  const page = await open('h1');
  assert.match(page.root.textContent, /30 days, 6-hour blocks/);
});
