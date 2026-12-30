import assert from 'node:assert/strict';
import { afterEach, beforeEach, test } from 'node:test';

import { setServerTime } from '../ui/format.js';
import { place, showDevice, takeReturn } from '../ui/place.js';
import view from '../ui/views/devices.js';
import { installDom } from './dom.js';
import { fixture, serverTime } from './helpers.js';

const realFetch = globalThis.fetch;
beforeEach(() => {
  installDom();
  setServerTime(serverTime);
  takeReturn(); // or a test would inherit the one before
  Object.assign(place, { filter: 'all', search: '', last: null });
});
afterEach(() => { globalThis.fetch = realFetch; });

const settle = async () => {
  for (let turn = 0; turn < 5; turn += 1) await new Promise((resolve) => { setImmediate(resolve); });
};

const suggestion = (id, field, value, confidence = 'high') => ({
  id, field, value, source: 'ai', level: 'suggested', observedAt: serverTime,
  suggestion: { cli: 'claude', model: 'haiku', confidence, rationale: 'Why' },
});

const withSuggestions = (list, facts) => {
  for (const device of list.devices) device.facts = facts[device.id] ?? [];
};

/** A mounted devices view. server.list is what a GET answers. */
async function open({ change = () => {}, query = '', status = 200, before = () => {} } = {}) {
  const list = fixture().devices;
  change(list);
  const server = { list, sent: [], status, statuses: {} };
  globalThis.fetch = async (url, { method, body }) => {
    if (method === 'GET') {
      const answer = server.status === 200 ? server.list : { error: 'Database busy' };
      return new Response(JSON.stringify(answer), { status: server.status });
    }
    server.sent.push([method, url, JSON.parse(body)]);
    const [, deviceId, factId] = /devices\/([^/]+)(?:\/suggestions\/(.+))?/.exec(url);
    const code = server.statuses[factId] ?? 200;
    const device = server.list.devices.find(({ id }) => id === deviceId);
    if (code === 200) device.facts = device.facts.filter(({ id }) => id !== factId);
    return new Response(JSON.stringify(code === 200 ? { network: list.network, device } : { error: 'Gone' }), { status: code });
  };
  const handlers = {};
  const timers = [];
  const notices = [];
  const controller = new AbortController();
  const context = {
    query: new URLSearchParams(query), signal: controller.signal, setNetwork: () => {},
    notify: (...notice) => notices.push(notice),
    on: (type, handler) => { handlers[type] = handler; },
    every: (ms, action) => timers.push(action),
    attempt: async (action) => { try { return await action(); } catch { return undefined; } },
  };
  const main = document.createElement('main');
  main.setAttribute('tabindex', '-1');
  const root = document.createElement('div');
  main.append(root);
  document.body.append(main);
  const leave = view.mount(root, context);
  before(main);
  await settle();

  const all = (selector) => root.querySelectorAll(selector);
  const rows = () => all('tbody')[0].querySelectorAll('tr');
  const links = () => rows().map((row) => row.querySelector('a').textContent);
  const button = (name) => all('button').find((node) => node.textContent === name);
  return {
    server, root, main, all, rows, links, button, notices, timers,
    row: (name) => rows().find((row) => row.querySelector('a').textContent === name),
    async click(name) {
      button(name).click();
      await settle();
    },
    async emit(type, event) {
      handlers[type](event);
      await settle();
    },
    leave: () => {
      controller.abort();
      leave();
      main.remove();
    },
  };
}

test('one centred column, with a link and a hidden arrow for each row', async () => {
  const page = await open();
  assert.equal(page.all('section')[0].getAttribute('class'), 'centred stack');
  assert.equal(page.all('aside').length, 0);
  const row = page.row('Home Gateway');
  assert.equal(row.querySelector('a').getAttribute('href'), '#/devices/d1');
  const last = row.childNodes.at(-1);
  assert.deepEqual([last.textContent, last.getAttribute('aria-hidden')], ['\u203a', 'true']);
});

test('a plain click in a row opens it, unless it is on the link or selects text', async () => {
  const page = await open();
  const cell = page.row('Home Gateway').childNodes[1];
  const cases = [
    { event: { ctrlKey: true } }, { event: { metaKey: true } }, { event: { shiftKey: true } },
    { event: { altKey: true } }, { event: { button: 1 } }, { event: {}, selected: 'text' },
    { event: {}, onLink: true },
  ];
  for (const { event, selected = '', onLink } of cases) {
    document.selectedText = selected;
    (onLink ? page.row('Home Gateway').querySelector('a') : cell).dispatch('click', { ...event });
    assert.equal(location.hash, '');
  }
  document.selectedText = '';
  cell.dispatch('click');
  assert.equal(location.hash, '#/devices/d1');
});

