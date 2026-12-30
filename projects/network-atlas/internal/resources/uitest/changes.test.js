import assert from 'node:assert/strict';
import { afterEach, beforeEach, test } from 'node:test';

import { dayMonth, setServerTime } from '../ui/format.js';
import view from '../ui/views/changes.js';
import { attentionText, byDay, describeChange, kinds, markOf, ranges, stillNeedsLook } from '../ui/views/changes/kinds.js';
import { onlineBars } from '../ui/views/changes/side.js';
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

const line = (change) => {
  const { verb, mono, text } = describeChange(change);
  return [verb, mono, text].filter(Boolean).join(' | ');
};

test('the fixture changes read as sentences', () => {
  assert.deepEqual(fixture().changes.changes.map((change) => [markOf(change).text, line(change)]), [
    ['New device', 'joined the network | 192.168.50.31 | Espressif · seen by neighbour table and sweep'],
    ['Went away', 'stopped answering | 192.168.50.24'],
    ['This machine', 'opened a service to the network | 127.0.0.1 → 0.0.0.0 | Jellyfin · tcp 8096'],
    ['Came back', 'is online again | 192.168.50.23 | away for 9 hours'],
    ['Went away', 'stopped answering | 192.168.50.23 | Intel'],
    ['Address', 'moved address | 192.168.50.28 → 192.168.50.25 | Canon'],
    ['Went away', 'stopped answering | 192.168.50.27 | LG'],
  ]);
});

test('changes with less to say, and kinds from a later server', () => {
  const service = { name: 'ssh', label: 'SSH', protocol: 'tcp', port: 22, exposure: 'loopback' };
  const cases = [
    [{ kind: 'joined' }, 'New device', 'joined the network'],
    [{ kind: 'came-back' }, 'Came back', 'is online again'],
    [{ kind: 'address-changed', to: '10.0.0.2' }, 'Address', 'moved address | none → 10.0.0.2'],
    [{ kind: 'service-added', service }, 'Service', 'offers a new service | SSH · tcp 22'],
    [{ kind: 'service-removed', service, thisMachine: true }, 'This machine', 'no longer offers a service | SSH · tcp 22'],
    [{ kind: 'service-exposure', service, from: '*', to: '::1' }, 'Service', 'stopped offering a service to the network | * → ::1 | SSH · tcp 22'],
    [{ kind: 'service-added' }, 'Service', 'offers a new service'],
    [{ kind: 'constructor' }, 'constructor', 'constructor'],
  ];
  for (const [change, mark, want] of cases) assert.deepEqual([markOf(change).text, line(change)], [mark, want]);
});

test('each kind counts its own changes', () => {
  const { changes } = fixture().changes;
  assert.deepEqual(kinds.map(({ id, has }) => [id, changes.filter(has).length]),
    [['all', 7], ['new', 1], ['presence', 4], ['addresses', 1], ['services', 1], ['this-machine', 1]]);
});

test('changes are grouped by local day', () => {
  const daysAgo = (count) => {
    const at = new Date(serverTime);
    at.setHours(12, 0, 0, 0);
    at.setDate(at.getDate() - count);
    return { at: at.toISOString() };
  };
  const days = byDay([daysAgo(0), daysAgo(1), daysAgo(1), daysAgo(2)]);
  assert.deepEqual(days.map(({ title, changes }) => [title, changes.length]), [['Today', 1], ['Yesterday', 2], [dayMonth(daysAgo(2).at), 1]]);
  assert.deepEqual(byDay([]), []);
});

test('what no longer needs a look is left out', () => {
  const [fresh, hidden] = ['new-unidentified', 'private-mac'].map((reason) => ({ reason }));
  const cases = [
    [fresh, { type: 'unknown' }, true], [fresh, { type: 'nas' }, false], [fresh, { known: true }, false], [fresh, undefined, false],
    [hidden, { type: 'phone' }, true], [hidden, { known: true }, false],
  ];
  for (const [item, device, want] of cases) assert.equal(stillNeedsLook(item, device), want);
  assert.match(attentionText(hidden, { state: 'away' }), /private MAC.* away now\.$/);
  assert.match(attentionText(hidden, { state: 'online' }), /different device\.$/);
  assert.equal(attentionText(fresh), 'is new and unidentified.');
  assert.equal(attentionText({ reason: 'later' }), 'needs a look.');
});

