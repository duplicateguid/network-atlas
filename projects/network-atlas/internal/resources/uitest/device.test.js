import assert from 'node:assert/strict';
import { afterEach, beforeEach, test } from 'node:test';

import { renameDevice } from '../ui/device-actions.js';
import { clock, date, dayMonth, setServerTime } from '../ui/format.js';
import { decide, forget, removeTag, setModel, setType, typeFrom, watchAnswer } from '../ui/views/device/edits.js';
import { collapse, factRows, splitTags } from '../ui/views/device/facts.js';
import { heatDays, heatSummary } from '../ui/views/device/heatmap.js';
import { historyText } from '../ui/views/device/history.js';
import { fixture, serverTime } from './helpers.js';

const realFetch = globalThis.fetch;
beforeEach(() => setServerTime(serverTime));
afterEach(() => { globalThis.fetch = realFetch; });

const hostname = (port, observedAt, value = 'nas.local') =>
  ({ id: `p${port}`, field: 'hostname', value, source: 'mdns', level: 'stated', detail: 'mDNS service record', port, observedAt });

test('the fixture device gives one row for each fact but the note, in field order', () => {
  const { device } = fixture().device;
  const rows = factRows(device);
  assert.deepEqual(rows.map((row) => [row.label, row.value, row.level]), [
    ['Name', 'Living Room Display', 'Stated'], ['Type', 'Display', 'Derived'], ['Model', 'Google Nest Hub', 'Stated'],
    ['Vendor', 'Google', 'Derived'], ['Hostname', 'nest-hub-21.local', 'Stated'], ['Tags', 'living-room', 'Yours'],
  ]);
  assert.equal(rows[0].source, 'mDNS TXT record fn');
  const observed = (field) => device.facts.find((fact) => fact.field === field).observedAt;
  assert.equal(rows[0].about, `mDNS · ${dayMonth(observed('name'))} ${clock(observed('name'))}`);
  assert.deepEqual([rows[5].source, rows[5].about], ['You', date(observed('tags'))]);
  assert.ok(rows.every((row) => !row.overruled && !row.suggested));
});

test('equal facts on several ports become one, with the latest time', () => {
  const [early, late] = ['2026-12-28T06:00:00Z', '2026-12-29T06:00:00Z'];
  const facts = [hostname(8009, early), hostname(80, late), hostname(443, early, 'other.local')];
  const merged = collapse(facts);
  assert.equal(merged.length, 2);
  assert.deepEqual([merged[0].ports, merged[0].observedAt, merged[0].id], [[80, 8009], late, 'p80']);
  assert.deepEqual(merged[1].ports, [443]);

  const about = (count) => factRows({ facts: Array.from({ length: count }, (_, index) => hostname(index + 1, late)) })[0].about;
  assert.match(about(1), / · port 1$/);
  assert.match(about(3), / · ports 1, 2, 3$/);
  assert.match(about(4), / · 4 ports$/);
});

test('the fact in use comes first, and those it overrules are marked', () => {
  const device = {
    name: 'Mine', tags: ['a', 'b'],
    facts: [
      { id: '1', field: 'name', value: 'Said', source: 'mdns', level: 'stated' },
      { id: '2', field: 'name', value: 'Guess', source: 'ai', level: 'suggested', suggestion: { cli: 'claude', model: 'haiku', confidence: 'low', rationale: 'Why' } },
      { id: '3', field: 'name', value: 'Mine', source: 'you', level: 'yours' },
      { id: '4', field: 'tags', value: 'a, b,a', source: 'you', level: 'yours' },
      { id: '5', field: 'ssh-banner', value: 'SSH-2.0-x', source: 'banner', level: 'stated', port: 22 },
      { id: '6', field: 'model', value: '', source: 'mdns', level: 'stated' },
      { id: '7', field: 'later', value: 'x', source: 'later', level: 'later' },
    ],
  };
  const rows = factRows(device);
  assert.deepEqual(rows.map((row) => [row.id, row.overruled]), [['3', false], ['2', false], ['1', true], ['4', false], ['5', false], ['7', false]]);
  assert.deepEqual([rows[1].source, rows[1].about], ['Why', 'claude · haiku · low confidence']);
  assert.deepEqual([rows[4].source, rows[4].about, rows[4].mono], ['banner', 'port 22', true]);
  assert.deepEqual([rows[5].label, rows[5].level, rows[5].tone], ['later', 'later', 'dim']);
  assert.deepEqual(factRows({}), []);
});

