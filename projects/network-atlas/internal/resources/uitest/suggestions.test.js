import assert from 'node:assert/strict';
import { afterEach, test } from 'node:test';

import { acceptAll, listed, replacesSentence, reviewItem, suggestionsOf } from '../ui/suggestions.js';

const realFetch = globalThis.fetch;
afterEach(() => { globalThis.fetch = realFetch; });

const fact = (id, field, value, confidence = 'high', rationale = 'Why') => ({
  id, field, value, level: 'suggested', source: 'ai', suggestion: { confidence, rationale },
});
const yours = (field, value = 'Mine') => ({ id: `y-${field}`, field, value, level: 'yours' });
const device = (facts, rest = {}) => ({ id: 'd1', hostname: 'host.local', facts, ...rest });

test('what would be replaced reads as a sentence, in lower case', () => {
  const cases = [
    [['a'], 'a'], [['a', 'b'], 'a and b'], [['a', 'b', 'c'], 'a, b and c'],
  ];
  for (const [words, want] of cases) assert.equal(listed(words), want);
  assert.equal(replacesSentence({ replaces: ['Name', 'Model'] }), 'Replaces your name and model.');
});

test('only suggested facts with an id count', () => {
  const facts = [fact('f1', 'name', 'A'), fact(undefined, 'model', 'B'), yours('type')];
  assert.deepEqual(suggestionsOf(device(facts)).map(({ id }) => id), ['f1']);
  assert.deepEqual(suggestionsOf({}), []);
  assert.equal(reviewItem(device([yours('name')])), null);
});

test('a review item gathers what is suggested for a device', () => {
  const item = reviewItem(device([
    fact('f4', 'tags', 'office, lab ,office', 'medium', 'Where it is.'),
    fact('f3', 'model', 'Intel NUC', 'high'),
    fact('f2', 'type', 'nas', 'high'),
    fact('f1', 'name', 'Workstation', 'high'),
  ]));
  assert.deepEqual(item, {
    deviceId: 'd1',
    factIds: ['f1', 'f2', 'f3', 'f4'],
    key: 'd1:f1,f2,f3,f4',
    name: 'Workstation',
    currentName: 'host.local',
    details: ['NAS', 'Intel NUC'],
    tags: ['office', 'lab'],
    rationale: 'Why Where it is.',
    confidence: 'medium',
    replaces: [],
    ticked: true,
  });
});

test('low confidence and replacing what the user set start unticked', () => {
  const cases = [
    { facts: [fact('f1', 'model', 'X', 'high')], confidence: 'high', replaces: [], ticked: true },
    { facts: [fact('f1', 'model', 'X', 'high'), fact('f2', 'type', 'tv', 'low')], confidence: 'low', replaces: [], ticked: false },
    { facts: [fact('f1', 'model', 'X', 'unheard-of')], confidence: 'low', replaces: [], ticked: false },
    { facts: [fact('f1', 'name', 'X'), fact('f2', 'type', 'tv'), yours('name'), yours('type')], confidence: 'high', replaces: ['Name', 'Type'], ticked: false },
    { facts: [fact('f1', 'name', 'X'), yours('type'), yours('name', '')], confidence: 'high', replaces: [], ticked: true },
    { facts: [fact('f1', 'tags', 'a'), yours('tags')], confidence: 'high', replaces: [], ticked: true },
  ];
  for (const { facts, confidence, replaces, ticked } of cases) {
    const item = reviewItem(device(facts));
    assert.deepEqual([item.confidence, item.replaces, item.ticked], [confidence, replaces, ticked]);
  }
});

test('the key changes when a suggestion is replaced, and a missing name stays empty', () => {
  const before = reviewItem(device([fact('f1', 'model', 'X')], { name: 'Kept' }));
  const after = reviewItem(device([fact('f9', 'model', 'X')], { name: 'Kept' }));
  assert.notEqual(before.key, after.key);
  assert.deepEqual([before.name, before.currentName], ['', 'Kept']);
});

/** A context, and a server that answers with the status given for a fact id. */
function serve(statuses = {}) {
  const sent = [];
  const notices = [];
  const networks = [];
  globalThis.fetch = async (url, { method, body }) => {
    const factId = url.split('/').pop();
    sent.push([method, url, JSON.parse(body).action]);
    const status = statuses[factId] ?? 200;
    return new Response(JSON.stringify(status === 200 ? { network: factId, device: {} } : { error: 'No luck' }), { status });
  };
  const context = { notify: (...notice) => notices.push(notice), setNetwork: (network) => networks.push(network) };
  return { context, sent, notices, networks };
}

const items = [{ deviceId: 'd1', factIds: ['f1', 'f2'] }, { deviceId: 'd2', factIds: ['f3'] }];

test('accepting goes through the suggestions one at a time', async () => {
  const { context, sent, notices, networks } = serve();
  const result = await acceptAll(context, items);
  assert.deepEqual(sent, [
    ['POST', '/api/devices/d1/suggestions/f1', 'accept'],
    ['POST', '/api/devices/d1/suggestions/f2', 'accept'],
    ['POST', '/api/devices/d2/suggestions/f3', 'accept'],
  ]);
  assert.deepEqual([result.devices, result.missed, result.responses.length], [2, 0, 3]);
  assert.deepEqual(networks, ['f1', 'f2', 'f3']);
  assert.deepEqual(notices, []);
});

test('a replaced suggestion is missed, and another failure stops', async () => {
  const cases = [
    { statuses: { f1: 404 }, devices: 2, missed: 1, sent: 3, notices: [] },
    { statuses: { f3: 404 }, devices: 1, missed: 1, sent: 3, notices: [] },
    { statuses: { f2: 500 }, devices: 1, missed: 0, sent: 2, notices: [['No luck', 'red']] },
  ];
  for (const { statuses, ...want } of cases) {
    const { context, sent, notices } = serve(statuses);
    const result = await acceptAll(context, items);
    assert.deepEqual({ devices: result.devices, missed: result.missed, sent: sent.length, notices }, want);
  }
});
