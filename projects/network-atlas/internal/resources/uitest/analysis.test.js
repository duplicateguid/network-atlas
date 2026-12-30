import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { beforeEach, test } from 'node:test';

import { evidenceText, isUnanswered } from '../ui/device-info.js';
import { setServerTime } from '../ui/format.js';
import { header } from '../ui/views/device/header.js';
import { enrichmentMark } from '../ui/views/devices/table.js';
import { installDom } from './dom.js';
import { fixture, serverTime } from './helpers.js';

const read = (path) => readFileSync(new URL(`../ui/${path}`, import.meta.url), 'utf8');

beforeEach(() => {
  installDom();
  setServerTime(serverTime);
});

/** The fixture's unidentified device, once the model has answered. */
const answered = (change = {}) => ({ ...fixture().devices.devices.find(({ id }) => id === 'd8'), enrichment: 'done', ...change });
const fact = (field, level = 'stated') => ({ field, level, value: 'x' });

test('a device that was analysed and is still unidentified says so', () => {
  assert.equal(enrichmentMark(answered()).textContent, 'Analysedstill unidentified');
  assert.equal(enrichmentMark(answered({ type: 'nas' })), null);
  assert.ok(!isUnanswered(answered({ enrichment: 'queued' })));
});

const show = (device, actions = {}) => header(device, actions).filter(Boolean);
const suggestButton = (nodes) => nodes[0].querySelectorAll('button')[0];

test('the device page says what there is to go on and asks again', () => {
  let asked = 0;
  const nodes = show(answered({ facts: [fact('vendor', 'derived')] }), { onSuggest: () => { asked += 1; } });
  assert.match(nodes.at(-1).textContent, /Still unidentified\. Only this is known to go on: the vendor\./);
  assert.equal(nodes.at(-1).querySelectorAll('button').length, 0);
  suggestButton(nodes).click();
  assert.equal(asked, 1);
});

test('every device can be asked about, by a name that says whether it was before', () => {
  const cases = [
    [{ enrichment: undefined }, 'Suggest a name', false],
    [{ enrichment: 'queued' }, 'Suggest a name', false],
    [{ enrichment: 'queued', facts: [{ id: 'x', field: 'name', level: 'suggested', value: 'y' }] }, 'Suggest again', false],
    [{ enrichment: 'done', type: 'nas' }, 'Suggest again', false],
    [{ enrichment: 'failed' }, 'Suggest again', false],
    [{ enrichment: 'analysing' }, 'Suggest again', true],
  ];
  for (const [change, label, disabled] of cases) {
    const button = suggestButton(show(answered(change)));
    assert.deepEqual([button.textContent, button.getAttribute('disabled') !== null], [label, disabled]);
  }
});

test('the evidence is what discovery found, not what a model or the user said', () => {
  const cases = [
    [{ privateMac: true }, 'a private MAC address'],
    [{}, 'its MAC address'],
    [{ facts: [fact('latency'), fact('name', 'yours'), fact('model', 'suggested')] }, 'its MAC address'],
    [{ services: [{ source: 'ss' }] }, 'its MAC address'],
    [{ facts: [fact('hostname'), fact('vendor', 'derived'), fact('http-title')], services: [{ source: 'mdns' }] },
      'a name, the vendor, its services, its answers to probes'],
  ];
  for (const [device, want] of cases) assert.equal(evidenceText(device), want);
});

// An input is always :empty, so a rule that hides empty boxes hid the field of
// every dialog. The DOM of these tests has no styles to notice that with.
test('no style rule hides empty form fields', () => {
  const sheets = ['console.css', 'views/devices.css', 'views/device.css', 'views/changes.css', 'views/scans.css'];
  const hiding = sheets.flatMap((sheet) => read(sheet).match(/[^{}]*:empty[^{}]*\{[^}]*display:none[^}]*\}/g) ?? []);
  assert.ok(hiding.length > 0);
  for (const rule of hiding) assert.ok(rule.includes(':empty:not(input,textarea)'), rule);
});
