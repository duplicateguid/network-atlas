import assert from 'node:assert/strict';
import { afterEach, beforeEach, test } from 'node:test';

import { setServerTime } from '../ui/format.js';
import view from '../ui/views/scans.js';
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
const reply = (body, status = 200) => new Response(JSON.stringify(body), { status });

/**
 * A mounted scans view. server holds what the GET routes answer; server.act may
 * answer the others, as [status, body]. A GET waits while its path is in server.hold.
 */
async function open(change = () => {}) {
  const { scans, collectors, settings, models, fallbackModels } = fixture();
  const server = { scans, collectors, settings, models: { claude: models, copilot: fallbackModels }, status: {}, hold: new Set(), waiting: [], sent: [], read: [], act: () => undefined };
  change(server);
  const read = async (path, url) => {
    server.read.push(url.replace('/api/', ''));
    const body = path === 'ai/models' ? server.models[new URL(url, 'http://localhost').searchParams.get('cli')] : server[path];
    const answer = reply(server.status[path] ? { error: `no ${path}` } : body, server.status[path]);
    if (server.hold.has(path)) await new Promise((resolve) => { server.waiting.push(resolve); });
    return answer;
  };
  const save = (patch) => {
    for (const [section, values] of Object.entries(patch)) Object.assign(server.settings[section], values);
    return server.settings;
  };
  const answers = {
    'PATCH settings': save,
    'POST subnets': ({ cidr }) => {
      server.scans.subnets.find((subnet) => subnet.cidr === cidr).approved = true;
      server.settings.schedule.approvedSubnets.push(cidr);
      return server.settings;
    },
    'POST scans': ({ tier }) => ({ ...server.scans.runs[0], id: 'mine', tier }),
    'POST enrich': ({ action }) => (action === 'test' ? { at: serverTime, ok: false, durationMs: 5, error: 'not signed in' } : { ...server.scans.ai, analysing: undefined }),
    'DELETE suggestions': () => ({ cleared: 1 }),
  };
  globalThis.fetch = async (url, { method, body }) => {
    const path = url.split('?')[0].replace('/api/', '');
    if (method === 'GET') return read(path, url);
    const sent = body && JSON.parse(body);
    server.sent.push([`${method} ${path}`, sent]);
    const [status, answer] = await server.act(path, sent) ?? [200, answers[`${method} ${path}`](sent)];
    return reply(answer, status);
  };
  const handlers = {};
  const notices = [];
  const controller = new AbortController();
  const root = document.createElement('div');
  document.body.append(root);
  let tick;
  const leave = view.mount(root, {
    params: {}, query: new URLSearchParams(), signal: controller.signal, setNetwork: () => {}, every: (ms, run) => { tick = run; },
    notify: (message) => notices.push(message),
    on: (type, handler) => { handlers[type] = handler; },
    attempt: async (action) => { try { return await action(); } catch (error) { notices.push(error.message); return undefined; } },
  });
  await settle();
  const all = (tag) => document.body.querySelectorAll(tag);
  const button = (name) => all('button').find((node) => (node.getAttribute('aria-label') ?? node.textContent) === name);
  const control = (label) => {
    const place = all('label').find((node) => node.textContent.startsWith(label));
    return [...place.querySelectorAll('input'), ...place.querySelectorAll('select')][0];
  };
  const form = (label) => all('form').find((node) => node.getAttribute('aria-label') === label);
  return {
    server, root, notices, button, control, form, tick: () => tick(),
    section: (label) => all('section').find((node) => node.getAttribute('aria-label') === label),
    actionsShown: (label) => !form(label).childNodes.at(-1).hidden,
    async edit(label, value) {
      const node = control(label);
      node[typeof value === 'boolean' ? 'checked' : 'value'] = value;
      node.dispatch(typeof value === 'boolean' || node.localName === 'select' ? 'change' : 'input');
      await settle();
    },
    async submit(label) {
      form(label).dispatch('submit');
      await settle();
    },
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
      server.hold.clear();
      for (const resolve of server.waiting.splice(0)) resolve();
      await settle();
    },
    leave: () => {
      controller.abort();
      leave();
    },
  };
}

