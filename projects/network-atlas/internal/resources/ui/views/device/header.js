// The top of the device view: what it is, what can be done, and the key figures.

import { button, chip, el, panel } from '../../components.js';
import { displayName, evidenceText, isUnanswered, primaryAddress, sourceLabel, stateOf, typeLabel } from '../../device-info.js';
import { ago, date } from '../../format.js';
import { neighbours } from '../../place.js';
import { deviceHref } from '../../routes.js';
import { reviewItem, suggestionsOf } from '../../suggestions.js';
import { enrichmentMark } from '../devices/table.js';
import { fieldLabel } from './facts.js';

const tagChip = (tag, onRemove) => el('span', { class: 'chip plain' }, tag,
  el('button', { type: 'button', class: 'textlink tag-remove', 'aria-label': `Remove tag ${tag}`, title: 'Remove tag', onclick: () => onRemove(tag) }, '×'));

/** Why there is no suggestion. */
const unanswered = (device) => el('div', { class: 'row' },
  chip('Analysed', 'violet'),
  el('span', { class: 'dim wrap' }, `Still unidentified. Only this is known to go on: ${evidenceText(device)}.`));

/** A device that was never asked about has nothing to suggest "again". */
const neverAsked = (device) =>
  (!device.enrichment || device.enrichment === 'queued') && !suggestionsOf(device).length;

const suggestButton = (device, onSuggest) =>
  button(neverAsked(device) ? 'Suggest a name' : 'Suggest again', onSuggest,
    { class: 'btn suggest', disabled: device.enrichment === 'analysing' });

/** One step through the list. Without a device there the button is disabled. */
function step(direction, entry) {
  const isNext = direction === 'Next';
  const name = entry?.name ?? direction;
  // Replaced, not added, so that Back returns to the list.
  const go = () => location.replace(deviceHref(entry.id));
  return button(isNext ? `${name} ›` : `‹ ${name}`, go,
    { disabled: !entry, 'aria-label': entry ? `${direction} device: ${name}` : `${direction} device` });
}

/** The way back to the list, and the devices on either side of this one in it. */
export function trail(id) {
  const around = neighbours(id);
  return [
    el('a', { class: 'back', href: '#/devices', 'aria-keyshortcuts': 'Escape' }, '‹ Devices', el('span', { class: 'kbd', 'aria-hidden': 'true' }, 'Esc')),
    around && el('span', { class: 'row steps' },
      step('Previous', around.previous),
      el('span', { class: 'mono' }, `${around.position} of ${around.total}`),
      step('Next', around.next)),
  ];
}

/** actions: { onSuggest, onRename, onTag, onRemoveTag(tag), onType, onModel, onKnown, onForget }. */
export function header(device, actions) {
  const state = stateOf(device);
  return [
    el('div', { class: 'row' },
      el('h1', { class: 'readout device-title wrap' }, displayName(device)),
      suggestButton(device, actions.onSuggest),
      chip(state.text, state.tone),
      chip(typeLabel(device.type)),
      device.thisMachine && chip('This machine'),
      device.gateway && chip('Gateway'),
      (device.tags ?? []).map((tag) => tagChip(tag, actions.onRemoveTag))),
    el('div', { class: 'row' },
      device.new && button('Mark known', actions.onKnown),
      button('Rename', actions.onRename),
      button('Add tag', actions.onTag),
      button('Set type', actions.onType),
      button('Set model', actions.onModel),
      button('Forget', actions.onForget, { kind: 'danger' })),
    // What is suggested has a strip of its own below.
    isUnanswered(device) ? unanswered(device) : device.enrichment !== 'suggested' && enrichmentMark(device),
  ];
}

/** "a", "a and b", "a, b and c". */
const listed = (words) => [words.slice(0, -1).join(', '), words.at(-1)].filter(Boolean).join(' and ');

const phrases = { name: 'a name', type: 'a type', model: 'a model' };

function phrase(fact, tags) {
  if (fact.field === 'tags') return tags.length === 1 ? 'a tag' : `${tags.length} tags`;
  return Object.hasOwn(phrases, fact.field) ? phrases[fact.field] : `a ${fieldLabel(fact.field).toLowerCase()}`;
}

/** "A name and a type, all with high confidence." */
function suggestionText(facts, item) {
  const what = listed([...new Set(facts.map((fact) => phrase(fact, item.tags)))]);
  const mixed = new Set(facts.map((fact) => fact.suggestion?.confidence)).size > 1;
  const all = facts.length > 1 ? 'all ' : '';
  const sure = mixed ? `the least certain with ${item.confidence} confidence` : `${all}with ${item.confidence} confidence`;
  return `${what[0].toUpperCase()}${what.slice(1)}, ${sure}.`;
}

/** What a model suggests, with a button to accept it all, or nothing. */
export function aiStrip(device, onAcceptAll) {
  const item = reviewItem(device);
  if (!item) return [];
  const count = item.factIds.length;
  return [panel({ tone: 'violet', class: 'row ai-strip', role: 'group', 'aria-label': 'AI suggestions' },
    chip('AI suggestions', 'violet'),
    el('span', { class: 'grow wrap' }, suggestionText(suggestionsOf(device), item),
      item.replaces.length > 0 && el('div', { class: 'tone-amber' },
        `Replaces your ${listed(item.replaces.map((label) => label.toLowerCase()))}.`)),
    count > 1 && button(`Accept all ${count}`, onAcceptAll, { kind: 'violet' }))];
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