test('the chart has a bar for each block', () => {
  const bars = onlineBars(fixture().changes.online);
  assert.equal(bars.length, 42);
  assert.match(bars[0].title, /^2\d Dec, \d\d:\d\d to \d\d:\d\d: 5 devices$/);
});

/**
 * A mounted changes view. server.changes and server.devices are what the routes
 * answer; the changes wait while server.hold is set, until release is called.
 */
async function open(change = () => {}, query = 'range=24h&kind=all') {
  const { changes, devices, device } = fixture();
  const server = { changes, devices, status: 200, devicesStatus: 200, hold: false, waiting: [], asked: [], sent: [] };
  change(server);
  const answers = {
    changes: async (url) => {
      server.asked.push(new URL(url, 'http://localhost').searchParams.get('range'));
      const body = JSON.stringify(server.changes);
      if (server.hold) await new Promise((resolve) => { server.waiting.push(resolve); });
      return new Response(body, { status: server.status });
    },
    devices: async () => new Response(JSON.stringify(server.devices), { status: server.devicesStatus }),
  };
  globalThis.fetch = async (url, { method, body }) => {
    if (method === 'GET') return answers[url.startsWith('/api/changes') ? 'changes' : 'devices'](url);
    const edit = JSON.parse(body);
    const id = url.split('/').pop();
    server.sent.push([id, edit]);
    const stored = server.devices.devices.find((entry) => entry.id === id);
    return new Response(JSON.stringify({ ...device, device: { ...stored, ...edit } }));
  };
  const handlers = {};
  const networks = [];
  const controller = new AbortController();
  const root = document.createElement('div');
  document.body.append(root);
  const leave = view.mount(root, {
    params: {}, query: new URLSearchParams(query), signal: controller.signal, setNetwork: (network) => networks.push(network), every: () => {},
    on: (type, handler) => { handlers[type] = handler; },
    attempt: async (action) => { try { return await action(); } catch { return undefined; } },
  });
  await settle();
  const button = (name) => document.body.querySelectorAll('button').find((node) => (node.getAttribute('aria-label') ?? node.textContent) === name);
  return {
    server, root, button, networks,
    rows: () => root.querySelectorAll('[data-row]').filter((node) => node.localName === 'li' && node.getAttribute('class') === 'change'),
    names: () => root.querySelectorAll('a').map((node) => node.getAttribute('aria-label')).filter(Boolean),
    async click(name) {
      button(name).focus();
      button(name).click();
      await settle();
    },
    async emit(type, event = {}) {
      handlers[type](event);
      await settle();
    },
    async release() {
      server.hold = false;
      for (const resolve of server.waiting.splice(0)) resolve();
      await settle();
    },
    leave: () => {
      controller.abort();
      leave();
    },
  };
}

const many = (count) => Array.from({ length: count }, (_, index) => ({
  id: `m${index}`, at: serverTime, kind: 'went-away', deviceId: 'd9', deviceName: 'Mobile Device', thisMachine: false,
}));

test('the view shows the feed, the comparison and the side', async () => {
  const page = await open();
  assert.equal(page.rows().length, 7);
  assert.match(page.root.textContent, /96 sweeps between them · 7 changes in 7 of them, 89 identical/);
  assert.match(page.root.textContent, /esp-4f2a is new and unidentified/);
  assert.ok(page.button('Everything 7') && page.button('Came and went 4'));
  assert.equal(page.root.querySelectorAll('rect').length, 84);
});

test('comparisons without sweeps or changes', async () => {
  for (const [numbers, want] of [[{ sweeps: 0 }, /No sweep finished/], [{ changes: 0, sweepsWithChanges: 0 }, /96 sweeps between them · all identical/]]) {
    const page = await open(({ changes }) => Object.assign(changes.comparison, numbers));
    assert.match(page.root.textContent, want);
  }
});

test('a kind filters the feed, and is kept with the range', async () => {
  const page = await open();
  await page.click('New devices 1');
  assert.equal(page.rows().length, 1);
  await page.click('7 days');
  assert.deepEqual(page.server.asked, ['24h', '7d']);
  assert.equal(page.rows().length, 1);
  page.leave();
  const again = await open(({ changes }) => { changes.changes = many(2); }, '');
  assert.deepEqual(again.server.asked, ['7d']);
  assert.match(again.root.textContent, /No change of this kind/);
});

