import assert from 'node:assert/strict';
import { beforeEach, test } from 'node:test';

import * as info from '../ui/device-info.js';
import * as format from '../ui/format.js';
import { deviceHref, matchRoute } from '../ui/routes.js';
import { layout, sectorOf, size } from '../ui/views/devices/scope-layout.js';
import { enrichmentSentences } from '../ui/views/devices/status.js';
import { fixture, serverTime } from './helpers.js';

beforeEach(() => format.setServerTime(serverTime));

const device = (id) => fixture().devices.devices.find((entry) => entry.id === id);

test('durations, ages, counts and sizes', () => {
  const cases = [
    [format.duration(14_000), '14 s'], [format.duration(-5), '0 s'], [format.duration(3 * 3_600_000), '3 h'],
    [format.duration(60_000, true), '1 minute'], [format.duration(2 * 86_400_000, true), '2 days'],
    [format.ago('2026-12-29T13:31:59Z'), 'just now'], [format.ago('2026-12-29T13:29:30Z', true), '2 minutes ago'], [format.ago(''), ''],
    [format.pad2(8), '08'], [format.pad2(120), '120'], [format.plural(1, 'device'), '1 device'], [format.plural(0, 'device'), '0 devices'],
    [format.bytes(12), '12 B'], [format.bytes(3_250_585), '3.1 MB'], [format.clock(undefined), ''],
  ];
  for (const [got, want] of cases) assert.equal(got, want);
});

test('a bad server time keeps the last good one', () => {
  format.setServerTime('nonsense');
  assert.ok(Math.abs(format.now() - Date.parse(serverTime)) < 5_000);
});

test('the fixture gives the counts the server reports', () => {
  const { devices, counts } = fixture().devices;
  const count = (filter) => devices.filter(filter).length;
  assert.deepEqual({
    total: count(info.filters.all), online: count(info.filters.online), new: count(info.filters.new),
    unidentified: count(info.filters.unidentified), away: count(info.awayThisWeek),
  }, counts);
  for (const entry of devices) assert.equal(info.isNew(entry), entry.new, entry.id);
});

test('names fall back to the hostname, the address and the MAC', () => {
  const address = { ip: '192.168.50.9', family: 'ipv4', current: true };
  const cases = [
    [{ name: 'A', hostname: 'b' }, 'A'], [{ hostname: 'b', addresses: [address] }, 'b'],
    [{ addresses: [address], mac: 'm' }, address.ip], [{ mac: 'm' }, 'm'], [{}, 'Unnamed device'],
  ];
  for (const [entry, want] of cases) assert.equal(info.displayName(entry), want);
});

test('descriptions and states', () => {
  assert.equal(info.describe(device('d3')), 'Display · Google Nest Hub');
  assert.equal(info.describe(device('d2')), 'This machine · Computer · Intel');
  assert.equal(info.describe(device('d9')), 'Unidentified · private MAC');
  assert.deepEqual(info.stateOf(device('d1')), { text: 'Online', tone: 'aqua' });
  assert.deepEqual(info.stateOf(device('d8')), { text: 'New', tone: 'amber' });
  assert.deepEqual(info.stateOf(device('d9')), { text: 'Away 3 h', tone: 'dim' });
  assert.equal(info.typeLabel('camera'), 'Camera');
  assert.equal(info.typeLabel('constructor'), 'Constructor');
  assert.equal(info.sourceLabel('toString'), 'toString');
});

test('addresses prefer a current IPv4 one', () => {
  assert.equal(info.primaryAddress(device('d3')), '192.168.50.21');
  assert.equal(info.primaryAddress({ addresses: [{ ip: 'fe80::1', family: 'ipv6', current: true }, { ip: '10.0.0.2', family: 'ipv4', current: false }] }), 'fe80::1');
  assert.equal(info.primaryAddress({}), '');
  assert.deepEqual(['192.168.50.21', '2001:db8::23', ''].map(info.shortAddress), ['.21', ':23', '']);
});

test('services are summarised once each', () => {
  assert.equal(info.serviceSummary(device('d2')), 'SSH · Samba · 2 more');
  assert.equal(info.serviceSummary(device('d8')), 'None advertised');
  assert.equal(info.serviceSummary({ services: [{ label: 'HTTP' }, { label: 'HTTP' }, { name: 'x' }] }), 'HTTP · x');
  assert.equal(info.serviceText({ name: 'n', protocol: 'udp', port: 53 }), 'n · udp 53');
});

test('search needs every word, in any field', () => {
  const found = (search) => fixture().devices.devices.filter((entry) => info.matches(entry, search)).map((entry) => entry.id);
  assert.deepEqual(found('google cast'), ['d3', 'd4']);
  assert.deepEqual(found('00:00:5E:00:53:01'), ['d1']);
  assert.deepEqual(found('living-room'), ['d3']);
  assert.deepEqual(found('8096'), ['d2']);
  assert.equal(found('').length, 10);
  assert.deepEqual(found('google printer'), []);
});