test('a contact in the scope opens its device', async () => {
  const page = await open();
  const contacts = page.all('g').filter((node) => node.getAttribute('class')?.startsWith('contact'));
  assert.ok(contacts.length > 1);
  for (const contact of contacts.slice(0, 2)) {
    location.hash = '';
    contact.dispatch('click');
    assert.match(location.hash, /^#\/devices\/d\d+$/);
  }
});

test('the banner opens one new device, and filters to several', async () => {
  const one = await open();
  const link = one.all('a').find((node) => node.textContent === 'Open');
  assert.match(link.getAttribute('href'), /^#\/devices\//);
  assert.equal(one.button('Review'), undefined);
  one.leave();

  const two = await open({ change: (list) => { for (const device of list.devices.slice(0, 2)) device.new = true; } });
  await two.click('Review');
  assert.equal(place.filter, 'new');
  assert.equal(two.rows().length, two.server.list.devices.filter((device) => device.new).length);
});

test('marking a new device known sends the edit and takes over the answer', async () => {
  const page = await open();
  await page.click('Mark known');
  assert.deepEqual(page.server.sent.map(([method, , body]) => [method, body]), [['PATCH', { known: true }]]);
});

test('the filter and the search are kept in place', async () => {
  const page = await open({ query: 'filter=online' });
  assert.equal(place.filter, 'online');
  const search = page.all('input').find((node) => node.getAttribute('type') === 'search');
  search.value = ' eero ';
  search.dispatch('input');
  assert.equal(place.search, 'eero');
  assert.deepEqual(page.links(), ['Home Gateway']);
  search.value = 'no such device';
  search.dispatch('input');
  assert.match(page.root.textContent, /No device matches/);
  page.leave();
  const again = await open({ query: 'filter=nonsense' });
  assert.equal(place.filter, 'online');
  again.leave();
});

test('Esc leaves the search and keeps its text, until the view is left', async () => {
  const page = await open();
  const search = page.all('input').find((node) => node.getAttribute('type') === 'search');
  search.value = 'eero';
  search.focus();
  const event = search.dispatch('keydown', { key: 'Escape' });
  assert.ok(event.defaultPrevented); // or the browser would empty the field
  assert.deepEqual([document.activeElement, search.value, location.hash], [page.main, 'eero', '']);
  page.main.dispatch('keydown', { key: 'Escape' });
  assert.equal(location.hash, '');
  page.leave();
  const field = document.createElement('input');
  document.body.append(field);
  field.focus();
  assert.equal(field.dispatch('keydown', { key: 'Escape' }).defaultPrevented, false);
  assert.equal(document.activeElement, field);
});

test('coming back restores the scroll position, and marks and focuses the row', async () => {
  const first = await open();
  globalThis.scrollY = 640;
  const names = first.links();
  first.leave();
  showDevice('d1', 'Home Gateway');
  globalThis.scrollY = 0;
  const page = await open();
  assert.deepEqual(page.links(), names);
  assert.deepEqual(document.recorded.scrolls.at(-1), [0, 640]);
  const row = page.row('Home Gateway');
  assert.equal(row.getAttribute('class'), 'selected');
  assert.equal(document.activeElement, row.querySelector('a'));
  assert.equal(document.recorded.scrolledIntoView.length, 0);
});

test('a row outside the window scrolls into view, and focus of the user stays', async () => {
  const first = await open();
  first.leave();
  showDevice('d1', 'Home Gateway');
  // Every element is off screen: the row does not exist yet to move it alone.
  let field;
  let proto;
  let real;
  const page = await open({
    before: (main) => {
      proto = Object.getPrototypeOf(main);
      real = proto.getBoundingClientRect;
      proto.getBoundingClientRect = () => ({ top: 900, bottom: 940 });
      field = document.createElement('input');
      document.body.append(field);
      field.focus();
    },
  });
  proto.getBoundingClientRect = real;
  assert.deepEqual(document.recorded.scrolledIntoView.map(({ options }) => options), [{ block: 'nearest' }]);
  assert.equal(document.activeElement, field);
  assert.equal(page.row('Home Gateway').getAttribute('class'), 'selected');
});

test('a forgotten device leaves only the scroll position to restore', async () => {
  const first = await open();
  globalThis.scrollY = 300;
  first.leave();
  showDevice('gone', 'Gone');
  const page = await open();
  assert.deepEqual(document.recorded.scrolls.at(-1), [0, 300]);
  assert.ok(!page.rows().some((row) => row.getAttribute('class') === 'selected'));
});

test('leaving before the list arrived keeps the remembered one', async () => {
  const first = await open();
  globalThis.scrollY = 120;
  first.leave();
  showDevice('d1', 'Home Gateway');
  const slow = await open({ status: 500 });
  globalThis.scrollY = 0;
  slow.leave();
  const page = await open();
  assert.deepEqual(document.recorded.scrolls.at(-1), [0, 120]);
  page.leave();
});

test('a failed load says so, and a later failure keeps the table', async () => {
  const failed = await open({ status: 500 });
  assert.match(failed.root.textContent, /Devices unavailable.*Database busy/);
  failed.leave();
  const page = await open();
  page.server.status = 500;
  await page.emit('resync', {});
  assert.match(page.root.textContent, /Devices unavailable/);
  assert.ok(page.rows().length);
});

test('live events change the table, and focus stays on the link', async () => {
  const page = await open();
  page.row('Home Gateway').querySelector('a').focus();
  const device = { ...page.server.list.devices[0], name: 'Renamed' };
  await page.emit('device-changed', { device });
  assert.equal(document.activeElement.textContent, 'Renamed');
  await page.emit('device-removed', { deviceId: 'd1' });
  assert.equal(page.row('Renamed'), undefined);
  const count = page.rows().length;
  await page.emit('device-changed', { device: { ...device, id: 'd99' } });
  assert.ok(page.rows().length >= count); // unknown: the list is fetched again
  await page.emit('ai-status', { ai: { ...page.server.list.ai, suggestionsWaiting: 4 } });
  assert.match(page.root.textContent, /4 suggestions waiting/);
  await page.emit('scan-progress', { scan: { status: 'ok' } });
  for (const tick of page.timers) tick();
  page.leave();
});

test('an empty list says that devices appear as they are found', async () => {
  const page = await open({ change: (list) => { list.devices = []; } });
  assert.match(page.root.textContent, /No devices stored yet/);
});

test('a waiting suggestion is a plain chip', async () => {
  const page = await open({ change: (list) => { list.devices[0].enrichment = 'suggested'; } });
  const chip = page.row('Home Gateway').querySelectorAll('span').find((node) => node.textContent === 'Suggestion ready');
  assert.ok(chip);
  assert.equal(page.row('Home Gateway').querySelectorAll('a').length, 1);
});