test('only ranges the server accepts are asked for', async () => {
  assert.deepEqual(ranges.map(({ id }) => id), ['24h', '7d', '30d']);
  await open();
  const page = await open(undefined, 'range=1y&kind=toString');
  assert.deepEqual(page.server.asked, ['24h']);
  assert.equal(page.rows().length, 7);
});

test('an empty feed says so', async () => {
  const page = await open(({ changes }) => Object.assign(changes, { changes: [], attention: [] }));
  assert.match(page.root.textContent, /No device came, went or changed in the last 24 hours/);
  assert.match(page.root.textContent, /Nothing right now/);
});

test('a long feed is shown in parts, and focus goes to the first new row', async () => {
  const page = await open(({ changes }) => { changes.changes = many(120); });
  assert.equal(page.rows().length, 50);
  await page.click('Show 50 more of 70');
  assert.equal(page.rows().length, 100);
  assert.equal(document.activeElement.getAttribute('data-row'), 'm50');
  await page.click('Show 20 more of 20');
  assert.equal(page.rows().length, 120);
  assert.equal(page.button('Show 20 more of 20'), undefined);
});

test('the answer for an earlier range is ignored', async () => {
  const page = await open();
  page.server.hold = true;
  await page.click('7 days');
  assert.match(page.root.textContent, /Reading the stored changes/);
  page.server.changes = { ...page.server.changes, changes: many(3) };
  await page.click('30 days');
  assert.deepEqual(page.server.asked, ['24h', '7d', '30d']);
  await page.release();
  assert.equal(page.rows().length, 3);
});

test('an answer after leaving is ignored', async () => {
  const page = await open();
  const shown = page.networks.length;
  page.server.hold = true;
  await page.emit('change-recorded', { change: { kind: 'joined' } });
  page.leave();
  await page.release();
  assert.equal(page.networks.length, shown);
});

test('recorded changes load the feed again, but edits do not', async () => {
  const page = await open();
  await page.emit('change-recorded', { change: { kind: 'edited' } });
  await page.emit('scan-progress', { scan: { status: 'running' } });
  assert.equal(page.server.asked.length, 1);
  await page.emit('change-recorded', { change: { kind: 'went-away' } });
  await page.emit('scan-progress', { scan: { status: 'ok' } });
  await page.emit('resync');
  assert.equal(page.server.asked.length, 4);
});

test('focus stays on the same device when others come first', async () => {
  const page = await open();
  const name = 'Mark known: esp-4f2a';
  page.button(name).focus();
  page.server.changes.changes.unshift({ ...page.server.changes.changes[0], id: 'c99', deviceId: 'd9' });
  await page.emit('change-recorded', { change: { kind: 'joined' } });
  assert.equal(document.activeElement.getAttribute('data-key'), 'c13-known');
  page.server.changes.changes = many(1);
  await page.emit('change-recorded', { change: { kind: 'joined' } });
  assert.equal(document.activeElement.getAttribute('aria-label'), 'Changes');
});

test('marking known takes the offers away and keeps focus on the row', async () => {
  const page = await open();
  await page.click('Mark known: esp-4f2a');
  assert.deepEqual(page.server.sent, [['d8', { known: true }]]);
  assert.equal(document.activeElement.getAttribute('data-row'), 'c13');
  assert.equal(page.button('Mark known: esp-4f2a'), undefined);
  assert.doesNotMatch(page.root.textContent, /is new and unidentified/);
});

test('naming a device shows the name everywhere, and focus survives a redraw behind the dialog', async () => {
  const page = await open(({ devices }) => { devices.devices.find(({ id }) => id === 'd8').name = ''; });
  const name = page.root.querySelectorAll('button').map((node) => node.getAttribute('aria-label')).find((label) => label?.startsWith('Name it'));
  await page.click(name);
  await page.emit('device-changed', { device: { ...page.server.devices.devices.find(({ id }) => id === 'd8'), hostname: 'other' } });
  const dialog = document.body.querySelectorAll('dialog')[0];
  dialog.querySelectorAll('input')[0].value = 'Plant sensor';
  dialog.querySelectorAll('form')[0].dispatch('submit');
  await settle();
  assert.deepEqual(page.server.sent, [['d8', { name: 'Plant sensor' }]]);
  assert.ok(page.names().includes('Open Plant sensor'));
  assert.equal(document.activeElement.getAttribute('data-row') ?? document.activeElement.getAttribute('data-key'), 'c13');
});