test('suggested tags read as additions, and tags in use do not', () => {
  const tags = (level) => factRows({ tags: ['a'], facts: [{ id: 'x', field: 'tags', value: 'a,b', source: 'ai', level }] })[0].value;
  assert.deepEqual([tags('suggested'), tags('yours')], ['+ a, + b', 'a, b']);
});

test('suggestions of equal value keep their own ids', () => {
  const guess = (id) => ({ id, field: 'type', value: 'nas', source: 'ai', level: 'suggested' });
  assert.deepEqual(collapse([guess('a'), guess('b')]).map(({ id }) => id), ['a', 'b']);
});

test('tags are split as the server does', () => {
  assert.deepEqual(splitTags(' a, ,b,a'), ['a', 'b']);
  assert.deepEqual(splitTags(undefined), []);
});

test('the heatmap holds every block, by local day', () => {
  const { device } = fixture().device;
  const days = heatDays(device.presence, device.firstSeen);
  const cells = days.flatMap((day) => day.cells);
  assert.equal(cells.length, 120);
  assert.equal(cells.filter(({ state }) => state === 'seen').length, [...device.presence.blocks].filter((block) => block === '1').length);
  assert.ok(days.length === 30 || days.length === 31);
  assert.ok(days.slice(1, -1).every((day) => day.cells.length === 4));
  assert.ok(cells[0].title.includes(clock(device.presence.start)));
  assert.match(heatSummary(device.presence, days), /^Seen in 97% of the 6-hour blocks, with gaps on .+/);
});

test('blocks from before a device was found are no gaps', () => {
  const presence = { start: '2026-12-28T00:00:00Z', blockHours: 6, blocks: '00101', percent: 67 };
  const days = heatDays(presence, '2026-12-28T12:00:00Z');
  assert.deepEqual(days.flatMap((day) => day.cells.map(({ state }) => state)), ['before', 'before', 'seen', 'missed', 'seen']);
  const summary = (states) => heatSummary(presence, states.map((state, index) => ({ day: `D${index}`, cells: [{ state }] })));
  assert.match(summary(['seen', 'before']), /, without gaps$/);
  assert.match(summary(['missed', 'seen', 'missed']), /, with gaps on D0, D2$/);
  assert.match(summary(Array(5).fill('missed')), /, with gaps on 5 days$/);
});

test('edits read as what the user did', () => {
  const cases = [
    [{ field: 'tags', to: 'a,b' }, 'You tagged it a, b'],
    [{ field: 'tags', from: 'a,b', to: 'b,c' }, 'You tagged it c and removed the tag a'],
    [{ field: 'tags', from: 'a,b' }, 'You removed the tags a, b'],
    [{ field: 'tags', from: 'a,b', to: 'b,a' }, 'You changed the tags'],
    [{ field: 'note', to: 'long' }, 'You wrote the note'],
    [{ field: 'note', from: 'a', to: 'b' }, 'You changed the note'],
    [{ field: 'note', from: 'a' }, 'You removed the note'],
    [{ field: 'type', from: 'unknown', to: 'nas' }, 'You changed the type from Unidentified to NAS'],
    [{ field: 'model', to: 'X' }, 'You set the model to X'],
    [{ field: 'name', from: 'X' }, 'You removed the name X'],
    [{ field: 'name' }, 'You removed the name'],
  ];
  for (const [change, want] of cases) assert.equal(historyText({ kind: 'edited', ...change }), want);
  assert.equal(historyText({ kind: 'went-away' }), 'Stopped answering');
});

/** A view context whose requests are answered with a device, or refused. */
function view({ status = 200 } = {}) {
  const sent = [];
  const networks = [];
  globalThis.fetch = async (url, { method, body }) => {
    sent.push([method, url, body && JSON.parse(body)]);
    return new Response(status === 204 ? null : '{"network":"n","device":{"id":"d1"}}', { status });
  };
  const attempt = async (action) => {
    try {
      return await action();
    } catch {
      return undefined;
    }
  };
  return { context: { attempt, setNetwork: (network) => networks.push(network) }, sent, networks };
}

const path = '/api/devices/d1';

test('types are known ones by either name, or as typed', () => {
  const cases = [['NAS', 'nas'], ['tv', 'tv'], ['Unidentified', 'unknown'], ['3D printer', '3D printer'], ['', '']];
  for (const [text, want] of cases) assert.equal(typeFrom(text), want);
});

