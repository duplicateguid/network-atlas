import assert from 'node:assert/strict';
import { beforeEach, test } from 'node:test';

import { clock, dayMonth, setServerTime } from '../ui/format.js';
import { mergeAI, mergeRun } from '../ui/views/scans.js';
import { checkAI, composeAI, modelOptions, readAI, testHint } from '../ui/views/scans/ai.js';
import { createDraft } from '../ui/views/scans/draft.js';
import { checkSchedule, composeSchedule, intervalOptions, readSchedule } from '../ui/views/scans/schedule.js';
import * as text from '../ui/views/scans/text.js';
import { fixture, serverTime } from './helpers.js';

beforeEach(() => setServerTime(serverTime));

test('lengths of time', () => {
  for (const [ms, want] of [[0, '0.0 s'], [100, '0.1 s'], [4100, '4.1 s'], [38000, '38 s'], [59600, '1 min'], [60000, '1 min'], [80000, '1 min 20 s']]) {
    assert.equal(text.took(ms), want);
  }
  for (const [minutes, want] of [[15, '15 minutes'], [60, '1 hour'], [90, '90 minutes'], [1440, '24 hours']]) assert.equal(text.intervalText(minutes), want);
});

test('a time of another day names the day', () => {
  const old = '2026-12-02T09:00:00Z';
  assert.equal(text.moment(serverTime), clock(serverTime));
  assert.equal(text.moment(old), `${dayMonth(old)} ${clock(old)}`);
  assert.equal(text.moment(undefined), '');
});

test('the fixture runs read as rows', () => {
  assert.deepEqual(fixture().scans.runs.map((run) =>
    [text.tierLabel(run.tier), text.triggerLabel(run.trigger), text.runTook(run), text.runMark(run).text, text.runFound(run)]), [
    ['Sweep', 'On request', '6.0 s', 'Running', '5 answered'],
    ['Sweep', 'Schedule', '14 s', 'OK', '8 answered'],
    ['Inventory', 'Schedule', '38 s', 'OK', '9 answered'],
    ['Sweep', 'Schedule', '2.0 s', 'Failed', 'nmap: exit status 1'],
    ['Inventory', 'Imported', '41 s', 'OK', '7 answered'],
  ]);
  assert.equal(text.runFound({ status: 'cancelled' }), 'Stopped before it finished');
  assert.deepEqual(text.runMark({ status: 'constructor' }), { text: 'constructor', tone: 'dim' });
});

test('the fixture collectors read as rows', () => {
  const rows = fixture().collectors.collectors.map((state) =>
    [state.name, text.collectorMark(state).text, text.collectorTook(state)]);
  assert.deepEqual(rows, [
    ['neighbour', 'OK', 'live'], ['mdns', 'OK', 'live'], ['nmap', 'Running', '6.0 s'], ['names', 'OK', '4.1 s'],
    ['local-sockets', 'OK', '0.1 s'], ['usb-devices', 'OK', '0.3 s'], ['bluetooth-controller', 'Paused', '0.0 s'],
    ['networkctl-status', 'Not here', ''], ['upnp', 'Failed', '0.0 s'], ['banner', 'Timed out', '10 s'], ['lsblk', 'Not installed', '0.0 s'],
  ]);
  const paused = fixture().collectors.collectors.find(({ status }) => status === 'paused');
  assert.match(text.collectorFound(paused), /^Timed out 3 runs in a row\. Tries again 1 Jan \d\d:\d\d\.$/);
  assert.equal(text.collectorLastRun({ tier: 'sweep', status: 'running' }), 'now');
  assert.equal(text.collectorLastRun({ tier: 'listen', status: 'running' }), 'live');
  assert.equal(text.collectorLastRun({ status: 'not-applicable' }), 'never');
  assert.equal(text.collectorTook({ tier: 'listen', status: 'failed' }), '');
});

