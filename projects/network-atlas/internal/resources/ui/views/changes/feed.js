// The feed of changes and the bar that compares sweeps.

import { button, chip, el, empty, panel } from '../../components.js';
import { displayName } from '../../device-info.js';
import { clock, dayMonth, number, plural } from '../../format.js';
import { deviceHref } from '../../routes.js';
import { byDay, describeChange, isJoin, markOf } from './kinds.js';

const moment = (value) => `${dayMonth(value)} ${clock(value)}`;

function sweepsText({ sweeps, sweepsWithChanges, changes }) {
  if (!sweeps) return 'No sweep finished in this time';
  const between = `${plural(sweeps, 'sweep')} between them`;
  if (!changes) return `${between} · all identical`;
  return `${between} · ${plural(changes, 'change')} in ${number(sweepsWithChanges)} of them, ${number(sweeps - sweepsWithChanges)} identical`;
}

/** comparison is a model.Comparison. */
export const comparisonBar = (comparison) => panel({ class: 'comparison row dim' },
  el('span', null, 'Comparing ', el('span', { class: 'mono moment' }, moment(comparison.to)),
    ' with ', el('span', { class: 'mono moment' }, moment(comparison.from))),
  el('span', { class: 'comparison-result' }, sweepsText(comparison)));

/** The name in use now, which a live update may have changed since the feed was read. */
const nameOf = (change, device) => (device ? displayName(device) : change.deviceName);

/** devices is a Map by id, or null while it is not known which are stored. */
function actions(change, name, devices, { onName, onKnown }) {
  const { id, deviceId } = change;
  const device = devices?.get(deviceId);
  if (devices && !device) return null; // forgotten or merged: there is nothing to open
  const fresh = isJoin(change) && device && !device.known;
  return [
    fresh && !device.name && button('Name it', () => onName(deviceId, id), { 'data-key': `${id}-name`, 'aria-label': `Name it: ${name}` }),
    fresh && button('Mark known', () => onKnown(deviceId), { 'data-key': `${id}-known`, 'aria-label': `Mark known: ${name}` }),
    el('a', { href: deviceHref(deviceId), 'data-key': `${id}-open`, 'aria-label': `Open ${name}` }, 'Open'),
  ];
}

function row(change, devices, handlers) {
  const { verb, mono, text } = describeChange(change);
  const mark = markOf(change);
  const name = nameOf(change, devices?.get(change.deviceId));
  return el('li', { class: 'change', 'data-row': change.id, tabindex: '-1' },
    el('time', { class: 'mono dim', datetime: change.at }, clock(change.at)),
    el('span', { class: 'change-kind' }, chip(mark.text, mark.tone)),
    el('div', { class: 'change-text wrap' },
      el('div', null, el('strong', null, name), verb && ` ${verb}`),
      (mono || text) && el('div', { class: 'dim' }, mono && el('span', { class: 'mono' }, mono), mono && text && ' · ', text)),
    el('div', { class: 'change-actions row' }, actions(change, name, devices, handlers)));
}

/** changes are those to show. handlers: { onName(deviceId, changeId), onKnown(deviceId) }. */
export const feed = (changes, devices, handlers) => byDay(changes).map((day) =>
  el('section', { class: 'change-day' },
    el('h2', null, day.title),
    el('ul', { class: 'change-list' }, day.changes.map((change) => row(change, devices, handlers)))));

export const nothing = (filtered, period) => (filtered
  ? empty('No change of this kind', `Other things changed in the last ${period}. Choose Everything to see them.`)
  : empty('Nothing changed', `No device came, went or changed in the last ${period}.`));
