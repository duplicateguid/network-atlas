// The top of the device view: what it is, what can be done, and the key figures.

import { button, chip, el, panel } from '../../components.js';
import { displayName, evidenceText, isUnanswered, primaryAddress, sourceLabel, stateOf, typeLabel } from '../../device-info.js';
import { ago, date } from '../../format.js';
import { enrichmentMark } from '../devices/table.js';

const tagChip = (tag, onRemove) => el('span', { class: 'chip plain' }, tag,
  el('button', { type: 'button', class: 'textlink tag-remove', 'aria-label': `Remove tag ${tag}`, title: 'Remove tag', onclick: () => onRemove(tag) }, '×'));

/** Why there is no suggestion, and a way to ask again. */
const unanswered = (device, onAnalyse) => el('div', { class: 'row' },
  chip('Analysed', 'violet'),
  el('span', { class: 'dim wrap' }, `Still unidentified. Only this is known to go on: ${evidenceText(device)}.`),
  button('Analyse again', onAnalyse));

/** actions: { onRename, onTag, onRemoveTag(tag), onType, onKnown, onForget, onAnalyse }. */
export function header(device, actions) {
  const state = stateOf(device);
  return [
    el('nav', { class: 'dim wrap', 'aria-label': 'Breadcrumb' }, el('a', { href: '#/devices' }, 'Devices'), ' / ', displayName(device)),
    el('div', { class: 'row' },
      el('h1', { class: 'readout device-title wrap' }, displayName(device)),
      chip(state.text, state.tone),
      chip(typeLabel(device.type)),
      device.thisMachine && chip('This machine'),
      device.gateway && chip('Gateway'),
      (device.tags ?? []).map((tag) => tagChip(tag, actions.onRemoveTag)),
      el('div', { class: 'row device-actions' },
        device.new && button('Mark known', actions.onKnown),
        button('Rename', actions.onRename),
        button('Add tag', actions.onTag),
        button('Set type', actions.onType),
        button('Forget', actions.onForget, { kind: 'danger' }))),
    // A suggestion that is ready is in the identity table below.
    isUnanswered(device) ? unanswered(device, actions.onAnalyse) : device.enrichment !== 'suggested' && enrichmentMark(device),
  ];
}

const tile = (label, value, about) => panel({ class: 'device-tile' },
  el('div', { class: 'dim small' }, label), el('div', { class: 'wrap' }, value), about && el('div', { class: 'dim small wrap' }, about));
const mono = (text) => el('span', { class: 'mono' }, text);

export function tiles(device) {
  const address = primaryAddress(device);
  const others = (device.addresses ?? []).filter(({ ip, current }) => current && ip !== address).map(({ ip }) => ip);
  const { presence } = device;
  const recent = Date.parse(device.firstSeen) > Date.parse(presence.start);
  return [
    tile('Address', mono(address || 'None'), others.length > 0 && mono(others.join(', '))),
    tile(['MAC', device.vendor].filter(Boolean).join(' · '), mono(device.mac || 'Unknown'), device.privateMac && 'Private, it may change'),
    tile('First seen', date(device.firstSeen)),
    tile('Last seen', ago(device.lastSeen, true), device.lastSeenBy?.length > 0 && `by ${device.lastSeenBy.map(sourceLabel).join(' and ')}`),
    tile(recent ? 'Presence since first seen' : 'Presence, 30 days', `${presence.percent}%`),
  ];
}