test('the view shows runs, collectors, ranges, settings and data', async () => {
  const page = await open();
  const shown = page.root.textContent;
  for (const want of ['Sweep running · probing 192.168.50.0/24', 'Neighbour table', 'nmap: exit status 1', '192.168.60.0/24', 'Daily at 06:00', '3.1 MB', '3 of 5', 'Analysing 1 device', 'Never sent: full MAC']) {
    assert.ok(shown.includes(want), want);
  }
  assert.equal(page.control('Sweep every').value, '15');
  assert.equal(page.control('Inventory at').value, '06:00');
  assert.equal(page.control('Agent CLI').value, 'claude');
  assert.equal(page.control('Model').value, 'haiku');
  assert.equal(page.control('Daily call limit').value, '5');
  assert.deepEqual([page.actionsShown('Schedule'), page.actionsShown('AI enrichment')], [false, false]);
  assert.ok(!shown.includes('Back up'));
  assert.ok(!shown.includes('Only probe networks'));
  page.leave();
});

test('only what was changed is saved, and focus stays in the form', async () => {
  const page = await open();
  await page.edit('Sweep every', '30');
  assert.ok(page.form('Schedule').textContent.includes('Not saved yet'));
  page.form('Schedule').querySelectorAll('button')[0].focus();
  await page.submit('Schedule');
  assert.deepEqual(page.server.sent, [['PATCH settings', { schedule: { sweepIntervalMinutes: 30 } }]]);
  assert.equal(page.actionsShown('Schedule'), false);
  assert.equal(document.activeElement, page.form('Schedule'));
  assert.ok(page.form('Schedule').textContent.includes('Saved'));
  await page.edit('Run the inventory', false);
  await page.submit('Schedule');
  assert.deepEqual(page.server.sent[1], ['PATCH settings', { schedule: { inventoryAt: '' } }]);
  page.leave();
});

test('a wrong value is told and not sent', async () => {
  const page = await open();
  await page.edit('Daily call limit', '-1');
  await page.submit('AI enrichment');
  assert.ok(page.form('AI enrichment').textContent.includes('whole number'));
  assert.deepEqual(page.server.sent, []);
  await page.edit('Daily call limit', '0');
  await page.submit('AI enrichment');
  assert.deepEqual(page.server.sent, [['PATCH settings', { ai: { dailyLimit: 0 } }]]);
  page.leave();
});

test('edits stay when settings change elsewhere', async () => {
  const page = await open();
  await page.edit('Daily call limit', '7');
  await page.edit('Services and probe', false);
  page.server.settings.ai.dailyLimit = 9;
  page.server.settings.ai.send.names = false;
  await page.emit('ai-status', { ai: fixture().events[4].ai });
  assert.equal(page.control('Daily call limit').value, '7');
  assert.equal(page.control('Vendor, hostnames').checked, false);
  assert.ok(page.form('AI enrichment').textContent.includes('changed elsewhere'));
  await page.submit('AI enrichment');
  assert.deepEqual(page.server.sent, [['PATCH settings', { ai: { dailyLimit: 7, send: { names: false, services: false } } }]]);
  page.leave();
});

test('discard shows what is stored', async () => {
  const page = await open();
  await page.edit('Agent CLI', 'copilot');
  assert.equal(page.control('Model').value, 'auto');
  page.form('AI enrichment').querySelectorAll('button').find((node) => node.textContent === 'Discard').click();
  assert.deepEqual([page.control('Agent CLI').value, page.control('Model').value], ['claude', 'haiku']);
  assert.equal(page.actionsShown('AI enrichment'), false);
  page.leave();
});