test('a removed device cannot be opened, but its changes stay', async () => {
  const page = await open();
  assert.ok(page.names().includes('Open Studio Printer'));
  await page.emit('device-removed', { deviceId: 'd6' });
  assert.ok(!page.names().includes('Open Studio Printer'));
  assert.match(page.root.textContent, /Studio Printer moved address/);
});

test('without the device list the feed still works', async () => {
  const page = await open((server) => { server.devicesStatus = 500; });
  assert.equal(page.names().length, 7);
  assert.equal(page.button('Mark known: esp-4f2a').getAttribute('data-key'), 'd8-known');
  await page.emit('device-changed', { device: { id: 'd8' } });
  assert.equal(page.rows().length, 7);
});

test('a failure can be tried again, and keeps what was shown', async () => {
  const page = await open((server) => { server.status = 500; });
  assert.match(page.root.textContent, /Changes unavailable/);
  assert.doesNotMatch(page.root.textContent, /Reading the stored changes/);
  page.server.status = 200;
  await page.click('Try again');
  assert.doesNotMatch(page.root.textContent, /Changes unavailable/);
  assert.equal(document.activeElement.getAttribute('aria-label'), 'Changes');
  page.server.status = 500;
  await page.emit('resync');
  assert.match(page.root.textContent, /Changes unavailable/);
  assert.equal(page.rows().length, 7);
});

test('a chart with no device online says 0, and still has a height', async () => {
  const page = await open(({ changes }) => { changes.online.counts = changes.online.counts.map(() => 0); });
  assert.match(page.root.textContent, /Highest 0/);
  const chart = page.root.querySelectorAll('svg')[0];
  assert.equal(chart.getAttribute('aria-label'), 'Devices online over 7 days, between 0 and 0');
  assert.equal(chart.getAttribute('viewBox'), '0 0 42 1');
});

test('the side stays, and marking known works, when another range fails', async () => {
  const page = await open();
  page.server.hold = true;
  page.server.status = 500;
  await page.click('7 days');
  assert.match(page.root.textContent, /esp-4f2a is new and unidentified/);
  await page.release();
  assert.match(page.root.textContent, /Changes unavailable/);
  assert.equal(page.root.querySelectorAll('rect').length, 84);
  await page.click('Mark known: esp-4f2a');
  assert.equal(page.button('Mark known: esp-4f2a'), undefined);
  assert.doesNotMatch(page.root.textContent, /is new and unidentified/);
});

test('a reload that fails the same way leaves the panel and its focus alone', async () => {
  const page = await open((server) => { server.status = 500; });
  const retry = page.button('Try again');
  await page.click('Try again');
  assert.equal(page.button('Try again'), retry);
  assert.equal(document.activeElement, retry);
  await page.emit('resync');
  assert.equal(document.activeElement, retry);
});

test('a live reload that works takes the focus from "Try again" to the feed', async () => {
  const page = await open((server) => { server.status = 500; });
  page.button('Try again').focus();
  page.server.status = 200;
  await page.emit('resync');
  assert.equal(page.button('Try again'), undefined);
  assert.equal(document.activeElement.getAttribute('aria-label'), 'Changes');
});

test('a long attention list opens on request', async () => {
  const page = await open(({ changes, devices }) => {
    const template = devices.devices.find(({ id }) => id === 'd9');
    changes.attention = Array.from({ length: 8 }, (_, index) => ({ deviceId: `p${index}`, deviceName: `P${index}`, reason: 'private-mac' }));
    devices.devices.push(...changes.attention.map(({ deviceId }) => ({ ...template, id: deviceId })));
  });
  const items = () => page.root.querySelectorAll('li').filter((node) => node.getAttribute('class') === 'attention-item').length;
  assert.equal(items(), 6);
  await page.click('Show 2 more');
  assert.equal(items(), 8);
  assert.equal(document.activeElement.getAttribute('aria-label'), 'Needs a look');
});
