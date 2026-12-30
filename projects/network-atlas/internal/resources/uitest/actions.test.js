import assert from 'node:assert/strict';
import { afterEach, test } from 'node:test';

import { addTags, renameDevice } from '../ui/device-actions.js';
import { singleFlight } from '../ui/single-flight.js';
import { chooseDefault, pick, resized } from '../ui/views/devices/selection.js';

const realFetch = globalThis.fetch;
afterEach(() => { globalThis.fetch = realFetch; });

/** A view context whose requests are answered by the server below. */
function view() {
  const sent = [];
  const networks = [];
  globalThis.fetch = async (url, options) => {
    sent.push(JSON.parse(options.body));
    return new Response('{"network":"n","device":{"id":"d1"}}');
  };
  const context = { attempt: (action) => action(), setNetwork: (network) => networks.push(network) };
  return { context, sent, networks };
}

test('renaming sends only a changed name, and offers the discovered one as placeholder', async () => {
  const cases = [
    { device: { id: 'd1', hostname: 'host' }, answer: '', want: [] },
    { device: { id: 'd1', hostname: 'host' }, answer: null, want: [] },
    { device: { id: 'd1', hostname: 'host', name: 'Mine' }, answer: 'Mine', want: [] },
    { device: { id: 'd1', hostname: 'host', name: 'Mine' }, answer: '', want: [{ name: '' }] },
    { device: { id: 'd1', hostname: 'host' }, answer: 'Other', want: [{ name: 'Other' }] },
  ];
  for (const { device, answer, want } of cases) {
    const { context, sent, networks } = view();
    let asked;
    const response = await renameDevice(context, device, async (question) => {
      asked = question;
      return answer;
    });
    assert.equal(asked.value, device.name ?? '');
    assert.equal(asked.placeholder, 'host');
    assert.deepEqual(sent, want);
    assert.equal(response?.device.id, want.length ? 'd1' : undefined);
    assert.equal(networks.length, want.length);
  }
});

test('adding tags keeps the old ones and offers those in use', async () => {
  const device = { id: 'd1', tags: ['a'] };
  const cases = [[null, []], [' , ', []], ['b, a ,c', [{ tags: ['a', 'b', 'c'] }]]];
  for (const [answer, want] of cases) {
    const { context, sent } = view();
    let offered;
    await addTags(context, device, [device, { tags: ['z', 'a'] }, {}], async ({ options }) => {
      offered = options;
      return answer;
    });
    assert.deepEqual(offered, ['a', 'z']);
    assert.deepEqual(sent, want);
  }
});

test('a failed edit changes nothing', async () => {
  const context = { attempt: async () => undefined, setNetwork: () => assert.fail('no response') };
  assert.equal(await addTags(context, { id: 'd1' }, undefined, async () => 'x'), undefined);
});

test('one load runs at a time, and a burst costs one more', async (context) => {
  context.mock.timers.enable({ apis: ['setTimeout'] });
  const settle = () => new Promise((resolve) => { setImmediate(resolve); });
  const loads = [];
  const flight = singleFlight(() => new Promise((resolve) => { loads.push(resolve); }), 1000);
  const finish = async () => {
    loads.at(-1)();
    await settle();
  };

  flight.changed(); // nothing is loading: the screen is already newest
  flight.request();
  flight.request();
  flight.changed();
  assert.equal(loads.length, 1);
  await finish();
  flight.request(); // the waiting load will answer this too
  assert.equal(loads.length, 1);
  context.mock.timers.tick(1000);
  assert.equal(loads.length, 2);
  await finish();
  context.mock.timers.tick(1000);
  assert.equal(loads.length, 2);

  flight.request();
  flight.changed();
  await finish();
  flight.stop();
  context.mock.timers.tick(1000);
  flight.request();
  assert.equal(loads.length, 3);
});

test('only a choice of the user survives a window narrowing', () => {
  const devices = [
    { id: 'a', state: 'online', addresses: [{ ip: '192.168.50.2' }] },
    { id: 'b', state: 'online', new: true, addresses: [{ ip: '192.168.50.3' }] },
  ];
  const remembered = { selected: null, automatic: false };
  chooseDefault(remembered, devices, false);
  assert.equal(remembered.selected, null);
  chooseDefault(remembered, devices, true);
  assert.equal(remembered.selected, 'b');
  chooseDefault(remembered, devices, true);
  resized(remembered, devices, false);
  assert.equal(remembered.selected, null);
  resized(remembered, devices, true);
  assert.equal(remembered.selected, 'b');
  pick(remembered, 'a');
  resized(remembered, devices, false);
  assert.equal(remembered.selected, 'a');
  chooseDefault(remembered, [], true);
  assert.equal(remembered.selected, null);
});