test('the tiers say when they ran and run next', () => {
  const { tiers } = fixture().scans;
  const { schedule } = fixture().settings;
  const [listen, sweep, inventory] = tiers;
  assert.deepEqual(text.tierText(listen, schedule), { chip: { text: 'Listening', tone: 'aqua' }, figures: '212 sightings today · last 40 s ago' });
  assert.equal(text.tierText({ ...listen, running: false }).chip.text, 'Not listening');
  assert.equal(text.tierText(sweep, schedule).chip.text, 'Running');
  assert.equal(text.tierText({ ...sweep, running: false }, schedule).chip.text, 'Every 15 minutes');
  assert.match(text.tierText(sweep, schedule).figures, /^last \d\d:\d\d · typically 14 s · next \d\d:\d\d$/);
  assert.equal(text.tierText(inventory, schedule).chip.text, 'Daily at 06:00');
  const idle = { tier: 'inventory', running: false, typicalDurationMs: 0 };
  assert.deepEqual(text.tierText(idle, { inventoryAt: '' }), { chip: { text: 'On request', tone: 'dim' }, figures: 'never ran' });
  assert.equal(text.tierText({ ...idle, tier: 'sweep' }, { sweepIntervalMinutes: 0 }).chip.text, 'On request');
  assert.equal(text.tierText(idle).chip.text, 'Scheduled');
});

test('progress leaves out what is not counted', () => {
  const [run] = fixture().scans.runs;
  assert.deepEqual(text.progressText(run), {
    title: 'Sweep running · probing 192.168.50.0/24', figures: 'step 2 of 3 · 104 of 254 addresses · 5 answered · 6 s',
  });
  const start = { ...run, progress: { step: 0, steps: 0, done: 0, total: 0, answered: 0 } };
  assert.deepEqual(text.progressText(start), { title: 'Sweep running', figures: '0 answered · 6 s' });
});

test('the preview shows what is sent, on lines of its own', () => {
  const preview = text.previewText(fixture().scans.ai.preview);
  assert.equal(preview.split('\n\n').length, 3);
  assert.match(preview, /^vendor: {4}none\nmac: {7}private \(address not sent\)\nnames: {5}Mobile Device \(rules\)/);
  assert.match(preview, /names: {5}Office TV \(mdns\)\n {11}lgwebostv\.local \(mdns\)/);
  const sly = { devices: [{ vendor: 'A\nmac: x\u202e', names: [{ value: 'b\r\n\u2028c', source: 'mdns' }] }] };
  assert.equal(text.previewText(sly), 'vendor:    A mac: x \nmac:       not private (address not sent)\nnames:     b c (mdns)\nservices:  none\nprobes:    none');
  assert.equal(text.previewText(undefined), '');
});

test('the last test of the CLI', () => {
  const at = serverTime;
  assert.match(text.lastCheckText({ lastCheck: { at, ok: true, durationMs: 2100 } }), /^worked \d\d:\d\d · 2\.1 s$/);
  assert.match(text.lastCheckText({ lastCheck: { at, ok: false, error: 'exit\nstatus 1' } }), /^failed \d\d:\d\d · exit status 1$/);
  assert.match(text.lastCheckText({ lastCheck: { at, ok: false } }), /no reason given$/);
  assert.match(text.lastCheckText(undefined), /^not tested/);
});

test('the source of the models is told', () => {
  const { models, fallbackModels } = fixture();
  const cases = [
    [{ list: models }, /own aliases/], [{ list: { ...models, cli: 'copilot' } }, /^Read from the CLI/],
    [{ list: fallbackModels }, /built-in/], [{ list: { ...models, source: 'stale' } }, /earlier/],
    [{ loading: true }, /^Reading/], [{ list: models, error: new Error('no') }, /could not be read: no\./], [undefined, /^$/],
  ];
  for (const [state, want] of cases) assert.match(text.modelsText(state), want);
});

test('the stored interval is always offered', () => {
  assert.deepEqual(intervalOptions(45).slice(0, 5).map(({ id }) => id), ['5', '15', '30', '45', '60']);
  assert.equal(intervalOptions(0).filter(({ id }) => id === '0').length, 1);
});

