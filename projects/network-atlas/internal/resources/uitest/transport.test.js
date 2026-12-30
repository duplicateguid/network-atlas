import assert from 'node:assert/strict';
import { afterEach, test } from 'node:test';

import * as api from '../ui/api.js';

const realFetch = globalThis.fetch;
afterEach(() => { globalThis.fetch = realFetch; });

function answer(body, status = 200) {
  const calls = [];
  globalThis.fetch = async (url, options) => {
    calls.push({ url, ...options });
    return new Response(status === 204 ? null : body, { status });
  };
  return calls;
}

test('requests go to the documented routes', async () => {
  const cases = [
    [() => api.devices(), 'GET', '/api/devices'],
    [() => api.device('a/b'), 'GET', '/api/devices/a%2Fb'],
    [() => api.changes('7d'), 'GET', '/api/changes?range=7d'],
    [() => api.models({ refresh: true }), 'GET', '/api/ai/models?refresh=true'],
    [() => api.models(), 'GET', '/api/ai/models'],
    [() => api.editDevice('d1', { name: '' }), 'PATCH', '/api/devices/d1', { name: '' }],
    [() => api.forgetDevice('d1'), 'DELETE', '/api/devices/d1'],
    [() => api.decideSuggestion('d1', 'f 2', 'accept'), 'POST', '/api/devices/d1/suggestions/f%202', { action: 'accept' }],
    [() => api.scanNow(), 'POST', '/api/scans', { tier: 'sweep' }],
    [() => api.approveSubnet('10.0.0.0/24'), 'POST', '/api/subnets', { cidr: '10.0.0.0/24' }],
    [() => api.enrich('test'), 'POST', '/api/enrich', { action: 'test' }],
    [() => api.enrich('run', 'd1'), 'POST', '/api/enrich', { action: 'run', deviceId: 'd1' }],
    [() => api.clearSuggestions(), 'DELETE', '/api/suggestions'],
  ];
  for (const [call, method, url, body] of cases) {
    const calls = answer('{}');
    await call();
    const [sent] = calls;
    assert.equal(sent.method, method);
    assert.equal(sent.url, url);
    assert.deepEqual(sent.body && JSON.parse(sent.body), body);
  }
});

test('only a refresh of the models names the client', async () => {
  for (const [refresh, want] of [[true, '1'], [false, undefined]]) {
    const calls = answer('{}');
    await api.models({ cli: 'copilot', refresh });
    assert.equal(calls[0].headers['X-Network-Atlas'], want);
    assert.equal(calls[0].headers.Accept, 'application/json');
  }
});

test('failures carry a message and a status', async () => {
  answer('{"error":"device not found"}', 404);
  await assert.rejects(api.device('x'), { name: 'ApiError', status: 404, message: 'device not found' });
  answer('<html>', 502);
  await assert.rejects(api.devices(), { status: 502, message: 'The server answered 502' });
  globalThis.fetch = async () => { throw new TypeError('failed'); };
  await assert.rejects(api.devices(), { status: 0, message: 'Network Atlas is not answering' });
  answer('', 204);
  assert.equal(await api.forgetDevice('d1'), null);
});

test('an aborted request stays an AbortError', async () => {
  globalThis.fetch = async (url, { signal }) => { throw signal.reason; };
  await assert.rejects(api.devices(AbortSignal.abort()), { name: 'AbortError' });
});

test('events are passed on, and a lost connection asks for a fresh fetch', async (context) => {
  context.mock.timers.enable({ apis: ['setTimeout'] });
  context.mock.method(console, 'error', () => {});
  const sources = [];
  globalThis.EventSource = class extends EventTarget {
    static CLOSED = 2;
    constructor() { super(); this.readyState = 0; sources.push(this); }
    close() { this.readyState = 2; }
  };
  const events = await import('../ui/events.js');
  const seen = [];
  const stop = events.on(events.DEVICE_REMOVED, ({ deviceId }) => seen.push(deviceId));
  events.on(events.DEVICE_REMOVED, () => { throw new Error('a broken handler'); });
  events.on(events.RESYNC, () => seen.push('resync'));
  events.on(events.LINK, ({ live }) => seen.push(live));
  const send = (data) => sources.at(-1).dispatchEvent(new MessageEvent(events.DEVICE_REMOVED, { data }));

  events.connect();
  sources[0].onopen();
  send('{"deviceId":"d1"}');
  send('not json');
  stop();
  send('{"deviceId":"d2"}');
  assert.deepEqual(seen, [true, 'resync', 'd1'], 'the first opening asks for a fresh fetch');

  sources[0].readyState = 2;
  sources[0].onerror();
  assert.equal(events.isLive(), false);
  context.mock.timers.tick(5_000);
  assert.equal(sources.length, 2);
  sources[1].onopen();
  assert.deepEqual(seen, [true, 'resync', 'd1', false, true, 'resync']);
});
