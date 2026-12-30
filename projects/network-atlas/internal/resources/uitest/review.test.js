import assert from 'node:assert/strict';
import { afterEach, beforeEach, test } from 'node:test';

import { setServerTime } from '../ui/format.js';
import { createReview } from '../ui/views/devices/review.js';
import { createEnrichmentStrip } from '../ui/views/devices/status.js';
import view from '../ui/views/devices.js';
import { installDom } from './dom.js';
import { fixture, serverTime } from './helpers.js';

const realFetch = globalThis.fetch;
beforeEach(() => {
  installDom();
  setServerTime(serverTime);
});
afterEach(() => { globalThis.fetch = realFetch; });

const settle = async () => {
  for (let turn = 0; turn < 8; turn += 1) await new Promise((resolve) => { setImmediate(resolve); });
};

const item = (deviceId, change = {}) => ({
  deviceId, factIds: [`f-${deviceId}`], key: `${deviceId}:f-${deviceId}`, name: `New ${deviceId}`, currentName: `old-${deviceId}`,
  unnamed: false, address: '.31', details: ['Peripheral', 'Plug'], tags: ['smart-home'], rationale: 'Why', confidence: 'high',
  replaces: [], ticked: true, ...change,
});

function mountReview() {
  const accepted = [];
  let cancelled = 0;
  const review = createReview({ onAccept: (items) => accepted.push(items), onCancel: () => { cancelled += 1; } });
  document.body.append(review.node);
  const boxes = () => review.node.querySelectorAll('input');
  const button = (name) => review.node.querySelectorAll('button').find((node) => node.textContent === name);
  const tick = (index, checked) => {
    boxes()[index].checked = checked;
    boxes()[index].dispatch('change');
  };
  return { review, accepted, boxes, button, tick, cancelled: () => cancelled };
}

test('a row says what is proposed, with a labelled checkbox', () => {
  const { review, boxes, button, cancelled } = mountReview();
  review.update([
    item('a'),
    item('b', { name: '', confidence: 'low', ticked: false, tags: [], details: [], rationale: '', address: '' }),
    item('c', { name: 'old-c', confidence: 'medium' }),
    item('d', { unnamed: true, replaces: ['Name', 'Type'], ticked: false }),
  ], false);
  const text = review.node.textContent;
  assert.match(text, /Low-confidence guesses, and any that would replace what you typed, start unticked\./);
  assert.match(text, /New anow old-a, \.31Peripheral · Plug\+ smart-homeWhyHigh/);
  assert.match(text, /old-bname unchangedLow/);
  assert.match(text, /old-cname unchanged, \.31.*Medium/);
  assert.match(text, /New dnow unnamed, \.31.*Replaces your name and type\./);
  assert.deepEqual(boxes().map((box) => box.checked), [true, false, true, false]);
  for (const box of boxes()) {
    const label = review.node.querySelectorAll('label').find((node) => node.getAttribute('for') === box.getAttribute('id'));
    assert.ok(label);
  }
  button('Cancel').click();
  assert.equal(cancelled(), 1);
});

test('accept takes the ticked ones, and is disabled with none or while running', () => {
  const { review, accepted, button, tick } = mountReview();
  review.update([item('a'), item('b', { ticked: false })], false);
  button('Accept ticked').click();
  assert.deepEqual(accepted.at(-1).map(({ deviceId }) => deviceId), ['a']);
  tick(0, false);
  assert.equal(button('Accept ticked').disabled, true);
  tick(1, true);
  assert.equal(button('Accept ticked').disabled, false);
  review.update([item('a'), item('b', { ticked: false })], true);
  assert.equal(button('Accept ticked').disabled, true);
});

test('ticks and focus survive updates, and a changed suggestion starts again', () => {
  const { review, boxes, tick } = mountReview();
  review.update([item('a'), item('b')], false);
  tick(0, false);
  tick(1, false);
  boxes()[1].focus();
  const second = boxes()[1];
  review.update([item('a'), item('b')], false);
  assert.equal(boxes()[1], second);
  review.update([item('a', { currentName: 'renamed' }), item('b')], false);
  assert.deepEqual(boxes().map((box) => box.checked), [false, false]);
  assert.equal(document.activeElement, boxes()[1]);
  review.update([item('a'), item('b', { key: 'b:f-new' })], false);
  assert.deepEqual(boxes().map((box) => box.checked), [false, true]);
  assert.equal(document.activeElement, boxes()[1]);
  review.reset();
  review.update([item('a')], false);
  assert.deepEqual(boxes().map((box) => box.checked), [true]);
  review.focus();
  assert.equal(document.activeElement, boxes()[0]);
});