test('the sections survive being read and composed', () => {
  const { schedule, ai } = fixture().settings;
  const { approvedSubnets, ...times } = schedule;
  assert.ok(approvedSubnets);
  assert.deepEqual(composeSchedule(readSchedule(schedule)), times);
  assert.deepEqual(composeAI(readAI(ai)), ai);
  assert.deepEqual(composeSchedule({ interval: '0', daily: false, time: '' }), { sweepIntervalMinutes: 0, inventoryAt: '' });
  assert.ok(checkSchedule({ daily: true, time: '' }));
  assert.equal(checkSchedule({ daily: false, time: '' }), '');
  for (const [limit, model, fine] of [['0', 'haiku', true], ['5', '', false], ['', 'haiku', false], ['-1', 'haiku', false], ['1.5', 'haiku', false], ['1e3', 'haiku', false]]) {
    assert.equal(checkAI({ limit, model }) === '', fine, limit);
  }
});

test('a stored model that is not listed stays a choice', () => {
  const listed = [{ id: 'a', name: 'A' }, { id: 'b', name: '' }];
  assert.deepEqual(modelOptions(listed, 'a').map(({ label }) => label), ['A', 'b']);
  assert.deepEqual(modelOptions(listed, 'x').at(-1), { id: 'x', label: 'x (not in the list)' });
  assert.equal(modelOptions([], '')[0].id, '');
});

test('why the CLI cannot be tested', () => {
  const stored = { enabled: true, cli: 'claude', model: 'haiku' };
  assert.match(testHint({ ...stored, enabled: false }, stored), /^While AI is off/);
  assert.match(testHint(stored, { ...stored, model: 'opus' }), /Save first/);
  assert.match(testHint(stored, stored), /does not count/);
});

const simple = () => {
  const draft = createDraft({ read: ({ a, b }) => ({ a, b }), compose: ({ a, b }) => ({ a, b }) });
  draft.update({ a: 1, b: 1 });
  return draft;
};

test('a draft keeps what was edited and follows the rest', () => {
  const draft = simple();
  draft.set('a', 2);
  draft.update({ a: 1, b: 5 });
  assert.deepEqual(draft.values(), { a: 2, b: 5 });
  assert.deepEqual(draft.patch(), { a: 2 });
  assert.equal(draft.outdated(), false);
  draft.update({ a: 3, b: 5 });
  assert.equal(draft.outdated(), true);
  draft.set('a', 3);
  assert.equal(draft.dirty(), false);
  assert.equal(draft.outdated(), false);
});

test('a draft ends when it is saved, stored elsewhere or discarded', () => {
  for (const end of [(draft) => draft.update({ a: 2, b: 1 }, true), (draft) => draft.update({ a: 2, b: 1 }), (draft) => draft.discard()]) {
    const draft = simple();
    draft.set('a', 2);
    end(draft);
    assert.equal(draft.dirty(), false);
    assert.equal(draft.outdated(), false);
  }
});

test('what is typed on during a save is not taken for a change elsewhere', () => {
  const draft = simple();
  draft.set('a', 3);
  draft.update({ a: 2, b: 1 }, true);
  assert.deepEqual([draft.patch(), draft.outdated()], [{ a: 3 }, false]);
});

test('a change back during a save is kept until the answer', () => {
  const draft = simple();
  draft.set('a', 2);
  draft.hold(true);
  draft.set('a', 1);
  draft.update({ a: 1, b: 1 }); // read before the save
  draft.update({ a: 2, b: 1 }, true);
  draft.hold(false);
  assert.deepEqual([draft.values().a, draft.patch(), draft.outdated()], [1, { a: 1 }, false]);
  draft.set('a', 2);
  assert.equal(draft.dirty(), false);
});

test('live updates are merged', () => {
  const { scans } = fixture();
  const [run] = scans.runs;
  const ended = mergeRun(scans, { ...run, status: 'ok' });
  assert.equal(ended.runs.length, scans.runs.length);
  assert.deepEqual([ended.runs[0].status, ended.tiers[1].running], ['ok', false]);
  const started = mergeRun(scans, { ...run, id: 'new', tier: 'inventory' });
  assert.deepEqual([started.runs[0].id, started.tiers[2].running], ['new', true]);
  const { ai } = mergeAI(scans, { enabled: false });
  assert.deepEqual([ai.enabled, ai.cli, ai.preview], [false, scans.ai.cli, scans.ai.preview]);
});