test('another CLI brings its own models, and is not saved before one is chosen', async () => {
  const page = await open((server) => { server.hold.add('ai/models'); });
  await page.edit('Agent CLI', 'copilot');
  await page.submit('AI enrichment');
  assert.deepEqual(page.server.sent, []);
  await page.release();
  assert.ok(page.root.textContent.includes('built-in list'));
  await page.submit('AI enrichment');
  assert.deepEqual(page.server.sent, [['PATCH settings', { ai: { cli: 'copilot', model: 'auto' } }]]);
  page.leave();
});

test('settings that were saved but not applied are read again', async () => {
  const page = await open((server) => {
    server.act = (path, { ai }) => {
      Object.assign(server.settings.ai, ai);
      return [500, { error: 'the settings were saved but not applied' }];
    };
  });
  await page.edit('Daily call limit', '8');
  await page.submit('AI enrichment');
  assert.deepEqual(page.notices, ['the settings were saved but not applied']);
  assert.equal(page.server.read.filter((path) => path === 'settings').length, 2);
  assert.equal(page.actionsShown('AI enrichment'), false);
  assert.ok(!page.form('AI enrichment').textContent.includes('Saved'));
  page.leave();
});

test('a refused save keeps the edits', async () => {
  const page = await open((server) => { server.act = () => [403, { error: 'edits are accepted from this machine only' }]; });
  await page.edit('Sweep every', '60');
  await page.submit('Schedule');
  assert.equal(page.control('Sweep every').value, '60');
  assert.equal(page.actionsShown('Schedule'), true);
  assert.deepEqual(page.notices, ['edits are accepted from this machine only']);
  page.leave();
});

test('an answer from before a save does not undo it', async () => {
  const page = await open();
  page.server.hold.add('settings');
  await page.emit('resync');
  await page.edit('Sweep every', '30');
  const stale = structuredClone(page.server.settings);
  page.server.act = (path, { schedule }) => [200, { ...stale, schedule: { ...stale.schedule, ...schedule } }];
  await page.submit('Schedule');
  await page.release();
  assert.equal(page.control('Sweep every').value, '30');
  page.leave();
});

test('while AI is off the CLI is neither tested nor asked', async () => {
  const page = await open((server) => {
    server.settings.ai.enabled = false;
    server.scans.ai.enabled = false;
  });
  for (const name of ['Test the CLI', 'Refresh models', 'Enrich now']) assert.equal(page.button(name).disabled, true, name);
  assert.ok(page.root.textContent.includes('While AI is off'));
  await page.edit('Suggest details', true);
  assert.equal(page.button('Test the CLI').disabled, true); // not saved yet
  await page.submit('AI enrichment');
  assert.equal(page.button('Test the CLI').disabled, false);
  assert.equal(page.server.read.filter((path) => path.startsWith('ai/models')).length, 2);
  page.leave();
});

test('the CLI is tested once at a time, and says how it went', async () => {
  let finish;
  const page = await open((server) => {
    server.act = (path, { action }) => new Promise((resolve) => {
      server.scans.ai.cli.lastCheck = { at: serverTime, ok: false, durationMs: 5, error: 'not signed in' };
      finish = () => resolve([200, server.scans.ai.cli.lastCheck]);
      assert.equal(action, 'test');
    });
  });
  await page.click('Test the CLI');
  await page.click('Test the CLI');
  assert.equal(page.server.sent.length, 1);
  assert.equal(document.activeElement, page.button('Test the CLI'));
  finish();
  await settle();
  assert.ok(page.root.textContent.includes('not signed in'));
  assert.equal(page.button('Test the CLI').getAttribute('aria-disabled'), 'false');
  await page.edit('Model', 'opus');
  await page.click('Test the CLI');
  assert.equal(page.server.sent.length, 1); // it would test the saved model
  page.leave();
});