test('the strip offers accept all for any suggestion, also with enrichment off', () => {
  let asked = 0;
  const strip = createEnrichmentStrip(() => { asked += 1; });
  const accept = strip.node.querySelectorAll('button')[0];
  // The button and the link wrap as one, apart from the sentences.
  const [link] = strip.node.querySelectorAll('a');
  assert.equal(link.parentNode, accept.parentNode);
  assert.equal(accept.parentNode.getAttribute('class'), 'row strip-actions');
  const off = { enabled: false, waiting: 0, enriched: 0, suggestionsWaiting: 0, callsToday: 0, dailyLimit: 5 };
  strip.update(off, false);
  assert.deepEqual([strip.node.hidden, accept.hidden], [true, true]);
  strip.update(off, true);
  assert.deepEqual([strip.node.hidden, accept.hidden], [false, false]);
  assert.match(strip.node.textContent, /Turned off\..*Settings/);
  strip.update(off);
  assert.equal(accept.hidden, false);
  strip.update(null, true);
  accept.click();
  assert.equal(asked, 1);
});

const suggestion = (id, field, value, confidence = 'high') => ({
  id, field, value, source: 'ai', level: 'suggested', observedAt: serverTime,
  suggestion: { cli: 'claude', model: 'haiku', confidence, rationale: 'Why' },
});

/** The devices view, with a suggestion on the first two devices. */
async function open(statuses = {}, answered = (device) => device) {
  const list = fixture().devices;
  for (const device of list.devices) device.facts = [];
  list.devices[0].facts = [suggestion('f1', 'model', 'Eero 7')];
  list.devices[1].facts = [suggestion('f2', 'tags', 'office', 'low')];
  const sent = [];
  globalThis.fetch = async (url, { method }) => {
    if (method === 'GET') return new Response(JSON.stringify(list));
    const [, deviceId, factId] = /devices\/([^/]+)\/suggestions\/(.+)/.exec(url);
    sent.push(factId);
    const status = statuses[factId] ?? 200;
    const device = list.devices.find(({ id }) => id === deviceId);
    if (status !== 500) device.facts = [];
    return new Response(JSON.stringify(status === 200 ? { network: list.network, device: answered(device) } : { error: 'No' }), { status });
  };
  const notices = [];
  const context = {
    query: new URLSearchParams(), signal: new AbortController().signal, setNetwork: () => {},
    notify: (...notice) => notices.push(notice), on: () => {}, every: () => {},
  };
  const root = document.createElement('div');
  document.body.append(root);
  const leave = view.mount(root, context);
  await settle();
  const button = (name) => root.querySelectorAll('button').find((node) => node.textContent === name);
  const group = () => root.querySelectorAll('div').find((node) => node.getAttribute('aria-label') === 'Accept AI suggestions');
  const click = async (name) => {
    button(name).focus();
    button(name).click();
    await settle();
  };
  const tickAll = () => {
    for (const box of group().querySelectorAll('input')) {
      box.checked = true;
      box.dispatch('change');
    }
  };
  return { list, root, sent, notices, button, group, click, tickAll, leave };
}

test('the review opens above the search, and cancel closes it', async () => {
  const page = await open();
  assert.equal(page.group().hidden, true);
  await page.click('Accept all AI suggestions');
  assert.equal(page.group().hidden, false);
  assert.equal(document.activeElement, page.group().querySelectorAll('input')[0]);
  await page.click('Cancel');
  assert.equal(page.group().hidden, true);
  assert.equal(document.activeElement, page.button('Accept all AI suggestions'));
  page.leave();
});

test('what is left stays in the review, and the last closes it', async () => {
  const page = await open();
  await page.click('Accept all AI suggestions');
  await page.click('Accept ticked');
  assert.deepEqual(page.sent, ['f1']);
  assert.deepEqual(page.notices, [['Accepted suggestions for 1 device.', 'violet']]);
  assert.equal(page.group().hidden, false);
  assert.equal(page.group().querySelectorAll('input').length, 1);
  page.tickAll();
  await page.click('Accept ticked');
  assert.equal(page.group().hidden, true);
  assert.equal(page.button('Accept all AI suggestions').hidden, true);
  page.leave();
});

test('the list is read again after accepting, as an answer can be older than an event', async () => {
  const page = await open({}, (device) => ({ ...device, name: 'Older name' }));
  page.list.devices[0].name = 'Newer name';
  await page.click('Accept all AI suggestions');
  await page.click('Accept ticked');
  assert.match(page.root.textContent, /Newer name/);
  assert.doesNotMatch(page.root.textContent, /Older name/);
  page.leave();
});

test('replaced suggestions are counted, and a failure is left to acceptAll', async () => {
  const cases = [
    { statuses: { f1: 404 }, notices: [['Accepted suggestions for 1 device. 1 suggestion replaced meanwhile and not accepted.', 'amber']] },
    { statuses: { f1: 404, f2: 404 }, notices: [['2 suggestions replaced meanwhile and not accepted.', 'amber']] },
    { statuses: { f1: 500 }, notices: [['No', 'red']] },
  ];
  for (const { statuses, notices } of cases) {
    const page = await open(statuses);
    await page.click('Accept all AI suggestions');
    page.tickAll();
    await page.click('Accept ticked');
    assert.deepEqual(page.notices, notices);
    page.leave();
    document.body.replaceChildren();
  }
});
