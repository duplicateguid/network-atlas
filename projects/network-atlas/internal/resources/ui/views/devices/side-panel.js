// The panel beside the table: one device in short, with its latest history.

import { button, chip, el, facts, tag } from '../../components.js';
import { changeText, describe, displayName, primaryAddress, serviceText, sourceLabel, stateOf } from '../../device-info.js';
import { ago, date, dayMonth } from '../../format.js';
import { deviceHref } from '../../routes.js';
import { enrichmentMark } from './table.js';

const recentChanges = 4;
const shownServices = 8;

const section = (title, ...content) => el('div', { class: 'stack tight' }, el('div', { class: 'label' }, title), ...content);

function lastSeen(device) {
  const by = (device.lastSeenBy ?? []).map(sourceLabel).join(' and ');
  return ago(device.lastSeen, true) + (by ? `, by ${by}` : '');
}

function addressPairs(device) {
  const first = primaryAddress(device);
  const others = (device.addresses ?? []).filter((address) => address.current && address.ip !== first);
  return [
    ['Address', el('span', { class: 'mono' }, first || 'None')],
    ['Also at', others.length > 0 && el('span', { class: 'mono' }, others.map((address) => address.ip).join(', '))],
  ];
}

function identity(device, detail) {
  const mac = device.mac && el('span', null, el('span', { class: 'mono' }, device.mac), device.privateMac && ' (private)');
  const presence = detail?.device?.presence;
  return facts([
    ...addressPairs(device),
    ['MAC', mac],
    ['Vendor', device.vendor],
    ['Hostname', device.hostname],
    ['First seen', date(device.firstSeen)],
    ['Last seen', lastSeen(device)],
    ['Presence', presence && `${presence.percent}% of the last 30 days`],
  ]);
}

function services(device) {
  const all = device.services ?? [];
  if (!all.length) return el('span', { class: 'dim' }, 'None advertised');
  const more = all.length - shownServices;
  return el('div', { class: 'row' }, all.slice(0, shownServices).map((service) => tag(serviceText(service))),
    more > 0 && el('a', { href: deviceHref(device.id) }, `${more} more`));
}

function history(detail) {
  if (!detail) return el('span', { class: 'dim' }, 'Loading');
  if (detail.error) return el('span', { class: 'dim wrap' }, `Not available: ${detail.error.message}`);
  if (!detail.history.length) return el('span', { class: 'dim' }, 'Nothing recorded');
  return detail.history.slice(0, recentChanges).map((change) => el('div', { class: 'history-line' },
    el('span', { class: 'mono dim' }, dayMonth(change.at)), el('span', { class: 'wrap' }, changeText(change))));
}

/**
 * Fills the panel. detail is the GET /api/devices/{id} response, { error }, or
 * undefined while it loads. actions: { onRename, onTag, onClose }.
 */
export function sidePanel(device, detail, { onRename, onTag, onClose }) {
  const state = stateOf(device);
  return [
    el('div', { class: 'side-head' },
      el('div', { class: 'grow' }, el('h2', null, displayName(device)), el('div', { class: 'dim wrap' }, describe(device))),
      el('div', { class: 'stack tight side-state' }, chip(state.text, state.tone),
        el('button', { type: 'button', class: 'textlink side-close', onclick: onClose }, 'Close'))),
    enrichmentMark(device),
    identity(device, detail),
    device.tags?.length > 0 && section('Tags', el('div', { class: 'row' }, device.tags.map(tag))),
    section('Services', services(device)),
    section('Recent', history(detail)),
    el('div', { class: 'row' },
      el('a', { class: 'btn on', href: deviceHref(device.id) }, 'Open device'),
      button('Rename', onRename),
      button('Add tag', onTag)),
  ].filter(Boolean);
}
