import assert from 'node:assert/strict';
import { test } from 'node:test';

import { forgetDevice, neighbours, place, rememberList, showDevice, takeReturn } from '../ui/place.js';

const devices = [{ id: 'a', name: 'Alpha' }, { id: 'b', hostname: 'bravo.local' }, { id: 'c', name: 'Charlie' }];
const alpha = { id: 'a', name: 'Alpha' };
const bravo = { id: 'b', name: 'bravo.local' };
const charlie = { id: 'c', name: 'Charlie' };

test('it starts with everything shown and nowhere to return to', () => {
  assert.deepEqual(place, { filter: 'all', search: '', last: null });
  assert.equal(takeReturn(), null);
  assert.equal(neighbours('a'), null);
});

test('neighbours follow the list as it was shown', () => {
  rememberList(devices, 0);
  const cases = [
    ['a', { previous: null, next: bravo, position: 1, total: 3 }],
    ['b', { previous: alpha, next: charlie, position: 2, total: 3 }],
    ['c', { previous: bravo, next: null, position: 3, total: 3 }],
    ['z', null],
  ];
  for (const [id, want] of cases) assert.deepEqual(neighbours(id), want);
});

test('the way back is given once, with the name brought up to date', () => {
  rememberList(devices, 420);
  showDevice('b', 'Renamed');
  assert.equal(place.last, 'b');
  assert.deepEqual(neighbours('a').next, { id: 'b', name: 'Renamed' });
  assert.deepEqual(takeReturn(), { id: 'b', scrollY: 420 });
  assert.equal(takeReturn(), null);
});

test('a device outside the list is remembered but has no neighbours', () => {
  rememberList(devices, 7);
  showDevice('z', 'Zulu');
  assert.equal(neighbours('z'), null);
  assert.equal(neighbours('a').total, 3);
  assert.deepEqual(takeReturn(), { id: 'z', scrollY: 7 });
});

test('a forgotten device leaves the list, and the scroll position stays', () => {
  rememberList(devices, 99);
  showDevice('b', 'bravo.local');
  forgetDevice('b');
  assert.equal(place.last, null);
  assert.equal(neighbours('b'), null);
  assert.deepEqual(neighbours('a').next, charlie);
  assert.deepEqual(takeReturn(), { id: null, scrollY: 99 });
  showDevice('a', 'Alpha');
  forgetDevice('c');
  assert.equal(place.last, 'a');
});