test('online devices come first, by address', () => {
  const ids = fixture().devices.devices.reverse().sort(info.byPresence).map((entry) => entry.id);
  assert.deepEqual(ids, ['d1', 'd2', 'd3', 'd4', 'd5', 'd6', 'd7', 'd8', 'd9', 'd10']);
});

test('every change of the fixture reads as a sentence', () => {
  const { device: detail, changes } = fixture();
  const text = detail.history.map(info.changeText);
  assert.equal(text[0], 'Back online after 5 h away');
  assert.equal(text[2], 'Address changed from 192.168.50.19 to 192.168.50.21');
  for (const change of [...detail.history, ...changes.changes]) assert.notEqual(info.changeText(change), change.kind);
  assert.equal(info.changeText({ kind: 'edited', field: 'name' }), 'You cleared your name');
  assert.equal(info.changeText({ kind: 'later' }), 'later');
});

test('routes', () => {
  const cases = [
    ['', 'devices', {}], ['#/devices', 'devices', {}], ['#/devices/a%2Fb', 'devices/:id', { id: 'a/b' }],
    ['#/devices/%E0%A4%A', 'devices/:id', { id: '%E0%A4%A' }], ['#/changes?range=7d', 'changes', {}],
    ['#/scans/', 'scans', {}], ['#/nowhere/at/all', 'devices', {}],
  ];
  for (const [hash, path, params] of cases) {
    const match = matchRoute(hash);
    assert.equal(match.route.path, path, hash);
    assert.deepEqual(match.params, params, hash);
  }
  assert.equal(matchRoute('#/changes?range=7d').query.get('range'), '7d');
  assert.equal(matchRoute(deviceHref('a/b?c')).params.id, 'a/b?c');
});

test('the scope places devices by type and by age', () => {
  const { devices } = fixture().devices;
  const { dots, older } = layout(devices, Date.parse(serverTime));
  assert.equal(dots.length, 9); // this machine is the centre
  assert.equal(older, 0);
  const at = (id) => dots.find((dot) => dot.device.id === id);
  const distance = ({ x, y }) => Math.hypot(x - size / 2, y - size / 2);
  assert.ok(at('d1').y < 100 && at('d3').x > 190 && at('d7').y > 170 && at('d8').x < 110);
  assert.ok(distance(at('d8')) < 76);
  assert.ok(distance(at('d9')) > 100 && distance(at('d9')) < 124);
  assert.ok(distance(at('d10')) > distance(at('d9')));
  assert.equal(at('d8').tone, 'new');
  assert.equal(at('d8').label.text, '.31');
});

test('the scope keeps many devices apart and inside, and counts the old ones', () => {
  const many = Array.from({ length: 60 }, (_, index) => ({
    id: `m${index}`, type: index % 2 ? 'tv' : 'thermostat', state: index % 10 === 9 ? 'away' : 'online',
    lastSeen: index === 59 ? '2026-12-01T00:00:00Z' : '2026-12-29T12:40:00Z', addresses: [{ ip: `10.0.0.${index}`, family: 'ipv4', current: true }],
  }));
  const { dots, older } = layout(many, Date.parse(serverTime));
  assert.equal(older, 1);
  assert.equal(dots.length, 59);
  assert.equal(new Set(dots.map((dot) => `${dot.x.toFixed(1)},${dot.y.toFixed(1)}`)).size, 59);
  for (const dot of dots) assert.ok(Math.hypot(dot.x - size / 2, dot.y - size / 2) <= 145);
  assert.equal(sectorOf({ type: 'thermostat' }), 'compute');
});

test('the enrichment strip says what is happening', () => {
  const base = { enabled: true, waiting: 0, enriched: 6, suggestionsWaiting: 0, callsToday: 0, dailyLimit: 5 };
  const cases = [
    [{}, /^Nothing waiting\. 6 devices enriched\.$/],
    [{ waiting: 2 }, /^2 devices queued for the next request\.$/],
    [{ waiting: 1, callsToday: 5 }, /limit of 5 calls is used up/],
    [{ lastError: 'claude: exit status 1' }, /last request failed: claude: exit status 1\./],
    [{ analysing: { sentAt: '2026-12-29T13:31:46Z', deviceIds: ['d8'] }, lastError: 'old', suggestionsWaiting: 1 }, /^Analysing 1 device in one request\. Sent .+, 1[45] s ago\. 1 suggestion waiting for you\.$/],
    [{ enabled: false, suggestionsWaiting: 2 }, /^Turned off\. 2 suggestions waiting for you\.$/],
  ];
  for (const [change, want] of cases) assert.match(enrichmentSentences({ ...base, ...change }).join(' '), want);
});