test('a refresh that is refused keeps the list, and can be tried again', async () => {
  const page = await open();
  page.server.status['ai/models'] = 403;
  await page.click('Refresh models');
  assert.equal(page.server.read.at(-1), 'ai/models?cli=claude&refresh=true');
  assert.ok(page.root.textContent.includes('could not be read: no ai/models.'));
  assert.equal(page.control('Model').querySelectorAll('option').length, 4);
  page.server.status = {};
  await page.click('Try again');
  assert.equal(page.server.read.at(-1), 'ai/models?cli=claude');
  assert.ok(page.root.textContent.includes('own aliases'));
  page.leave();
});

test('enriching and clearing', async () => {
  const page = await open((server) => { delete server.scans.ai.analysing; });
  await page.click('Enrich now');
  assert.deepEqual(page.server.sent, [['POST enrich', { action: 'run' }]]);
  assert.deepEqual(page.notices, ['No device is waiting to be sent']);
  await page.click('Clear suggestions');
  await page.click('Cancel');
  assert.equal(page.server.sent.length, 1);
  await page.click('Clear suggestions');
  await page.click('Clear');
  assert.equal(page.server.sent[1][0], 'DELETE suggestions');
  assert.equal(page.notices[1], '1 suggestion cleared');
  page.leave();
});

test('no request is started at the daily limit', async () => {
  const page = await open((server) => {
    delete server.scans.ai.analysing;
    server.scans.ai.callsToday = 5;
  });
  await page.click('Enrich now');
  assert.deepEqual(page.server.sent, []);
  page.leave();
});

test('a range is approved after a question, and focus stays on it', async () => {
  const page = await open();
  await page.click('Approve 192.168.60.0/24');
  assert.deepEqual(page.server.sent, []);
  document.body.querySelectorAll('dialog')[0].querySelectorAll('button')[0].click();
  await settle();
  assert.deepEqual(page.server.sent, [['POST subnets', { cidr: '192.168.60.0/24' }]]);
  assert.equal(page.button('Approve 192.168.60.0/24'), undefined);
  assert.equal(document.activeElement.getAttribute('data-row'), '192.168.60.0/24');
  page.leave();
});

test('a question starts on Cancel and is described by its message', async () => {
  const page = await open();
  for (const name of ['Approve 192.168.60.0/24', 'Clear suggestions']) {
    await page.click(name);
    const [dialog] = document.body.querySelectorAll('dialog');
    const [message] = dialog.querySelectorAll('p');
    assert.equal(dialog.getAttribute('aria-describedby'), message.getAttribute('id'), name);
    const focused = dialog.querySelectorAll('button').filter((node) => node.getAttribute('autofocus') !== null);
    assert.deepEqual(focused.map((node) => node.textContent), ['Cancel'], name);
    focused[0].click();
    await settle();
  }
  assert.deepEqual(page.server.sent, []);
  page.leave();
});

test('AI turned off while turning it on is saved stays off', async () => {
  let finish;
  const page = await open((server) => {
    server.settings.ai.enabled = false;
    server.act = (path, { ai }) => new Promise((resolve) => {
      finish = () => {
        Object.assign(server.settings.ai, ai);
        resolve([200, server.settings]);
      };
    });
  });
  await page.edit('Suggest details', true);
  await page.submit('AI enrichment');
  await page.edit('Suggest details', false);
  await page.emit('resync'); // a read from before the save keeps it too
  finish();
  await settle();
  assert.equal(page.control('Suggest details').checked, false);
  assert.ok(page.form('AI enrichment').textContent.includes('Not saved yet'));
  await page.submit('AI enrichment');
  assert.deepEqual(page.server.sent[1], ['PATCH settings', { ai: { enabled: false } }]);
  finish();
  await settle();
  page.leave();
});

test('the preview tells when it shows the saved choice of what is sent', async () => {
  const page = await open();
  const stale = () => page.section('AI enrichment').textContent.includes('Shown with the saved settings.');
  assert.equal(stale(), false);
  for (const label of ['Vendor, hostnames', 'Services and probe']) {
    await page.edit(label, false);
    assert.equal(stale(), true, label);
    await page.edit(label, true);
    assert.equal(stale(), false, label);
  }
  await page.edit('Services and probe', false);
  await page.submit('AI enrichment');
  assert.equal(stale(), false);
  page.leave();
});

