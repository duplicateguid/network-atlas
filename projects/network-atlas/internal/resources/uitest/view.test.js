import assert from 'node:assert/strict';
import { afterEach, beforeEach, test } from 'node:test';

import { setServerTime } from '../ui/format.js';
import { neighbours, place, rememberList, takeReturn } from '../ui/place.js';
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
    const answer = method === 'POST' ? server.postStatus ?? status : status;
    return new Response(answer === 204 ? null : JSON.stringify(server.detail), { status: answer });
  };
  const handlers = {};
  const controller = new AbortController();
  const notices = [];
  const context = {
    notify: (message) => notices.push(message),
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
    server, root, all, button, notices,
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

const listed = (...ids) => ids.map((id) => ({ id, name: `Device ${id}` }));
const escape = async (target = document.body) => {
  target.dispatch('keydown', { key: 'Escape' });
  await settle();
};

test('the trail steps to the neighbours in the list, without adding history', async () => {
  rememberList(listed('p1', 'p2', 'p3'), 0);
  const page = await open('p2');
  assert.match(page.root.textContent, /‹ Devices/);
  assert.match(page.root.textContent, /2 of 3/);
  await page.click('Previous device: Device p1');
  await page.click('Next device: Device p3');
  assert.deepEqual(document.recorded.replaced, ['#/devices/p1', '#/devices/p3']);
  page.leave();
});

test('an end of the list has its step disabled, and a page outside it has none', async () => {
  rememberList(listed('e1', 'e2'), 0);
  const first = await open('e1');
  assert.equal(first.button('Previous device').getAttribute('disabled'), '');
  assert.equal(first.button('Next device: Device e2').getAttribute('disabled'), null);
  first.leave();
  rememberList(listed('other'), 0);
  const direct = await open('e3');
  assert.doesNotMatch(direct.root.textContent, / of |Previous|Next/);
  direct.leave();
});

test('a shown device is where the list returns to, and a removed one is dropped', async () => {
  takeReturn();
  rememberList(listed('r1', 'r2'), 40);
  const page = await open('r2');
  assert.deepEqual(takeReturn(), { id: 'r2', scrollY: 40 });
  assert.equal(neighbours('r1').next.name, 'Living Room Display');
  await page.emit('device-removed');
  assert.deepEqual([neighbours('r2'), place.last], [null, null]);
  page.leave();
});

test('forgetting a device drops it from the list', async () => {
  rememberList(listed('x1', 'x2'), 0);
  const page = await open('x1');
  await page.click('Forget');
  document.body.querySelectorAll('dialog')[0].querySelectorAll('button')[0].click();
  await settle();
  assert.equal(neighbours('x1'), null);
  page.leave();
});

test('Esc goes to the devices until the view is left, and leaves a field first', async () => {
  const page = await open('k1');
  location.hash = '#/devices/k1';
  page.note().focus();
  await escape(page.note());
  assert.equal(location.hash, '#/devices/k1');
  await escape();
  assert.equal(location.hash, '#/devices');
  location.hash = '#/changes';
  page.leave();
  await escape();
  assert.equal(location.hash, '#/changes');
});

const guess = (id, field, value, confidence = 'high') => ({
  id, field, value, source: 'ai', level: 'suggested', observedAt: serverTime,
  suggestion: { cli: 'claude', model: 'haiku', confidence, rationale: 'Why' },
});

test('the strip says what is suggested and what it would replace', async () => {
  const cases = [
    [[guess('a', 'name', 'N')], 'A name, with high confidence.', null],
    [[guess('a', 'name', 'N'), guess('b', 'type', 'nas'), guess('c', 'model', 'M'), guess('d', 'tags', 'x')],
      'A name, a type, a model and a tag, all with high confidence.', 'Accept all 4'],
    [[guess('a', 'type', 'nas', 'low'), guess('b', 'tags', 'x,y')],
      'A type and 2 tags, the least certain with low confidence.', 'Accept all 2'],
  ];
  for (const [facts, text, accept] of cases) {
    const page = await open('v1', (device) => { device.facts = facts; });
    assert.ok(page.root.textContent.includes(text), page.root.textContent);
    assert.equal(Boolean(page.button(accept ?? 'Accept all 1')), accept !== null);
    page.leave();
  }
  const mine = await open('v2', (device) => {
    device.facts = [guess('a', 'name', 'N'), { id: 'o', field: 'name', value: 'Own', source: 'you', level: 'yours' }];
  });
  assert.match(mine.root.textContent, /Replaces your name\./);
  mine.leave();
});

test('accepting all decides each suggestion and reports it', async () => {
  const page = await open('a1', (device) => { device.facts = [guess('a', 'name', 'N'), guess('b', 'type', 'nas')]; });
  page.server.hold = true;
  await page.click('Accept all 2');
  await page.click('Accept all 2');
  page.server.detail.device.facts = [];
  await page.server.release();
  assert.deepEqual(page.server.sent, [['POST', { action: 'accept' }], ['POST', { action: 'accept' }]]);
  assert.deepEqual(page.notices, ['Accepted 2 of 2 suggestions']);
  assert.equal(page.button('Accept all 2'), undefined);
  page.leave();
});

test('a suggestion replaced meanwhile is not counted, and the page is read again', async () => {
  const page = await open('a2', (device) => { device.facts = [guess('a', 'name', 'N'), guess('b', 'type', 'nas')]; });
  page.server.postStatus = 404;
  page.server.hold = true;
  await page.click('Accept all 2');
  page.server.detail.device.facts = [];
  await page.server.release();
  assert.deepEqual(page.notices, []);
  assert.equal(page.server.sent.length, 2);
  assert.equal(page.button('Accept all 2'), undefined);
  page.leave();
});

test('suggesting again tells when the answer brought nothing new', async () => {
  const page = await open('q1', (device) => { device.enrichment = 'done'; });
  await page.click('Suggest again');
  assert.deepEqual(page.server.sent, [['POST', { action: 'run', deviceId: 'q1' }]]);
  assert.deepEqual(page.notices, ['Suggest again brought nothing new']);
  page.leave();
});

test('no notice for an answer that was not asked for, or before it has arrived', async () => {
  const page = await open('q2', (device) => { device.enrichment = 'done'; });
  await page.emit('device-changed');
  page.server.detail.device.enrichment = 'analysing';
  await page.click('Suggest again');
  assert.equal(page.button('Suggest again').getAttribute('disabled'), '');
  assert.deepEqual(page.notices, []);
  page.leave();
});

test('a second click while the request is sent is ignored', async () => {
  const page = await open('q4', (device) => { device.enrichment = 'done'; });
  page.server.hold = true;
  await page.click('Suggest again');
  await page.click('Suggest again');
  await page.server.release();
  assert.equal(page.server.sent.length, 1);
  assert.deepEqual(page.notices, ['Suggest again brought nothing new']);
  page.leave();
});

test('a refused second request leaves the first to be answered', async () => {
  const page = await open('q5', (device) => { device.enrichment = 'done'; });
  // The page has not heard yet that the first one is being analysed.
  page.server.status = 500;
  page.server.postStatus = 200;
  await page.click('Suggest again');
  page.server.postStatus = 409;
  await page.click('Suggest again');
  assert.equal(page.server.sent.length, 2);
  page.server.status = 200;
  await page.emit('device-changed');
  assert.deepEqual(page.notices, ['Suggest again brought nothing new']);
  page.leave();
});

test('a refused request to suggest again says nothing more', async () => {
  const page = await open('q3', (device) => { device.enrichment = 'done'; });
  page.server.status = 409;
  await page.click('Suggest again');
  assert.deepEqual(page.notices, []);
  page.leave();
});

test('the model is set in a dialog', async () => {
  const page = await open('m1');
  await page.click('Set model');
  const dialog = document.body.querySelectorAll('dialog')[0];
  assert.equal(dialog.querySelector('input').selected, true);
  dialog.querySelector('input').value = 'Mine';
  dialog.querySelector('form').dispatch('submit');
  await settle();
  assert.deepEqual(page.server.sent, [['PATCH', { model: 'Mine' }]]);
  page.leave();
});