test('setting a type sends only a changed one', async () => {
  const own = [{ field: 'type', level: 'yours', value: 'nas' }];
  const cases = [
    [[], null, []], [[], '', []], [own, 'NAS', []],
    [[{ field: 'type', level: 'yours', value: 'my thing' }], 'My thing', []],
    [[], 'Printer', [['PATCH', path, { type: 'printer' }]]], [own, '', [['PATCH', path, { type: '' }]]],
  ];
  for (const [facts, answer, want] of cases) {
    const { context, sent } = view();
    let asked;
    await setType(context, { id: 'd1', type: 'nas', facts }, async (question) => {
      asked = question;
      return answer;
    });
    assert.deepEqual(sent, want);
    const value = facts[0]?.value;
    assert.deepEqual([asked.value, asked.placeholder, asked.maxLength], [value === 'nas' ? 'NAS' : value ? 'My thing' : '', 'NAS', 100]);
  }
});

test('setting a model edits only the user\'s own', async () => {
  const fact = (level, value) => ({ field: 'model', level, value });
  const discovered = [fact('derived', 'Rule'), fact('stated', 'Said'), fact('suggested', 'Guess')];
  const cases = [
    [discovered, null, []], [discovered, '', []], [[fact('yours', 'Mine')], 'Mine', []],
    [discovered, 'New', [['PATCH', path, { model: 'New' }]]],
    [[fact('yours', 'Mine'), ...discovered], '', [['PATCH', path, { model: '' }]]],
  ];
  for (const [facts, answer, want] of cases) {
    const { context, sent } = view();
    let asked;
    await setModel(context, { id: 'd1', facts }, async (question) => {
      asked = question;
      return answer;
    });
    assert.deepEqual(sent, want);
    const own = facts.find(({ level }) => level === 'yours')?.value ?? '';
    const placeholder = facts.some(({ level }) => level === 'stated') ? 'Said' : '';
    assert.deepEqual([asked.value, asked.placeholder, asked.maxLength], [own, placeholder, 100]);
  }
});

test('an answer is told to bring nothing only when it was asked for and has arrived', () => {
  const device = (enrichment, ...values) => ({
    enrichment, facts: values.map((value) => ({ id: value, field: 'name', value, level: 'suggested' })),
  });
  const cases = [
    [device('done'), true], [device('suggested', 'a'), true], [device('queued', 'a'), true],
    [device('suggested', 'b'), false], [device('failed', 'a'), false],
  ];
  for (const [answer, nothing] of cases) {
    const watch = watchAnswer(device('suggested', 'a'));
    assert.equal(watch.isAnsweredWithNothing(answer), false, 'before the request was accepted');
    watch.sent();
    assert.equal(watch.isAnsweredWithNothing(device('analysing', 'a')), false);
    assert.equal(watch.isAnsweredWithNothing(answer), nothing);
    assert.equal(watch.isAnsweredWithNothing(answer), false, 'told once');
  }
});

test('a name is limited to what the server takes', async () => {
  await renameDevice(view().context, { id: 'd1' }, async ({ maxLength }) => {
    assert.equal(maxLength, 100);
    return null;
  });
});

test('a tag is removed and a suggestion decided', async () => {
  const { context, sent, networks } = view();
  await removeTag(context, { id: 'd1', tags: ['a', 'b'] }, 'a');
  await decide(context, 'd1', 'f1', 'dismiss');
  assert.deepEqual(sent, [['PATCH', path, { tags: ['b'] }], ['POST', `${path}/suggestions/f1`, { action: 'dismiss' }]]);
  assert.deepEqual(networks, ['n', 'n']);
  const refused = view({ status: 404 });
  assert.equal(await decide(refused.context, 'd1', 'f1', 'accept'), undefined);
  assert.deepEqual(refused.networks, []);
});

test('forgetting asks first and tells whether it worked', async () => {
  const cases = [[false, 204, false, 0], [true, 204, true, 1], [true, 500, false, 1]];
  for (const [sure, status, want, requests] of cases) {
    const { context, sent } = view({ status });
    assert.equal(await forget(context, { id: 'd1', name: 'Mine' }, async ({ text }) => {
      assert.match(text, /^Mine is removed with its facts, tags, note and presence\. Its past changes stay in Changes\./);
      return sure;
    }), want);
    assert.equal(sent.length, requests);
  }
});