test('approved ranges that are not connected are listed', async () => {
  const page = await open((server) => { server.settings.schedule.approvedSubnets.push('10.1.0.0/24'); });
  assert.match(page.section('Approved ranges').textContent, /10\.1\.0\.0\/24Not connected now/);
  page.leave();
});

test('a tier is started, and followed to its end', async () => {
  const page = await open();
  await page.click('Run a sweep'); // it runs already
  assert.deepEqual(page.server.sent, []);
  await page.click('Run the inventory');
  assert.deepEqual(page.server.sent, [['POST scans', { tier: 'inventory' }]]);
  assert.ok(page.root.textContent.includes('Inventory running'));
  assert.equal(document.activeElement, page.button('Run the inventory'));
  const [run] = page.server.scans.runs;
  await page.emit('scan-progress', { scan: { ...run, progress: { ...run.progress, done: 200 } } });
  assert.ok(page.root.textContent.includes('200 of 254 addresses'));
  Object.assign(run, { status: 'ok' });
  page.server.scans.tiers[1].running = false;
  await page.emit('scan-progress', { scan: run });
  assert.ok(!page.root.textContent.includes('Sweep running'));
  page.leave();
});

test('a live update during a load is not lost to an older answer', async () => {
  const page = await open((server) => { server.hold.add('scans'); });
  const [run] = page.server.scans.runs;
  await page.emit('scan-progress', { scan: { ...run, status: 'ok' } });
  await page.release();
  assert.ok(!page.root.textContent.includes('Sweep running'));
  page.leave();
});

test('all runs are shown on request', async () => {
  const page = await open((server) => { server.scans.runs = Array.from({ length: 8 }, (_, index) => ({ ...server.scans.runs[1], id: `r${index}` })); });
  const rows = () => page.section('Recent runs').querySelectorAll('tr').length - 1;
  assert.equal(rows(), 5);
  await page.click('Show all 8');
  assert.equal(rows(), 8);
  assert.equal(document.activeElement, page.section('Recent runs'));
  page.leave();
});

test('an empty store has nothing to export', async () => {
  const page = await open((server) => {
    server.scans.runs = [];
    server.scans.subnets = [];
    server.settings.schedule.approvedSubnets = [];
    server.scans.storage.devices = 0;
    server.collectors.collectors = [];
    delete server.scans.ai.preview;
  });
  for (const want of ['Nothing has run yet.', 'No collector has run yet.', 'on no private network', 'No device is waiting to be sent.']) {
    assert.ok(page.root.textContent.includes(want), want);
  }
  assert.ok(!page.root.textContent.includes('Export'));
  page.leave();
});

test('what cannot be read is told, the rest works, and it can be tried again', async () => {
  const page = await open((server) => { server.status = { scans: 500, settings: 500 }; });
  assert.ok(page.root.textContent.includes('Unavailable: scans, settings'));
  assert.equal(page.root.querySelectorAll('p').find((node) => node.textContent === 'Reading the scans').parentNode.hidden, true);
  page.server.status = {};
  await page.click('Try again');
  assert.ok(!page.root.textContent.includes('Unavailable'));
  assert.equal(page.control('Sweep every').value, '15');
  assert.equal(document.activeElement.getAttribute('class'), 'stack scans-view');
  page.leave();
});

test('answers after leaving are ignored', async () => {
  const page = await open((server) => {
    for (const path of ['scans', 'collectors', 'settings']) server.hold.add(path);
  });
  const before = page.root.textContent;
  page.leave();
  await page.release();
  assert.equal(page.root.textContent, before);
  assert.deepEqual(page.notices, []);
});

test('a tick leaves the page and its focus alone', async () => {
  const page = await open();
  const target = page.button('Approve 192.168.60.0/24');
  target.focus();
  page.tick();
  assert.equal(document.activeElement, target);
  page.leave();
});
